package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

type apiProblem struct {
	status        int
	code, message string
}

func (p apiProblem) Error() string { return p.message }
func reportExamError(w http.ResponseWriter, err error) {
	var p apiProblem
	if errors.As(err, &p) {
		writeDashboardError(w, p.status, p.code, p.message)
	} else if errors.Is(err, pgx.ErrNoRows) {
		writeDashboardError(w, 404, "not_found", "This exam resource was not found.")
	} else {
		writeDashboardError(w, 500, "exam_unavailable", "The exam request could not be completed.")
	}
}
func readExamJSON(w http.ResponseWriter, r *http.Request, max int64, destination any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return apiProblem{400, "invalid_body", "Send a valid JSON object."}
	}
	return nil
}
func examUUID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if err := id.Scan(value); err != nil || !id.Valid {
		return id, apiProblem{400, "invalid_id", "Use a valid resource ID."}
	}
	return id, nil
}
func examTime(value time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: value.UTC(), Valid: true}
}

type playerChoice struct {
	ID          string               `json:"id"`
	Label       string               `json:"label"`
	Text        string               `json:"text"`
	Blocks      []importContentBlock `json:"blocks,omitempty"`
	PictureOnly bool                 `json:"pictureOnly,omitempty"`
}
type playerAnswer struct {
	Value            string     `json:"value"`
	Flagged          bool       `json:"flagged"`
	Eliminated       []string   `json:"eliminated"`
	Revision         int32      `json:"revision"`
	TimeSpentSeconds int32      `json:"timeSpentSeconds"`
	SavedAt          *time.Time `json:"savedAt,omitempty"`
}
type playerSolution struct {
	CorrectChoiceIDs []string `json:"correctChoiceIds"`
	ModelAnswer      string   `json:"modelAnswer,omitempty"`
	Explanation      string   `json:"explanation,omitempty"`
}
type playerQuestion struct {
	ID       string `json:"id"`
	Position int32  `json:"position"`
	Locked   bool   `json:"locked,omitempty"`
	Type     string `json:"type,omitempty"`
	// Selection is "multiple" when students may choose several options.
	Selection string               `json:"selection,omitempty"`
	Prompt    string               `json:"prompt,omitempty"`
	Topic     string               `json:"topic,omitempty"`
	Context   string               `json:"context,omitempty"`
	Image     string               `json:"image,omitempty"`
	ImageAlt  string               `json:"imageAlt,omitempty"`
	Blocks    []importContentBlock `json:"blocks,omitempty"`
	Choices   []playerChoice       `json:"choices,omitempty"`
	Answer    *playerAnswer        `json:"answer,omitempty"`
	Solution  *playerSolution      `json:"solution,omitempty"`
}
type playerState struct {
	dashboardAttempt
	ExamID                   string           `json:"examId"`
	Title                    string           `json:"title"`
	Settings                 examSettings     `json:"settings"`
	ServerTime               time.Time        `json:"serverTime"`
	CurrentQuestionID        string           `json:"currentQuestionId"`
	CurrentQuestionEnteredAt time.Time        `json:"currentQuestionEnteredAt"`
	SubmissionReason         string           `json:"submissionReason,omitempty"`
	ReferenceSheetURL        *string          `json:"referenceSheetUrl"`
	Questions                []playerQuestion `json:"questions"`
}

type attemptResponse struct {
	Value      string   `json:"value"`
	Flagged    bool     `json:"flagged"`
	Eliminated []string `json:"eliminated"`
}

func (a localAuth) registerAttemptRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/exams/{id}/attempts", a.withDashboardAccount(a.startExamAttempt))
	mux.HandleFunc("GET /api/exams/{id}/attempts", a.withDashboardAccount(a.listExamAttempts))
	mux.HandleFunc("GET /api/attempts/{id}", a.withDashboardAccount(a.getExamAttempt))
	mux.HandleFunc("GET /api/attempts/{id}/review", a.withDashboardAccount(a.getExamAttempt))
	mux.HandleFunc("PUT /api/attempts/{id}/answers/{questionId}", a.withDashboardAccount(a.saveExamAnswer))
	mux.HandleFunc("POST /api/attempts/{id}/navigation", a.withDashboardAccount(a.navigateExamAttempt))
	mux.HandleFunc("POST /api/attempts/{id}/submit", a.withDashboardAccount(a.submitExamAttempt))
}

func (a localAuth) startExamAttempt(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	row, ok := a.loadDashboardExam(w, r, userID)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) > 128 {
		reportExamError(w, apiProblem{400, "invalid_start_key", "The start key is too long."})
		return
	}
	ctx := r.Context()
	var state playerState
	status := http.StatusOK
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := q.LockExamStudent(ctx, userID); err != nil {
			return err
		}
		if _, err := q.LockPublishedExamForAttempt(ctx, row.ID); err != nil {
			return err
		}
		if key != "" {
			previous, err := q.FindAttemptStartKey(ctx, dbgen.FindAttemptStartKeyParams{UserID: userID, ExamID: row.ID, IdempotencyKey: pgtype.Text{String: key, Valid: true}})
			if err == nil {
				previous, err = q.LockOwnedAttempt(ctx, dbgen.LockOwnedAttemptParams{ID: previous.ID, UserID: userID})
				if err != nil {
					return err
				}
				clock, err := q.AttemptClock(ctx)
				if err != nil {
					return err
				}
				previous, err = expireAttempt(ctx, q, previous, clock.Time)
				if err != nil {
					return err
				}
				state, err = loadPlayerState(ctx, q, previous, clock.Time)
				return err
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		active, err := q.LockActiveExamAttempt(ctx, dbgen.LockActiveExamAttemptParams{UserID: userID, ExamID: row.ID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		clock, err := q.AttemptClock(ctx)
		if err != nil {
			return err
		}
		if active.ID.Valid {
			active, err = expireAttempt(ctx, q, active, clock.Time)
			if err != nil {
				return err
			}
			if active.Status == "in_progress" {
				state, err = loadPlayerState(ctx, q, active, clock.Time)
				return err
			}
		}
		first, err := q.FirstExamQuestion(ctx, row.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return apiProblem{409, "exam_empty", "This exam has no published questions."}
		}
		if err != nil {
			return err
		}
		if row.DurationMinutes < 1 || row.DurationMinutes > 1440 {
			return apiProblem{400, "invalid_duration", "Choose a duration between 1 and 1440 minutes."}
		}
		_, reference, err := examAssets(ctx, q, row.ID)
		if err != nil {
			return err
		}
		settings := examSettings{DurationMinutes: row.DurationMinutes, BackwardNavigation: row.BackwardNavigation, BasicCalculator: row.BasicCalculator, ReferenceSheet: reference != nil && (!row.ReferenceSheet.Valid || row.ReferenceSheet.Bool)}
		encoded, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		attempt, err := q.CreateOwnedAttempt(ctx, dbgen.CreateOwnedAttemptParams{
			UserID: userID, ExamID: row.ID, CurrentQuestionID: first, Settings: encoded,
			StartedAt: clock, DeadlineAt: examTime(clock.Time.Add(time.Duration(settings.DurationMinutes) * time.Minute)),
			IdempotencyKey: pgtype.Text{String: key, Valid: key != ""},
		})
		if err != nil {
			return err
		}
		status = http.StatusCreated
		state, err = loadPlayerState(ctx, q, attempt, clock.Time)
		return err
	})
	if err != nil {
		reportExamError(w, err)
		return
	}
	writeDashboardJSON(w, status, state)
}

func expireAttempt(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, now time.Time) (dbgen.Attempt, error) {
	if item.Status == "in_progress" && !now.Before(item.DeadlineAt.Time) {
		return finishAttempt(ctx, q, item, item.DeadlineAt.Time, "timeout")
	}
	return item, nil
}
func recordAttemptTime(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, until time.Time) error {
	if !item.CurrentQuestionID.Valid {
		return nil
	}
	elapsed := max(0, until.Sub(item.CurrentQuestionEnteredAt.Time)/time.Second)
	return q.AddOwnedAttemptQuestionTime(ctx, dbgen.AddOwnedAttemptQuestionTimeParams{AttemptID: item.ID, ExamID: item.ExamID, QuestionID: item.CurrentQuestionID, TimeSpentSeconds: int32(elapsed)})
}
func finishAttempt(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, at time.Time, reason string) (dbgen.Attempt, error) {
	if err := recordAttemptTime(ctx, q, item, at); err != nil {
		return item, err
	}
	return q.FinalizeOwnedAttempt(ctx, dbgen.FinalizeOwnedAttemptParams{ID: item.ID, SubmittedAt: examTime(at), SubmissionReason: pgtype.Text{String: reason, Valid: true}})
}

func (a localAuth) attemptRequest(w http.ResponseWriter, r *http.Request, userID pgtype.UUID, action func(context.Context, *dbgen.Queries, dbgen.Attempt, time.Time) (any, error)) {
	id, err := examUUID(r.PathValue("id"))
	if err != nil {
		reportExamError(w, err)
		return
	}
	ctx := r.Context()
	var result any
	var rejected apiProblem
	err = pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		item, err := q.LockOwnedAttempt(ctx, dbgen.LockOwnedAttemptParams{ID: id, UserID: userID})
		if err != nil {
			return err
		}
		clock, err := q.AttemptClock(ctx)
		if err != nil {
			return err
		}
		item, err = expireAttempt(ctx, q, item, clock.Time)
		if err != nil {
			return err
		}
		result, err = action(ctx, q, item, clock.Time)
		if errors.As(err, &rejected) {
			return nil
		}
		return err
	})
	if err == nil && rejected.status != 0 {
		err = rejected
	}
	if err != nil {
		reportExamError(w, err)
		return
	}
	writeDashboardJSON(w, http.StatusOK, result)
}

func (a localAuth) getExamAttempt(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	a.attemptRequest(w, r, userID, func(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, now time.Time) (any, error) {
		if strings.HasSuffix(r.URL.Path, "/review") && item.Status != "submitted" {
			return nil, apiProblem{409, "attempt_active", "Submit the assessment before reviewing answers."}
		}
		return loadPlayerState(ctx, q, item, now)
	})
}

func (a localAuth) saveExamAnswer(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	var input struct {
		ExpectedRevision *int32           `json:"expectedRevision"`
		Response         *attemptResponse `json:"response"`
	}
	if err := readExamJSON(w, r, 256<<10, &input); err != nil {
		reportExamError(w, err)
		return
	}
	if input.ExpectedRevision == nil || *input.ExpectedRevision < 0 || input.Response == nil || utf8.RuneCountInString(input.Response.Value) > 10000 {
		reportExamError(w, apiProblem{400, "invalid_answer", "Provide an answer and its current revision."})
		return
	}
	questionID, err := examUUID(r.PathValue("questionId"))
	if err != nil {
		reportExamError(w, err)
		return
	}
	a.attemptRequest(w, r, userID, func(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, now time.Time) (any, error) {
		if item.Status != "in_progress" {
			return nil, apiProblem{409, "attempt_closed", "This attempt has ended."}
		}
		var settings examSettings
		if err := json.Unmarshal(item.Settings, &settings); err != nil {
			return nil, err
		}
		if !settings.BackwardNavigation && item.CurrentQuestionID != questionID {
			return nil, apiProblem{409, "question_locked", "Only the current question can be edited."}
		}
		question, err := q.GetAttemptQuestion(ctx, dbgen.GetAttemptQuestionParams{ExamID: item.ExamID, ID: questionID})
		if err != nil {
			return nil, err
		}
		answer := input.Response
		if err = validateAttemptAnswer(ctx, q, question, answer); err != nil {
			return nil, err
		}
		expected := *input.ExpectedRevision
		revision, err := q.GetAttemptAnswerRevision(ctx, dbgen.GetAttemptAnswerRevisionParams{AttemptID: item.ID, QuestionID: questionID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if expected != revision {
			return nil, apiProblem{409, "revision_conflict", "The answer has changed on another device. Reload the attempt."}
		}
		var value []byte
		if answer.Value != "" {
			value, _ = json.Marshal(answer.Value)
		}
		options, _ := json.Marshal(answer.Eliminated)
		saved, err := q.SaveOwnedAttemptAnswer(ctx, dbgen.SaveOwnedAttemptAnswerParams{
			AttemptID: item.ID, ExamID: item.ExamID, QuestionID: questionID, Response: value, Flagged: answer.Flagged,
			EliminatedChoices: options, SavedAt: examTime(now), ExpectedRevision: expected,
		})
		if err != nil {
			return nil, err
		}
		return struct {
			QuestionID string    `json:"questionId"`
			Revision   int32     `json:"revision"`
			SavedAt    time.Time `json:"savedAt"`
		}{questionID.String(), saved.Revision, saved.SavedAt.Time.UTC()}, nil
	})
}
func validateAttemptAnswer(ctx context.Context, q *dbgen.Queries, question dbgen.Question, answer *attemptResponse) error {
	if answer.Eliminated == nil {
		answer.Eliminated = []string{}
	}
	if question.Type == "short_answer" && len(answer.Eliminated) == 0 {
		return nil
	}
	if question.Type == "multiple_choice" {
		ids, err := q.ListAttemptQuestionChoiceIDs(ctx, question.ID)
		if err != nil {
			return err
		}
		valid := make(map[string]bool, len(ids))
		for _, id := range ids {
			valid[id.String()] = true
		}
		chosen := []string{}
		if answer.Value != "" {
			chosen = []string{answer.Value}
		}
		if contentSelection(question.Content) == "multiple" {
			chosen = selectedChoices(answer.Value)
			answer.Value = strings.Join(chosen, choiceSeparator)
		}
		picked := make(map[string]bool, len(chosen))
		for _, id := range chosen {
			if !valid[id] || picked[id] {
				return apiProblem{400, "invalid_choice", "The choice does not belong to this question."}
			}
			picked[id] = true
		}
		seen := make(map[string]bool, len(answer.Eliminated))
		for _, id := range answer.Eliminated {
			if !valid[id] || seen[id] || picked[id] {
				return apiProblem{400, "invalid_choice", "An eliminated choice is invalid."}
			}
			seen[id] = true
		}
		return nil
	}
	return apiProblem{400, "invalid_choice", "The choice does not belong to this question."}
}
func (a localAuth) navigateExamAttempt(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	var input struct {
		TargetQuestionID string `json:"targetQuestionId"`
	}
	if err := readExamJSON(w, r, 4096, &input); err != nil {
		reportExamError(w, err)
		return
	}
	id, err := examUUID(input.TargetQuestionID)
	if err != nil {
		reportExamError(w, err)
		return
	}
	a.attemptRequest(w, r, userID, func(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, now time.Time) (any, error) {
		if item.Status != "in_progress" {
			return nil, apiProblem{409, "attempt_closed", "This attempt has ended."}
		}
		if item.CurrentQuestionID == id {
			return loadPlayerState(ctx, q, item, now)
		}
		questions, err := q.ListAttemptQuestions(ctx, item.ExamID)
		if err != nil {
			return nil, err
		}
		current, target := -1, -1
		for index, question := range questions {
			if question.ID == id {
				target = index
			}
			if question.ID == item.CurrentQuestionID {
				current = index
			}
		}
		if target < 0 {
			return nil, pgx.ErrNoRows
		}
		var settings examSettings
		if err = json.Unmarshal(item.Settings, &settings); err != nil {
			return nil, err
		}
		if !settings.BackwardNavigation && target != current+1 {
			return nil, apiProblem{409, "navigation_locked", "This attempt can move forward one question at a time."}
		}
		if err = recordAttemptTime(ctx, q, item, now); err != nil {
			return nil, err
		}
		item, err = q.SetOwnedAttemptQuestion(ctx, dbgen.SetOwnedAttemptQuestionParams{ID: item.ID, CurrentQuestionID: id, CurrentQuestionEnteredAt: examTime(now)})
		if err != nil {
			return nil, err
		}
		return loadPlayerState(ctx, q, item, now)
	})
}
func (a localAuth) submitExamAttempt(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	a.attemptRequest(w, r, userID, func(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, now time.Time) (any, error) {
		if item.Status == "in_progress" {
			var err error
			item, err = finishAttempt(ctx, q, item, now, "manual")
			if err != nil {
				return nil, err
			}
		}
		return loadPlayerState(ctx, q, item, now)
	})
}
func attemptSummary(item dbgen.Attempt) dashboardAttempt {
	result := dashboardAttempt{ID: item.ID.String(), Status: item.Status, StartedAt: item.StartedAt.Time.UTC(), DeadlineAt: item.DeadlineAt.Time.UTC()}
	if item.SubmittedAt.Valid {
		at := item.SubmittedAt.Time.UTC()
		result.SubmittedAt = &at
	}
	return result
}
func (a localAuth) listExamAttempts(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	row, ok := a.loadDashboardExam(w, r, userID)
	if !ok {
		return
	}
	ctx := r.Context()
	items := make([]dashboardAttempt, 0)
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := q.FinalizeExpiredDashboardAttempts(ctx, userID); err != nil {
			return err
		}
		rows, err := q.ListOwnedExamAttempts(ctx, dbgen.ListOwnedExamAttemptsParams{UserID: userID, ExamID: row.ID})
		for _, item := range rows {
			items = append(items, attemptSummary(item))
		}
		return err
	})
	if err != nil {
		reportExamError(w, err)
		return
	}
	writeDashboardJSON(w, 200, struct {
		ExamID   string             `json:"examId"`
		Attempts []dashboardAttempt `json:"attempts"`
	}{row.ID.String(), items})
}

func loadPlayerState(ctx context.Context, q *dbgen.Queries, item dbgen.Attempt, now time.Time) (playerState, error) {
	state := playerState{dashboardAttempt: attemptSummary(item), ExamID: item.ExamID.String(), ServerTime: now.UTC(),
		CurrentQuestionID: item.CurrentQuestionID.String(), CurrentQuestionEnteredAt: item.CurrentQuestionEnteredAt.Time.UTC(),
		SubmissionReason: item.SubmissionReason.String, Questions: make([]playerQuestion, 0)}
	if err := json.Unmarshal(item.Settings, &state.Settings); err != nil {
		return state, err
	}
	var err error
	state.Title, err = q.GetAttemptExamTitle(ctx, item.ExamID)
	if err != nil {
		return state, err
	}
	if state.Settings.ReferenceSheet {
		_, state.ReferenceSheetURL, err = examAssets(ctx, q, item.ExamID)
		if err != nil {
			return state, err
		}
	}
	questions, err := q.ListAttemptQuestions(ctx, item.ExamID)
	if err != nil {
		return state, err
	}
	choices, err := q.ListAttemptChoices(ctx, item.ExamID)
	if err != nil {
		return state, err
	}
	answers, err := q.ListAttemptAnswers(ctx, item.ID)
	if err != nil {
		return state, err
	}
	byQuestion := make(map[pgtype.UUID][]dbgen.QuestionChoice)
	for _, choice := range choices {
		byQuestion[choice.QuestionID] = append(byQuestion[choice.QuestionID], choice)
	}
	responses := make(map[pgtype.UUID]*playerAnswer)
	for _, row := range answers {
		answer := &playerAnswer{Revision: row.Revision, Flagged: row.Flagged, TimeSpentSeconds: row.TimeSpentSeconds, Eliminated: []string{}}
		if len(row.Response) > 0 {
			if err = json.Unmarshal(row.Response, &answer.Value); err != nil {
				return state, err
			}
		}
		if err = json.Unmarshal(row.EliminatedChoices, &answer.Eliminated); err != nil {
			return state, err
		}
		if row.SavedAt.Valid {
			at := row.SavedAt.Time.UTC()
			answer.SavedAt = &at
		}
		responses[row.QuestionID] = answer
	}
	for _, question := range questions {
		view := playerQuestion{ID: question.ID.String(), Position: question.Position, Answer: responses[question.ID]}
		view.Locked = item.Status == "in_progress" && !state.Settings.BackwardNavigation && item.CurrentQuestionID != question.ID
		if !view.Locked {
			view.Type, view.Prompt = question.Type, question.Prompt
			var media struct {
				Topic, Context, Image, ImageAlt string
				Blocks                          []importContentBlock
				Choices                         map[string]importChoiceContent
				Selection                       string
			}
			if len(question.Content) > 0 {
				if err = json.Unmarshal(question.Content, &media); err != nil {
					return state, err
				}
			}
			view.Topic, view.Context, view.Image, view.ImageAlt = media.Topic, media.Context, media.Image, media.ImageAlt
			view.Blocks = media.Blocks
			if question.Type == "multiple_choice" && media.Selection == "multiple" {
				view.Selection = "multiple"
			}
			correct := make([]string, 0)
			for _, choice := range byQuestion[question.ID] {
				picture := media.Choices[choice.Label]
				view.Choices = append(view.Choices, playerChoice{ID: choice.ID.String(), Label: choice.Label, Text: choice.Content, Blocks: picture.Blocks, PictureOnly: picture.PictureOnly})
				if choice.IsCorrect.Valid && choice.IsCorrect.Bool {
					correct = append(correct, choice.ID.String())
				}
			}
			if item.Status == "submitted" && (len(correct) > 0 || question.ModelAnswer.Valid || question.Explanation.Valid) {
				view.Solution = &playerSolution{CorrectChoiceIDs: correct, ModelAnswer: question.ModelAnswer.String, Explanation: question.Explanation.String}
			}
		}
		state.Questions = append(state.Questions, view)
	}
	return state, nil
}

func examAssets(ctx context.Context, q *dbgen.Queries, examID pgtype.UUID) (*dashboardPDF, *string, error) {
	source, reference := dashboardDemoAssets(examID)
	paper, err := q.GetPublishedExamPDF(ctx, dbgen.GetPublishedExamPDFParams{ExamID: examID, Role: "question_paper"})
	if err == nil {
		source = &dashboardPDF{URL: "/api/documents/" + paper.ID.String(), Filename: paper.OriginalFilename}
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	sheet, err := q.GetPublishedExamPDF(ctx, dbgen.GetPublishedExamPDFParams{ExamID: examID, Role: "reference_sheet"})
	if err == nil {
		link := "/api/documents/" + sheet.ID.String()
		reference = &link
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	return source, reference, nil
}

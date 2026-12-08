package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

type examSettings struct {
	DurationMinutes    int32 `json:"durationMinutes"`
	BackwardNavigation bool  `json:"backwardNavigation"`
	BasicCalculator    bool  `json:"basicCalculator"`
	ReferenceSheet     bool  `json:"referenceSheet"`
}

type examSettingsInput struct {
	DurationMinutes    *int32 `json:"durationMinutes"`
	BackwardNavigation *bool  `json:"backwardNavigation"`
	BasicCalculator    *bool  `json:"basicCalculator"`
	ReferenceSheet     *bool  `json:"referenceSheet"`
}

type dashboardExam struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Course        *string `json:"course"`
	IsDemo        bool    `json:"isDemo"`
	QuestionCount int32   `json:"questionCount"`
}

type dashboardAttempt struct {
	ID          string     `json:"id"`
	Status      string     `json:"status"`
	StartedAt   time.Time  `json:"startedAt"`
	DeadlineAt  time.Time  `json:"deadlineAt"`
	SubmittedAt *time.Time `json:"submittedAt"`
}

type activeDashboardAttempt struct {
	dashboardAttempt
	Settings examSettings `json:"settings"`
}

type dashboardExamListItem struct {
	dashboardExam
	DurationMinutes int32                   `json:"durationMinutes"`
	ActiveAttempt   *activeDashboardAttempt `json:"activeAttempt"`
	LatestAttempt   *dashboardAttempt       `json:"latestAttempt"`
}

type dashboardExamList struct {
	Exams []dashboardExamListItem `json:"exams"`
}

type dashboardTools struct {
	BasicCalculator bool `json:"basicCalculator"`
	ReferenceSheet  bool `json:"referenceSheet"`
}

type dashboardPDF struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
}

type dashboardExamDetail struct {
	dashboardExam
	Description       *string        `json:"description"`
	QuestionTypes     []string       `json:"questionTypes"`
	AvailableTools    dashboardTools `json:"availableTools"`
	Settings          examSettings   `json:"settings"`
	SourcePDF         *dashboardPDF  `json:"sourcePdf"`
	ReferenceSheetURL *string        `json:"referenceSheetUrl"`
}

type dashboardSavedSettings struct {
	ExamID string `json:"examId"`
	examSettings
}

type dashboardError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type dashboardErrorResponse struct {
	Error dashboardError `json:"error"`
}

func writeDashboardJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeDashboardError(w http.ResponseWriter, status int, code, message string) {
	writeDashboardJSON(w, status, dashboardErrorResponse{Error: dashboardError{Code: code, Message: message}})
}

func (a localAuth) registerDashboardRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/exams", a.withDashboardAccount(a.listDashboardExams))
	mux.HandleFunc("GET /api/exams/{id}", a.withDashboardAccount(a.getDashboardExam))
	mux.HandleFunc("PUT /api/me/exams/{id}/settings", a.withDashboardAccount(a.saveDashboardSettings))
}

func (a localAuth) withDashboardAccount(next func(http.ResponseWriter, *http.Request, pgtype.UUID)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		account, failure := a.signedInAccount(w, r)
		if failure != nil {
			writeDashboardError(w, failure.status, failure.code, failure.message)
			return
		}
		next(w, r, account.ID)
	}
}

func (a localAuth) listDashboardExams(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	ctx := r.Context()
	var rows []dbgen.ListDashboardExamsRow
	err := pgx.BeginFunc(ctx, a.db, func(tx pgx.Tx) error {
		queries := dbgen.New(tx)
		if err := queries.FinalizeExpiredDashboardAttempts(ctx, userID); err != nil {
			return err
		}
		var err error
		rows, err = queries.ListDashboardExams(ctx, userID)
		return err
	})
	if err != nil {
		writeDashboardError(w, http.StatusInternalServerError, "exams_unavailable", "Could not load exams.")
		return
	}

	exams := make([]dashboardExamListItem, 0, len(rows))
	for _, row := range rows {
		item := dashboardExamListItem{
			dashboardExam: dashboardExam{
				ID: row.ID.String(), Title: row.Title, Course: nullableText(row.Course),
				IsDemo: row.IsDemo, QuestionCount: row.QuestionCount,
			},
			DurationMinutes: row.DurationMinutes,
		}
		if row.ActiveAttemptID.Valid {
			active := activeDashboardAttempt{dashboardAttempt: dashboardAttempt{
				ID: row.ActiveAttemptID.String(), Status: "in_progress",
				StartedAt: row.ActiveAttemptStartedAt.Time.UTC(), DeadlineAt: row.ActiveAttemptDeadlineAt.Time.UTC(),
			}}
			if err := json.Unmarshal(row.ActiveAttemptSettings, &active.Settings); err != nil {
				writeDashboardError(w, http.StatusInternalServerError, "exams_unavailable", "Could not load attempt settings.")
				return
			}
			item.ActiveAttempt = &active
		}
		if row.LatestAttemptID.Valid {
			latest := dashboardAttempt{
				ID: row.LatestAttemptID.String(), Status: row.LatestAttemptStatus,
				StartedAt: row.LatestAttemptStartedAt.Time.UTC(), DeadlineAt: row.LatestAttemptDeadlineAt.Time.UTC(),
			}
			if row.LatestAttemptSubmittedAt.Valid {
				submittedAt := row.LatestAttemptSubmittedAt.Time.UTC()
				latest.SubmittedAt = &submittedAt
			}
			item.LatestAttempt = &latest
		}
		exams = append(exams, item)
	}
	writeDashboardJSON(w, http.StatusOK, dashboardExamList{Exams: exams})
}

func (a localAuth) getDashboardExam(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	row, ok := a.loadDashboardExam(w, r, userID)
	if !ok {
		return
	}
	sourcePDF, referenceURL, err := examAssets(r.Context(), dbgen.New(a.db), row.ID)
	if err != nil {
		reportExamError(w, err)
		return
	}
	referenceEnabled := referenceURL != nil && (!row.ReferenceSheet.Valid || row.ReferenceSheet.Bool)
	writeDashboardJSON(w, http.StatusOK, dashboardExamDetail{
		dashboardExam: dashboardExam{
			ID: row.ID.String(), Title: row.Title, Course: nullableText(row.Course),
			IsDemo: row.IsDemo, QuestionCount: row.QuestionCount,
		},
		Description:       nullableText(row.Description),
		QuestionTypes:     row.QuestionTypes,
		AvailableTools:    dashboardTools{BasicCalculator: true, ReferenceSheet: referenceURL != nil},
		Settings:          examSettings{row.DurationMinutes, row.BackwardNavigation, row.BasicCalculator, referenceEnabled},
		SourcePDF:         sourcePDF,
		ReferenceSheetURL: referenceURL,
	})
}

func (a localAuth) loadDashboardExam(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) (dbgen.GetDashboardExamRow, bool) {
	var examID pgtype.UUID
	if err := examID.Scan(r.PathValue("id")); err != nil || !examID.Valid {
		writeDashboardError(w, http.StatusBadRequest, "invalid_exam_id", "Use a valid exam ID.")
		return dbgen.GetDashboardExamRow{}, false
	}
	row, err := dbgen.New(a.db).GetDashboardExam(r.Context(), dbgen.GetDashboardExamParams{UserID: userID, ExamID: examID})
	if errors.Is(err, pgx.ErrNoRows) {
		writeDashboardError(w, http.StatusNotFound, "exam_not_found", "Exam not found.")
		return dbgen.GetDashboardExamRow{}, false
	}
	if err != nil {
		writeDashboardError(w, http.StatusInternalServerError, "exams_unavailable", "Could not load the exam.")
		return dbgen.GetDashboardExamRow{}, false
	}
	return row, true
}

func (a localAuth) saveDashboardSettings(w http.ResponseWriter, r *http.Request, userID pgtype.UUID) {
	row, ok := a.loadDashboardExam(w, r, userID)
	if !ok {
		return
	}
	settings, ok := readDashboardSettings(w, r)
	if !ok {
		return
	}
	_, referenceURL, err := examAssets(r.Context(), dbgen.New(a.db), row.ID)
	if err != nil {
		reportExamError(w, err)
		return
	}
	if settings.ReferenceSheet && referenceURL == nil {
		writeDashboardError(w, http.StatusBadRequest, "reference_sheet_unavailable", "This exam has no reference sheet.")
		return
	}
	saved, err := dbgen.New(a.db).SaveDashboardExamPreferences(r.Context(), dbgen.SaveDashboardExamPreferencesParams{
		UserID: userID, ExamID: row.ID, DurationMinutes: settings.DurationMinutes,
		BackwardNavigation: settings.BackwardNavigation, BasicCalculator: settings.BasicCalculator,
		ReferenceSheet: settings.ReferenceSheet,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeDashboardError(w, http.StatusNotFound, "exam_not_found", "Exam not found.")
		return
	}
	if err != nil {
		writeDashboardError(w, http.StatusInternalServerError, "settings_unavailable", "Could not save exam settings.")
		return
	}
	writeDashboardJSON(w, http.StatusOK, dashboardSavedSettings{
		ExamID:       saved.ExamID.String(),
		examSettings: examSettings{saved.DurationMinutes, saved.BackwardNavigation, saved.BasicCalculator, saved.ReferenceSheet},
	})
}

func readDashboardSettings(w http.ResponseWriter, r *http.Request) (examSettings, bool) {
	var input examSettingsInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeDashboardError(w, http.StatusBadRequest, "invalid_settings", "Send one JSON object containing the exam settings.")
		return examSettings{}, false
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		writeDashboardError(w, http.StatusBadRequest, "invalid_settings", "Send one JSON object containing the exam settings.")
		return examSettings{}, false
	}
	if input.DurationMinutes == nil || *input.DurationMinutes <= 0 || *input.DurationMinutes > 1440 || input.BackwardNavigation == nil ||
		input.BasicCalculator == nil || input.ReferenceSheet == nil {
		writeDashboardError(w, http.StatusBadRequest, "invalid_settings", "Provide a duration from 1 to 1440 minutes and all three tool and navigation settings.")
		return examSettings{}, false
	}
	return examSettings{*input.DurationMinutes, *input.BackwardNavigation, *input.BasicCalculator, *input.ReferenceSheet}, true
}

func nullableText(value pgtype.Text) *string {
	if !value.Valid {
		return nil
	}
	return &value.String
}

// The seeded demo uses static web assets until document storage exists.
func dashboardDemoAssets(id pgtype.UUID) (*dashboardPDF, *string) {
	if id.String() != "00000000-0000-4000-8000-000000000101" {
		return nil, nil
	}
	referenceURL := "/mock/cs101-reference.pdf"
	return &dashboardPDF{
		URL: "/mock/cs101-practice-paper.pdf", Filename: "CS101_Practice_Assessment.pdf",
	}, &referenceURL
}

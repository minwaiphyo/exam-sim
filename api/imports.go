package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
	"github.com/minwaiphyo/exam-sim/api/internal/structure"
)

const maxPDFSize = 20 << 20

type paperImports struct {
	localAuth
	dir        string
	structurer *structure.Pipeline
}

type importedPaper struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Course     string    `json:"course"`
	Filename   string    `json:"filename"`
	Size       int64     `json:"size"`
	PageCount  int32     `json:"pageCount"`
	UploadedAt time.Time `json:"uploadedAt"`
	SourceURL  string    `json:"sourceUrl"`
	Status     string    `json:"status"`
	Progress   int32     `json:"progress"`
	Error      string    `json:"error,omitempty"`
}

func (a localAuth) registerImportRoutes(mux *http.ServeMux, dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	structurer, err := structure.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	if structurer != nil {
		log.Printf("PDF import uses the %s structure model", structurer.Model.Name())
	}
	p := paperImports{localAuth: a, dir: dir, structurer: structurer}
	mux.HandleFunc("GET /api/imports", a.withDashboardAccount(p.list))
	mux.HandleFunc("POST /api/imports", a.withDashboardAccount(p.upload))
	mux.HandleFunc("GET /api/imports/{id}", a.withDashboardAccount(p.review))
	mux.HandleFunc("GET /api/imports/{id}/issues", a.withDashboardAccount(p.reviewIssues))
	mux.HandleFunc("POST /api/imports/{id}/issues/{issueId}/resolve", a.withDashboardAccount(p.resolveImportRegion))
	mux.HandleFunc("GET /api/imports/{id}/crops/{sourceId}", a.withDashboardAccount(p.draftCrop))
	mux.HandleFunc("GET /api/attempts/{id}/crops/{sourceId}", a.withDashboardAccount(p.attemptCrop))
	mux.HandleFunc("PUT /api/imports/{id}/draft", a.withDashboardAccount(p.save))
	mux.HandleFunc("POST /api/imports/{id}/retry", a.withDashboardAccount(p.retry))
	mux.HandleFunc("POST /api/imports/{id}/cancel", a.withDashboardAccount(p.cancelImport))
	mux.HandleFunc("POST /api/imports/{id}/publish", a.withDashboardAccount(p.publish))
	mux.HandleFunc("GET /api/documents/{id}", a.withDashboardAccount(p.document))
	mux.HandleFunc("DELETE /api/exams/{id}", a.withDashboardAccount(p.deleteExam))
	workers := 1
	if value := os.Getenv("EXAMSIM_IMPORT_WORKERS"); value != "" {
		count, err := strconv.Atoi(value)
		if err != nil || count < 1 || count > 4 {
			return errors.New("EXAMSIM_IMPORT_WORKERS must be between 1 and 4")
		}
		workers = count
	}
	for range workers {
		go p.runWorker()
	}
	return nil
}

func describeImport(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (importedPaper, error) {
	doc, err := q.GetImportDocument(ctx, job.QuestionDocumentID)
	if err != nil {
		return importedPaper{}, err
	}
	status := "converting"
	switch job.Status {
	case "succeeded":
		status = "needs_review"
	case "failed":
		status = "failed"
	}
	var progress int32
	if job.PagesTotal.Int32 > 0 {
		progress = 100 * job.PagesProcessed / job.PagesTotal.Int32
	}
	return importedPaper{exam.ID.String(), exam.Title, exam.Course.String, doc.OriginalFilename, doc.SizeBytes.Int64, doc.PageCount.Int32, doc.CreatedAt.Time, "/api/documents/" + doc.ID.String(), status, progress, job.ErrorMessage.String}, nil
}
func (p paperImports) list(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	ctx := r.Context()
	q := dbgen.New(p.db)
	exams, err := q.ListImportExams(ctx, owner)
	if err != nil {
		reportExamError(w, err)
		return
	}
	result := make([]importedPaper, 0, len(exams))
	for _, exam := range exams {
		job, err := q.LatestImportJob(ctx, exam.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			reportExamError(w, err)
			return
		}
		item, err := describeImport(ctx, q, exam, job)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			reportExamError(w, err)
			return
		}
		result = append(result, item)
	}
	writeDashboardJSON(w, 200, result)
}

func (p paperImports) upload(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	r.Body = http.MaxBytesReader(w, r.Body, 3*maxPDFSize+(1<<20))
	reader, err := r.MultipartReader()
	if err != nil {
		reportExamError(w, apiProblem{400, "invalid_upload", "Send the source files as a multipart upload."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	docs := map[string]dbgen.CreateImportDocumentParams{}
	paths := []string{}
	committed := false
	defer func() {
		if !committed {
			for _, path := range paths {
				os.Remove(path)
			}
		}
	}()
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			reportExamError(w, apiProblem{400, "invalid_upload", "The upload could not be read."})
			return
		}
		role := part.FormName()
		filename := part.FileName()
		if (role != "question_paper" && role != "answer_key" && role != "reference_sheet") || filename == "" || docs[role].ObjectKey != "" {
			reportExamError(w, apiProblem{400, "invalid_upload", "Choose one PDF per attachment."})
			return
		}
		key := rand.Text() + ".pdf"
		path := filepath.Join(p.dir, key)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			reportExamError(w, err)
			return
		}
		paths = append(paths, path)
		size, err := io.Copy(file, io.LimitReader(part, maxPDFSize+1))
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			reportExamError(w, apiProblem{400, "invalid_upload", "The PDF could not be saved."})
			return
		}
		if size > maxPDFSize {
			reportExamError(w, apiProblem{413, "pdf_too_large", "Each PDF must be 20 MB or smaller."})
			return
		}
		pages, err := inspectPDF(ctx, path)
		if err != nil {
			reportExamError(w, err)
			return
		}
		docs[role] = dbgen.CreateImportDocumentParams{OwnerID: owner, ObjectKey: key, OriginalFilename: filename, SizeBytes: pgtype.Int8{Int64: size, Valid: true}, PageCount: pgtype.Int4{Int32: pages, Valid: true}}
	}
	source, ok := docs["question_paper"]
	if !ok {
		reportExamError(w, apiProblem{400, "source_required", "Choose a question paper PDF."})
		return
	}
	title := strings.TrimSpace(strings.TrimSuffix(source.OriginalFilename, filepath.Ext(source.OriginalFilename)))
	if title == "" {
		title = "Untitled paper"
	}
	var result importedPaper
	err = pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		exam, err := q.CreateImportExam(ctx, dbgen.CreateImportExamParams{OwnerID: owner, Title: title})
		if err != nil {
			return err
		}
		args := dbgen.QueueImportJobParams{ExamID: exam.ID, RunNumber: 1, PagesTotal: source.PageCount}
		for _, role := range []string{"question_paper", "answer_key", "reference_sheet"} {
			input, ok := docs[role]
			if !ok {
				continue
			}
			doc, err := q.CreateImportDocument(ctx, input)
			if err != nil {
				return err
			}
			if err = q.AttachImportDocument(ctx, dbgen.AttachImportDocumentParams{ExamID: exam.ID, Role: role, DocumentID: doc.ID}); err != nil {
				return err
			}
			switch role {
			case "question_paper":
				args.QuestionDocumentID = doc.ID
			case "answer_key":
				args.AnswerKeyDocumentID = doc.ID
				args.PagesTotal.Int32 += doc.PageCount.Int32
			}
		}
		job, err := q.QueueImportJob(ctx, args)
		if err != nil {
			return err
		}
		result, err = describeImport(ctx, q, exam, job)
		return err
	})
	if err != nil {
		reportExamError(w, err)
		return
	}
	committed = true
	writeDashboardJSON(w, 201, result)
}

func (p paperImports) document(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	id, err := examUUID(r.PathValue("id"))
	if err != nil {
		reportExamError(w, err)
		return
	}
	doc, err := dbgen.New(p.db).GetVisibleDocument(r.Context(), dbgen.GetVisibleDocumentParams{ID: id, OwnerID: owner})
	if err != nil {
		reportExamError(w, err)
		return
	}
	file, err := p.openDocument(doc.ObjectKey)
	if errors.Is(err, os.ErrNotExist) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		reportExamError(w, err)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": doc.OriginalFilename}))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, doc.OriginalFilename, doc.UpdatedAt.Time, file)
}
func (p paperImports) openDocument(key string) (*os.File, error) {
	if key != filepath.Base(key) {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(p.dir, key))
}

func (p paperImports) withDraft(w http.ResponseWriter, r *http.Request, owner pgtype.UUID, action func(context.Context, *dbgen.Queries, dbgen.Exam, dbgen.ImportJob) (any, error)) {
	id, err := examUUID(r.PathValue("id"))
	if err != nil {
		reportExamError(w, err)
		return
	}
	ctx := r.Context()
	var result any
	err = pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		exam, err := q.LockImportExam(ctx, dbgen.LockImportExamParams{ID: id, OwnerID: owner})
		if err != nil {
			return err
		}
		job, err := q.LatestImportJob(ctx, id)
		if err != nil {
			return err
		}
		result, err = action(ctx, q, exam, job)
		return err
	})
	if err != nil {
		reportExamError(w, err)
		return
	}
	writeDashboardJSON(w, 200, result)
}

func (p paperImports) retry(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (any, error) {
		if job.Status != "failed" {
			return nil, apiProblem{409, "retry_unavailable", "Only failed conversions can be retried."}
		}
		next, err := q.QueueImportJob(ctx, dbgen.QueueImportJobParams{ExamID: exam.ID, QuestionDocumentID: job.QuestionDocumentID, AnswerKeyDocumentID: job.AnswerKeyDocumentID, RunNumber: job.RunNumber + 1, PagesTotal: job.PagesTotal, RetryOfJobID: job.ID})
		if err != nil {
			return nil, err
		}
		return describeImport(ctx, q, exam, next)
	})
}

type draftChoice struct {
	ID      string               `json:"id"`
	Label   string               `json:"label"`
	Text    string               `json:"text"`
	Correct bool                 `json:"correct"`
	Blocks  []importContentBlock `json:"blocks,omitempty"`
}
type draftQuestion struct {
	ID          string               `json:"id"`
	Type        string               `json:"type"`
	Prompt      string               `json:"prompt"`
	ModelAnswer string               `json:"modelAnswer"`
	Choices     []draftChoice        `json:"choices"`
	Blocks      []importContentBlock `json:"blocks,omitempty"`
	Number      string               `json:"number,omitempty"`
	SourcePages []int32              `json:"sourcePages,omitempty"`
	// Selection is "multiple" when students may choose several options.
	Selection string `json:"selection,omitempty"`
}

func (p paperImports) review(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (any, error) {
		if job.Status != "succeeded" {
			return nil, apiProblem{409, "draft_unavailable", "Wait for conversion to finish."}
		}
		questions, err := q.ListAttemptQuestions(ctx, exam.ID)
		if err != nil {
			return nil, err
		}
		options, err := q.ListAttemptChoices(ctx, exam.ID)
		if err != nil {
			return nil, err
		}
		sourcePages, err := q.ListDraftQuestionPages(ctx, exam.ID)
		if err != nil {
			return nil, err
		}
		pageByQuestion := make(map[pgtype.UUID][]int32, len(sourcePages))
		for _, source := range sourcePages {
			pageByQuestion[source.QuestionID] = source.Pages
		}
		grouped := make(map[pgtype.UUID][]draftChoice)
		for _, choice := range options {
			grouped[choice.QuestionID] = append(grouped[choice.QuestionID], draftChoice{ID: choice.ID.String(), Label: choice.Label, Text: choice.Content, Correct: choice.IsCorrect.Bool})
		}
		result := make([]draftQuestion, 0, len(questions))
		for _, question := range questions {
			var content importQuestionContent
			if len(question.Content) > 0 {
				if err := json.Unmarshal(question.Content, &content); err != nil {
					return nil, err
				}
			}
			choices := grouped[question.ID]
			for i := range choices {
				choices[i].Blocks = content.Choices[choices[i].Label].Blocks
			}
			selection := ""
			if question.Type == "multiple_choice" && contentSelection(question.Content) == "multiple" {
				selection = "multiple"
			}
			result = append(result, draftQuestion{ID: question.ID.String(), Type: question.Type, Prompt: question.Prompt, ModelAnswer: question.ModelAnswer.String, Choices: choices, Blocks: content.Blocks, Number: content.Number, SourcePages: pageByQuestion[question.ID], Selection: selection})
		}
		return result, nil
	})
}
func (p paperImports) save(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	var input []draftQuestion
	if err := readExamJSON(w, r, 2<<20, &input); err != nil {
		reportExamError(w, err)
		return
	}
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (any, error) {
		if job.Status != "succeeded" {
			return nil, apiProblem{409, "draft_unavailable", "Wait for conversion to finish."}
		}
		for _, edit := range input {
			id, err := examUUID(edit.ID)
			if err != nil {
				return nil, err
			}
			prompt := strings.TrimSpace(edit.Prompt)
			if len(edit.Blocks) > 0 {
				stored, err := q.GetDraftQuestionContent(ctx, dbgen.GetDraftQuestionContentParams{ExamID: exam.ID, ID: id})
				if err != nil {
					return nil, err
				}
				content, combined, err := editContentBlocks(stored, edit.Blocks)
				if err != nil {
					return nil, apiProblem{400, "invalid_content_blocks", err.Error()}
				}
				if err = q.SetHybridQuestionContent(ctx, dbgen.SetHybridQuestionContentParams{ID: id, Content: content}); err != nil {
					return nil, err
				}
				prompt = combined
			}
			if prompt == "" {
				return nil, apiProblem{400, "invalid_question", "Each question needs a prompt."}
			}
			model := strings.TrimSpace(edit.ModelAnswer)
			count, err := q.UpdateImportedQuestion(ctx, dbgen.UpdateImportedQuestionParams{ExamID: exam.ID, ID: id, Prompt: prompt, ModelAnswer: pgtype.Text{String: model, Valid: model != ""}})
			if err != nil {
				return nil, err
			}
			if count != 1 {
				return nil, pgx.ErrNoRows
			}
			if len(edit.Choices) > 0 {
				correct := 0
				for _, choice := range edit.Choices {
					if choice.Correct {
						correct++
					}
				}
				multiple := edit.Selection == "multiple"
				if correct > 1 && !multiple {
					return nil, apiProblem{400, "invalid_question", "Allow several answers to mark more than one option correct."}
				}
				stored, err := q.GetDraftQuestionContent(ctx, dbgen.GetDraftQuestionContentParams{ExamID: exam.ID, ID: id})
				if err != nil {
					return nil, err
				}
				content, err := withSelection(stored, multiple)
				if err != nil {
					return nil, err
				}
				if err = q.SetHybridQuestionContent(ctx, dbgen.SetHybridQuestionContentParams{ID: id, Content: content}); err != nil {
					return nil, err
				}
			}
			for _, choice := range edit.Choices {
				option, err := examUUID(choice.ID)
				if err != nil {
					return nil, err
				}
				value := strings.TrimSpace(choice.Text)
				if value == "" {
					return nil, apiProblem{400, "invalid_choice", "Each option needs text."}
				}
				count, err := q.UpdateImportedChoice(ctx, dbgen.UpdateImportedChoiceParams{QuestionID: id, ID: option, Content: value, IsCorrect: pgtype.Bool{Bool: choice.Correct, Valid: true}})
				if err != nil {
					return nil, err
				}
				if count != 1 {
					return nil, pgx.ErrNoRows
				}
			}
		}
		return map[string]bool{"saved": true}, nil
	})
}
func (p paperImports) publish(w http.ResponseWriter, r *http.Request, owner pgtype.UUID) {
	p.withDraft(w, r, owner, func(ctx context.Context, q *dbgen.Queries, exam dbgen.Exam, job dbgen.ImportJob) (any, error) {
		if job.Status != "succeeded" {
			return nil, apiProblem{409, "draft_unavailable", "Wait for conversion to finish."}
		}
		blocked, err := q.HasUnresolvedImportRegions(ctx, job.ID)
		if err != nil {
			return nil, err
		}
		if blocked {
			return nil, apiProblem{409, "unresolved_import_regions", "Resolve the flagged source regions before publishing this paper."}
		}
		_, err = q.PublishImportExam(ctx, dbgen.PublishImportExamParams{ID: exam.ID, OwnerID: owner})
		return map[string]string{"id": exam.ID.String()}, err
	})
}
func (p paperImports) runWorker() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		q := dbgen.New(p.db)
		if err := p.cleanupDeletedPDFs(ctx, q); err != nil {
			log.Printf("Could not clean up deleted PDFs: %v", err)
		}
		err := q.ExpireImportJobs(ctx)
		var job dbgen.ImportJob
		if err == nil {
			job, err = q.ClaimImportJob(ctx)
		}
		cancel()
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			log.Printf("Import worker could not claim a job: %v", err)
			continue
		}
		ctx, cancel = context.WithTimeout(context.Background(), 7*time.Minute)
		go p.watchImportClaim(ctx, cancel, job)
		err = p.convert(ctx, job)
		cancel()
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		log.Printf("Import job %s: %v", job.ID.String(), err)
		message := "The PDF could not be converted. Try again or upload a clearer copy."
		var problem apiProblem
		if errors.As(err, &problem) {
			message = problem.message
		}
		ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		if err = q.FailImportJob(ctx, dbgen.FailImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken, ErrorMessage: pgtype.Text{String: message, Valid: true}}); err != nil {
			log.Printf("Import worker could not record failure: %v", err)
		}
		cancel()
	}
}

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
	"github.com/minwaiphyo/exam-sim/api/internal/structure"
)

func TestStructuredImportSavesQuestionsAnswersAndCrops(t *testing.T) {
	ctx := context.Background()
	a := localAuth{db: authTestDatabase(t)}
	owner, cookie := createDashboardAccount(t, a, "structured-import@example.test")
	q := dbgen.New(a.db)
	exam, err := q.CreateImportExam(ctx, dbgen.CreateImportExamParams{OwnerID: owner, Title: "Structured draft"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.db.Exec(ctx, `
		WITH document AS (
		    INSERT INTO documents (owner_id,object_key,original_filename,content_type,size_bytes,page_count,upload_status)
		    VALUES ($1,'structured.pdf','structured.pdf','application/pdf',100,2,'ready') RETURNING id
		), attached AS (
		    INSERT INTO exam_documents (exam_id,role,document_id) SELECT $2,'question_paper',id FROM document RETURNING document_id
		)
		INSERT INTO import_jobs (exam_id,question_document_id,run_number,pages_total) SELECT $2,document_id,1,2 FROM attached
	`, owner, exam.ID); err != nil {
		t.Fatal(err)
	}
	job, err := q.ClaimImportJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := q.GetImportDocument(ctx, job.QuestionDocumentID)
	if err != nil {
		t.Fatal(err)
	}
	figure := extraction.Visual{Kind: "figure", Box: extraction.Box{Left: 10, Top: 20, Right: 300, Bottom: 200}}
	formula := extraction.Visual{Kind: "figure", Box: extraction.Box{Left: 60, Top: 300, Right: 200, Bottom: 330}}
	converted := extraction.Document{Version: "hybrid-v1", Pages: []extraction.Page{
		{Number: 1, Width: 600, Height: 800, Visuals: []extraction.Visual{figure, formula}},
		{Number: 2, Width: 600, Height: 800},
	}}
	yes, no := true, false
	result := structure.Result{Model: "fake", Questions: []structure.Question{
		{Number: "1", Topic: "Search", MultiSelect: true, FirstPage: 1, LastPage: 2, Marks: "2.0",
			Blocks:      []structure.Block{{Kind: "text", Text: "Which algorithms are complete?", Region: -1}, {Kind: "figure", Page: 1, Region: 0}},
			Choices:     []structure.Choice{{Label: "A", Text: "BFS", Correct: &yes}, {Label: "B", Text: "DFS", Correct: &no}, {Label: "C", Text: "IDS", Correct: &yes}, {Label: "D", Correct: &no, Blocks: []structure.Block{{Kind: "figure", Page: 1, Region: 1}}}},
			Explanation: "DFS can loop forever."},
		{Number: "2", FirstPage: 2, LastPage: 2, Marks: "0.5", ModelAnswer: "0.88",
			Blocks: []structure.Block{{Kind: "text", Text: "What is the entropy? ____", Region: -1}}},
	}, Issues: []structure.Issue{{Page: 2, Severity: "warning", Reason: "Check question 2."}}}
	p := paperImports{localAuth: a, dir: t.TempDir()}
	if err := p.saveStructured(ctx, job, doc, converted, result, map[string]string{}, extraction.DefaultConfidencePolicy()); err != nil {
		t.Fatal(err)
	}

	var status, version string
	if err := a.db.QueryRow(ctx, `SELECT status, extraction_version FROM import_jobs WHERE id=$1`, job.ID).Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != "succeeded" || version != "hybrid-v1+"+structure.Version {
		t.Fatalf("job %s %s", status, version)
	}
	var marks, explanation, answer string
	if err := a.db.QueryRow(ctx, `SELECT marks::text, coalesce(explanation,''), (SELECT model_answer FROM questions WHERE exam_id=$1 AND position=2)
		FROM questions WHERE exam_id=$1 AND position=1`, exam.ID).Scan(&marks, &explanation, &answer); err != nil {
		t.Fatal(err)
	}
	if marks != "2.0" || explanation != "DFS can loop forever." || answer != "0.88" {
		t.Fatalf("details: marks %q explanation %q answer %q", marks, explanation, answer)
	}
	var correct int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM question_choices c JOIN questions q ON q.id=c.question_id
		WHERE q.exam_id=$1 AND c.is_correct`, exam.ID).Scan(&correct); err != nil {
		t.Fatal(err)
	}
	if correct != 2 {
		t.Fatalf("%d correct options stored", correct)
	}
	var issues int
	if err := a.db.QueryRow(ctx, `SELECT count(*) FROM import_review_issues WHERE job_id=$1 AND reason='Check question 2.'`, job.ID).Scan(&issues); err != nil || issues != 1 {
		t.Fatalf("issues %d, %v", issues, err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/imports/{id}", a.withDashboardAccount(p.review))
	request := httptest.NewRequest(http.MethodGet, "/api/imports/"+exam.ID.String(), nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("review returned %d: %s", response.Code, response.Body.String())
	}
	var draft []draftQuestion
	if err := json.Unmarshal(response.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	if len(draft) != 2 || draft[0].Type != "multiple_choice" || len(draft[0].Blocks) != 2 || draft[0].Blocks[1].Type != "figure" || draft[0].Blocks[1].SourceID == "" {
		t.Fatalf("draft: %+v", draft)
	}
	if d := draft[0].Choices[3]; d.Label != "D" || len(d.Blocks) != 1 || d.Blocks[0].SourceID == "" || d.Text != "Option D" {
		t.Fatalf("picture option: %+v", d)
	}
	if len(draft[0].SourcePages) != 2 || draft[1].Type != "short_answer" {
		t.Fatalf("draft pages/types: %+v", draft)
	}
	if draft[0].Selection != "multiple" || draft[1].Selection != "" {
		t.Fatalf("selection: %q %q", draft[0].Selection, draft[1].Selection)
	}

	// A multiple-select answer lists the chosen options; the server checks
	// each one.
	questions, err := q.ListAttemptQuestions(ctx, exam.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := q.ListAttemptQuestionChoiceIDs(ctx, questions[0].ID)
	if err != nil || len(ids) != 4 {
		t.Fatalf("choices %v %v", ids, err)
	}
	first, third, fourth := ids[0].String(), ids[2].String(), ids[3].String()
	valid := attemptResponse{Value: first + " ," + third, Eliminated: []string{fourth}}
	if err := validateAttemptAnswer(ctx, q, questions[0], &valid); err != nil || valid.Value != first+","+third {
		t.Fatalf("valid selection rejected: %v %q", err, valid.Value)
	}
	for name, bad := range map[string]attemptResponse{
		"repeated option":   {Value: first + "," + first},
		"unknown option":    {Value: first + ",00000000-0000-4000-8000-000000000999"},
		"eliminated choice": {Value: first, Eliminated: []string{first}},
	} {
		if err := validateAttemptAnswer(ctx, q, questions[0], &bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	// Saving the draft keeps the mode consistent with the marked answers.
	save := func(body string) *httptest.ResponseRecorder {
		mux := http.NewServeMux()
		mux.HandleFunc("PUT /api/imports/{id}/draft", a.withDashboardAccount(p.save))
		req := httptest.NewRequest("PUT", "/api/imports/"+exam.ID.String()+"/draft", strings.NewReader(body))
		req.AddCookie(cookie)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		return out
	}
	edit := draft[0]
	edit.Selection = ""
	body, _ := json.Marshal([]draftQuestion{edit})
	if response := save(string(body)); response.Code != http.StatusBadRequest {
		t.Fatalf("two correct options in single-select mode: %d %s", response.Code, response.Body.String())
	}
	for i := range edit.Choices {
		edit.Choices[i].Correct = i == 1
	}
	body, _ = json.Marshal([]draftQuestion{edit})
	if response := save(string(body)); response.Code != http.StatusOK {
		t.Fatalf("single-select save: %d %s", response.Code, response.Body.String())
	}
	if stored, _ := q.GetDraftQuestionContent(ctx, dbgen.GetDraftQuestionContentParams{ExamID: exam.ID, ID: questions[0].ID}); contentSelection(stored) != "single" || !strings.Contains(string(stored), `"choices"`) {
		t.Fatalf("content after switching to single: %s", stored)
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
	"github.com/minwaiphyo/exam-sim/api/internal/examparse"
)

func TestHybridAnswerKeyValidatesGridAndLabels(t *testing.T) {
	index := indexImportAnswers([]string{"Question    Answer\n1    B    2    (A)\n3. Explanation\n4. B\n4. C"})
	question := examparse.Question{Choices: []examparse.Choice{{Label: "A"}, {Label: "B"}}}
	if answer, found := verifiedImportAnswer(question, index["1"]); !found || answer != "B" {
		t.Fatal("first column of key grid was not recovered")
	}
	if answer, found := verifiedImportAnswer(question, index["2"]); !found || answer != "A" {
		t.Fatal("second column of key grid was not recovered")
	}
	if answer, found := verifiedImportAnswer(examparse.Question{}, index["3"]); !found || answer != "Explanation" {
		t.Fatal("model answer was not recovered")
	}
	for _, candidate := range []string{index["4"], "Z", "A, B"} {
		if answer, found := verifiedImportAnswer(question, candidate); found || answer != "" {
			t.Fatalf("ambiguous or invalid label %q should remain unanswered", candidate)
		}
	}
}

func TestHybridPrivatePDF(t *testing.T) {
	path := os.Getenv("EXAMSIM_TEST_OCR_PDF")
	if path == "" {
		t.Skip("set EXAMSIM_TEST_OCR_PDF to run the private benchmark through the importer")
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	a := localAuth{db: authTestDatabase(t)}
	_, cookie := createDashboardAccount(t, a, "hybrid-full@example.test")
	_, other := createDashboardAccount(t, a, "hybrid-full-other@example.test")
	p := paperImports{localAuth: a, dir: t.TempDir(), hybrid: true}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/imports", a.withDashboardAccount(p.upload))
	mux.HandleFunc("GET /api/imports/{id}", a.withDashboardAccount(p.review))
	mux.HandleFunc("POST /api/imports/{id}/cancel", a.withDashboardAccount(p.cancelImport))
	mux.HandleFunc("POST /api/imports/{id}/retry", a.withDashboardAccount(p.retry))
	mux.HandleFunc("GET /api/imports/{id}/crops/{sourceId}", a.withDashboardAccount(p.draftCrop))
	mux.HandleFunc("POST /api/imports/{id}/publish", a.withDashboardAccount(p.publish))
	mux.HandleFunc("GET /api/attempts/{id}/crops/{sourceId}", a.withDashboardAccount(p.attemptCrop))
	a.registerAttemptRoutes(mux)
	call := func(method, url string, body io.Reader, contentType string, identity *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequestWithContext(ctx, method, url, body)
		request.AddCookie(identity)
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, request)
		if result.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, url, result.Code, want, result.Body.String())
		}
		return result
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	attachment, err := form.CreateFormFile("question_paper", "benchmark.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(attachment, file); err != nil {
		t.Fatal(err)
	}
	if err = form.Close(); err != nil {
		t.Fatal(err)
	}
	upload := call(http.MethodPost, "/api/imports", &body, form.FormDataContentType(), cookie, http.StatusCreated)
	var paper importedPaper
	if err = json.Unmarshal(upload.Body.Bytes(), &paper); err != nil {
		t.Fatal(err)
	}
	base := "/api/imports/" + paper.ID
	call(http.MethodPost, base+"/cancel", nil, "", other, http.StatusNotFound)
	call(http.MethodPost, base+"/cancel", nil, "", cookie, http.StatusOK)
	call(http.MethodPost, base+"/cancel", nil, "", cookie, http.StatusConflict)
	call(http.MethodPost, base+"/retry", nil, "", cookie, http.StatusOK)
	job, err := dbgen.New(a.db).ClaimImportJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if job.RunNumber != 2 {
		t.Fatalf("claimed run %d after cancellation, want retry run 2", job.RunNumber)
	}
	if err = p.convertHybrid(ctx, job); err != nil {
		t.Fatal(err)
	}
	draft := call(http.MethodGet, base, nil, "", cookie, http.StatusOK)
	var questions []draftQuestion
	if err = json.Unmarshal(draft.Body.Bytes(), &questions); err != nil {
		t.Fatal(err)
	}
	if len(questions) != 20 {
		t.Fatalf("exported %d questions, want 20", len(questions))
	}
	q5 := questions[4]
	for _, expected := range []string{"In preparation", "$X", "$7,000", "tuition payments"} {
		if !strings.Contains(strings.Join(strings.Fields(q5.Prompt), " "), expected) {
			t.Errorf("question 5 is missing %q", expected)
		}
	}
	if len(q5.Choices) != 5 || !strings.Contains(questions[5].Prompt, "___") {
		t.Fatal("question 5 choices or question 6 blank missing")
	}
	var cropIDs []string
	for _, q := range questions[14:16] {
		for _, block := range q.Blocks {
			if block.Type == "table" {
				cropIDs = append(cropIDs, block.SourceID)
			}
		}
	}
	if len(cropIDs) != 2 {
		t.Fatalf("expected two table crops, got %d", len(cropIDs))
	}
	for _, id := range cropIDs {
		cropPath := base + "/crops/" + id
		image := call(http.MethodGet, cropPath, nil, "", cookie, http.StatusOK)
		if shape, err := png.DecodeConfig(image.Body); err != nil || shape.Width < 100 || shape.Height < 30 {
			t.Fatalf("invalid table crop dimensions: %+v, %v", shape, err)
		}
		call(http.MethodGet, cropPath, nil, "", other, http.StatusNotFound)
	}
	call(http.MethodPost, base+"/publish", nil, "", cookie, http.StatusOK)
	started := call(http.MethodPost, "/api/exams/"+paper.ID+"/attempts", nil, "", cookie, http.StatusCreated)
	var player playerState
	if err = json.Unmarshal(started.Body.Bytes(), &player); err != nil {
		t.Fatal(err)
	}
	for i, id := range cropIDs {
		playerQuestion := player.Questions[14+i]
		found := false
		for _, block := range playerQuestion.Blocks {
			found = found || block.Type == "table" && block.SourceID == id
		}
		if !found || len(playerQuestion.Choices) != 5 {
			t.Fatalf("attempt question %d missing table or interactive choices", 15+i)
		}
		cropPath := "/api/attempts/" + player.ID + "/crops/" + id
		call(http.MethodGet, cropPath, nil, "", cookie, http.StatusOK)
		call(http.MethodGet, cropPath, nil, "", other, http.StatusNotFound)
	}
}

func TestHybridCriticalRegionBlocksPublicationUntilRepaired(t *testing.T) {
	ctx := context.Background()
	a := localAuth{db: authTestDatabase(t)}
	owner, cookie := createDashboardAccount(t, a, "hybrid-review@example.test")
	_, other := createDashboardAccount(t, a, "hybrid-other@example.test")
	q := dbgen.New(a.db)
	exam, err := q.CreateImportExam(ctx, dbgen.CreateImportExamParams{OwnerID: owner, Title: "OCR safety draft"})
	if err != nil {
		t.Fatal(err)
	}
	var issue string
	err = a.db.QueryRow(ctx, `
		WITH document AS (
		    INSERT INTO documents (owner_id,object_key,original_filename,content_type,size_bytes,page_count,upload_status)
		    VALUES ($1,'hybrid-fixture.pdf','hybrid-fixture.pdf','application/pdf',100,1,'ready') RETURNING id
		)
		INSERT INTO exam_documents (exam_id,role,document_id)
		SELECT $2,'question_paper',id FROM document RETURNING document_id
	`, owner, exam.ID).Scan(new(string))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.db.Exec(ctx, `INSERT INTO import_jobs (exam_id,question_document_id,run_number,pages_total)
		SELECT exam_id,document_id,1,1 FROM exam_documents WHERE exam_id=$1`, exam.ID); err != nil {
		t.Fatal(err)
	}
	job, err := q.ClaimImportJob(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.db.QueryRow(ctx, `INSERT INTO import_review_issues(job_id,page_number,severity,reason)
		VALUES($1,1,'critical','Unidentified question region') RETURNING id::text`, job.ID).Scan(&issue); err != nil {
		t.Fatal(err)
	}
	if _, err = q.CompleteImportJob(ctx, dbgen.CompleteImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken}); err != nil {
		t.Fatal(err)
	}

	p := paperImports{localAuth: a, dir: t.TempDir()}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/imports/{id}/publish", a.withDashboardAccount(p.publish))
	mux.HandleFunc("POST /api/imports/{id}/issues/{issueId}/resolve", a.withDashboardAccount(p.resolveImportRegion))
	path := "/api/imports/" + exam.ID.String()
	call := func(url, body string, cookie *http.Cookie, want int) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
		request.AddCookie(cookie)
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, request)
		if result.Code != want {
			t.Fatalf("%s returned %d, want %d: %s", url, result.Code, want, result.Body.String())
		}
	}
	call(path+"/publish", "", cookie, 409)
	_, err = q.PublishImportExam(ctx, dbgen.PublishImportExamParams{ID: exam.ID, OwnerID: owner})
	requireExamConstraint(t, err, "exams_import_regions_resolved")
	repair := path + "/issues/" + issue + "/resolve"
	payload := `{"prompt":"Verified original question","choices":["First option","Second option"]}`
	call(repair, payload, other, 404)
	call(repair, `{"prompt":""}`, cookie, 400)
	call(path+"/publish", "", cookie, 409)
	call(repair, payload, cookie, 200)
	call(path+"/publish", "", cookie, 409)
	call(repair, `{"prompt":"Second question in the region","regionComplete":true}`, cookie, 200)
	call(path+"/publish", "", cookie, 200)
}

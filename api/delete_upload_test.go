package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

func TestDeleteUploadedExam(t *testing.T) {
	ctx := context.Background()
	a := localAuth{db: authTestDatabase(t)}
	ownerID, owner := createDashboardAccount(t, a, "delete-owner@example.test")
	_, other := createDashboardAccount(t, a, "delete-other@example.test")
	p := paperImports{localAuth: a, dir: t.TempDir()}
	q := dbgen.New(a.db)
	mux := http.NewServeMux()
	a.registerDashboardRoutes(mux)
	a.registerAttemptRoutes(mux)
	mux.HandleFunc("DELETE /api/exams/{id}", a.withDashboardAccount(p.deleteExam))
	mux.HandleFunc("GET /api/documents/{id}", a.withDashboardAccount(p.document))

	call := func(t *testing.T, method, path, body string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.Code, want, res.Body.String())
		}
		return res
	}
	idFromSQL := func(t *testing.T, sql string, args ...any) pgtype.UUID {
		t.Helper()
		var id pgtype.UUID
		if err := a.db.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	execute := func(t *testing.T, sql string, args ...any) {
		t.Helper()
		if _, err := a.db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	for _, state := range []string{"queued", "published"} {
		t.Run(state, func(t *testing.T) {
			examID := idFromSQL(t, "INSERT INTO exams (owner_id, title) VALUES ($1, $2) RETURNING id", ownerID, state)
			key := state + ".pdf"
			documentID := idFromSQL(t, `INSERT INTO documents
				(owner_id, object_key, original_filename, content_type, size_bytes, page_count, upload_status)
				VALUES ($1, $2, $2, 'application/pdf', 40, 1, 'ready') RETURNING id`, ownerID, key)
			file := filepath.Join(p.dir, key)
			if err := os.WriteFile(file, []byte("Test fixture for storage cleanup"), 0600); err != nil {
				t.Fatal(err)
			}
			execute(t, "INSERT INTO exam_documents (exam_id, role, document_id) VALUES ($1, 'question_paper', $2)", examID, documentID)
			jobID := idFromSQL(t, `INSERT INTO import_jobs (exam_id, question_document_id, pages_total)
				VALUES ($1, $2, 1) RETURNING id`, examID, documentID)
			examURL := "/api/exams/" + examID.String()
			documentURL := "/api/documents/" + documentID.String()

			if state == "published" {
				execute(t, "UPDATE import_jobs SET status = 'processing', started_at = clock_timestamp() WHERE id = $1", jobID)
				questionID := idFromSQL(t, `INSERT INTO questions (exam_id, position, type, prompt)
					VALUES ($1, 1, 'short_answer', 'Explain your answer.') RETURNING id`, examID)
				execute(t, `INSERT INTO question_sources (exam_id, question_id, document_role, document_id, kind, page_number)
					VALUES ($1, $2, 'question_paper', $3, 'prompt', 1)`, examID, questionID, documentID)
				execute(t, "UPDATE import_jobs SET status = 'succeeded', finished_at = clock_timestamp() WHERE id = $1", jobID)
				execute(t, "UPDATE exams SET publication_state = 'published', published_at = clock_timestamp() WHERE id = $1", examID)
				// Published attachments are immutable while the exam still exists.
				_, err := a.db.Exec(ctx, "DELETE FROM exam_documents WHERE exam_id = $1 AND role = 'question_paper'", examID)
				requireExamConstraint(t, err, "exam_documents_published_locked")
				attempt := decodeDashboardResponse[playerState](t, call(t, "POST", examURL+"/attempts", "", owner, 201), 201)
				attemptURL := "/api/attempts/" + attempt.ID
				call(t, "PUT", attemptURL+"/answers/"+questionID.String(), `{"expectedRevision":0,"response":{"value":"Answer","flagged":false,"eliminated":[]}}`, owner, 200)
				t.Cleanup(func() {
					var count int
					if err := a.db.QueryRow(ctx, "SELECT count(*) FROM attempt_answers WHERE exam_id = $1", examID).Scan(&count); err != nil || count != 0 {
						t.Errorf("attempt answer cleanup: count=%d, err=%v", count, err)
					}
				})
			}

			call(t, "DELETE", examURL, "", nil, 401)
			call(t, "DELETE", examURL, "", other, 404)
			call(t, "GET", documentURL, "", owner, 200)
			call(t, "DELETE", examURL, "", owner, 204)
			var attachmentExists bool
			if err := a.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM exam_documents WHERE exam_id = $1)", examID).Scan(&attachmentExists); err != nil {
				t.Fatal(err)
			}
			if attachmentExists {
				t.Fatal("deleting the exam did not cascade to its attachments")
			}
			call(t, "DELETE", examURL, "", owner, 404)
			call(t, "POST", examURL+"/attempts", "", owner, 404)
			call(t, "GET", documentURL, "", owner, 404)
			keys, err := q.ListPendingPDFDeletions(ctx)
			if err != nil || len(keys) != 1 || keys[0] != key {
				t.Fatalf("PDF cleanup queue: %v, err=%v", keys, err)
			}
			if err := p.cleanupDeletedPDFs(ctx, q); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Fatalf("expected the stored PDF to be removed, got %v", err)
			}
		})
	}
	demoURL := "/api/exams/00000000-0000-4000-8000-000000000101"
	attempt := decodeDashboardResponse[playerState](t, call(t, "POST", demoURL+"/attempts", "", owner, 201), 201)
	call(t, "DELETE", demoURL, "", owner, 404)
	call(t, "GET", demoURL, "", owner, 200)
	call(t, "POST", demoURL+"/attempts", "", owner, 200)
	call(t, "GET", "/api/attempts/"+attempt.ID, "", owner, 200)
	call(t, "GET", demoURL, "", other, 200)
	ownerExams := decodeDashboardResponse[dashboardExamList](t, call(t, "GET", "/api/exams", "", owner, 200), 200)
	otherExams := decodeDashboardResponse[dashboardExamList](t, call(t, "GET", "/api/exams", "", other, 200), 200)
	for _, list := range []dashboardExamList{ownerExams, otherExams} {
		if len(list.Exams) != 1 || !list.Exams[0].IsDemo || list.Exams[0].Title != "[Sample Paper] Introduction to Computer Science" {
			t.Fatalf("CS101 sample must remain available: %+v", list.Exams)
		}
	}
}

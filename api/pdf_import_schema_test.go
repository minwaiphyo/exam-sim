package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestPDFImportSchema(t *testing.T) {
	pool := authTestDatabase(t)
	ctx := context.Background()
	auth := localAuth{db: pool}
	accountID := func(email string) pgtype.UUID {
		t.Helper()
		createAuthTestAccount(t, auth, email)
		var id pgtype.UUID
		if err := pool.QueryRow(ctx, "SELECT id FROM local_accounts WHERE email = $1", email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	owner := accountID("import-owner@example.test")
	other := accountID("import-other@example.test")

	insertID := func(query string, args ...any) pgtype.UUID {
		t.Helper()
		var id pgtype.UUID
		if err := pool.QueryRow(ctx, query, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	execute := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(constraint, query string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, query, args...)
		requireExamConstraint(t, err, constraint)
	}

	var demoState string
	var demoPublished bool
	if err := pool.QueryRow(ctx, `
        SELECT publication_state, published_at = created_at FROM exams WHERE is_demo AND course = 'CS101'
    `).Scan(&demoState, &demoPublished); err != nil {
		t.Fatal(err)
	}
	if demoState != "published" || !demoPublished {
		t.Fatal("the migration must keep the seeded demo published")
	}

	draft := insertID("INSERT INTO exams (owner_id, title) VALUES ($1, 'Imported paper') RETURNING id", owner)
	insertDocument := "INSERT INTO documents (owner_id, object_key, original_filename) VALUES ($1, $2, 'paper.pdf') RETURNING id"
	paper := insertID(insertDocument, owner, "papers/original")
	foreignPaper := insertID(insertDocument, other, "papers/other-account")
	attach := "INSERT INTO exam_documents (exam_id, role, document_id) VALUES ($1, $2, $3)"

	reject("exam_documents_owner_check", attach, draft, "question_paper", foreignPaper)
	execute(attach, draft, "question_paper", paper)
	execute(attach, draft, "answer_key", paper)
	reject("exam_documents_pkey", attach, draft, "answer_key", paper)

	start := "INSERT INTO import_jobs (exam_id, question_document_id, answer_key_document_id) VALUES ($1, $2, $2)"
	reject("import_jobs_ready_inputs", start, draft, paper)
	reject("documents_ready_metadata_check", "UPDATE documents SET upload_status = 'ready' WHERE id = $1", paper)
	execute(`UPDATE documents SET upload_status = 'ready', content_type = 'application/pdf', size_bytes = 500, page_count = 2 WHERE id = $1`, paper)
	reject("documents_identity_immutable", "UPDATE documents SET object_key = 'papers/replacement' WHERE id = $1", paper)

	reject("import_jobs_ready_inputs", "INSERT INTO import_jobs (exam_id, question_document_id) VALUES ($1, $2)", draft, paper)
	original := insertID(start+" RETURNING id", draft, paper)
	reject("import_jobs_one_active_per_exam", start, draft, paper)
	reject("exam_documents_active_import_locked", "DELETE FROM exam_documents WHERE exam_id = $1 AND role = 'answer_key'", draft)

	question := insertID(`
        INSERT INTO questions (exam_id, position, type, prompt)
        VALUES ($1, 1, 'short_answer', 'Explain your answer') RETURNING id
    `, draft)
	publish := "UPDATE exams SET publication_state = 'published', published_at = now() WHERE id = $1"
	reject("exams_publication_requires_ready_draft", publish, draft)
	execute("UPDATE import_jobs SET status = 'failed', finished_at = now(), error_code = 'conversion_failed', error_message = 'Could not read the PDF.' WHERE id = $1", original)
	reject("exams_publication_requires_ready_draft", publish, draft)
	reject("import_jobs_status_transition", "UPDATE import_jobs SET status = 'queued' WHERE id = $1", original)

	retry := insertID(`
        INSERT INTO import_jobs (exam_id, question_document_id, answer_key_document_id, retry_of_job_id)
        VALUES ($1, $2, $2, $3) RETURNING id
    `, draft, paper, original)
	var run int
	if err := pool.QueryRow(ctx, "SELECT run_number FROM import_jobs WHERE id = $1", retry).Scan(&run); err != nil {
		t.Fatal(err)
	}
	if run != 2 {
		t.Fatalf("retry run number = %d, want 2", run)
	}
	execute("UPDATE import_jobs SET status = 'processing', started_at = now(), pages_total = 2 WHERE id = $1", retry)
	execute("UPDATE import_jobs SET status = 'succeeded', finished_at = now(), pages_processed = 2 WHERE id = $1", retry)

	addSource := `
        INSERT INTO question_sources (exam_id, question_id, document_role, document_id, kind, page_number)
        VALUES ($1, $2, 'answer_key', $3, 'solution', 2)
    `
	reject("question_sources_document_fkey", addSource, draft, question, foreignPaper)
	execute(addSource, draft, question, paper)
	execute(publish, draft)
	reject("exam_documents_published_locked", "DELETE FROM exam_documents WHERE exam_id = $1 AND role = 'answer_key'", draft)
	reject("exams_publication_immutable", "UPDATE exams SET publication_state = 'draft', published_at = NULL WHERE id = $1", draft)
	reject("import_jobs_requires_draft", start, draft, paper)
}

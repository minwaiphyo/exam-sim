package main

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestCS101SeedIsRepeatable(t *testing.T) {
	pool := authTestDatabase(t)
	ctx := context.Background()
	seed, err := os.ReadFile("db/migrations/00005_cs101_demo.sql")
	if err != nil {
		t.Fatal(err)
	}

	var questionID, replayedQuestionID pgtype.UUID
	selectQuestion := `
        SELECT question.id FROM questions AS question
        JOIN exams AS exam ON exam.id = question.exam_id
        WHERE exam.is_demo AND exam.course = 'CS101' AND question.position = 1
    `
	if err := pool.QueryRow(ctx, selectQuestion).Scan(&questionID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(seed)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, selectQuestion).Scan(&replayedQuestionID); err != nil {
		t.Fatal(err)
	}
	if questionID != replayedQuestionID {
		t.Fatal("replaying the seed replaced a published question")
	}

	var exams, mcqs, shortAnswers, choices, keys, preferences, attempts, answers int
	err = pool.QueryRow(ctx, `
        SELECT
            (SELECT count(*) FROM exams WHERE is_demo AND course = 'CS101' AND owner_id IS NULL),
            (SELECT count(*) FROM questions WHERE type = 'multiple_choice'),
            (SELECT count(*) FROM questions WHERE type = 'short_answer' AND model_answer IS NOT NULL),
            (SELECT count(*) FROM question_choices),
            (SELECT count(*) FROM question_choices WHERE is_correct),
            (SELECT count(*) FROM exam_preferences),
            (SELECT count(*) FROM attempts),
            (SELECT count(*) FROM attempt_answers)
    `).Scan(&exams, &mcqs, &shortAnswers, &choices, &keys, &preferences, &attempts, &answers)
	if err != nil {
		t.Fatal(err)
	}
	if exams != 1 || mcqs != 6 || shortAnswers != 4 || choices != 24 || keys != 6 {
		t.Fatalf("unexpected CS101 counts: exams=%d MCQs=%d short answers=%d choices=%d keys=%d",
			exams, mcqs, shortAnswers, choices, keys)
	}
	if preferences != 0 || attempts != 0 || answers != 0 {
		t.Fatalf("seed created student data: preferences=%d attempts=%d answers=%d", preferences, attempts, answers)
	}
}

func TestCoreExamConstraints(t *testing.T) {
	pool := authTestDatabase(t)
	ctx := context.Background()
	auth := localAuth{db: pool}
	email := "schema@example.test"
	createAuthTestAccount(t, auth, email)

	var accountID, demoExam, demoQuestion, privateExam, privateQuestion pgtype.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM local_accounts WHERE email = $1", email).Scan(&accountID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
        SELECT exam.id, question.id FROM exams AS exam
        JOIN questions AS question ON question.exam_id = exam.id
        WHERE exam.is_demo AND question.position = 1
    `).Scan(&demoExam, &demoQuestion); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(ctx, "INSERT INTO exams (title) VALUES ('Ownerless private paper')")
	requireExamConstraint(t, err, "exams_owner_required")

	if err := pool.QueryRow(ctx, `
        INSERT INTO exams (owner_id, title) VALUES ($1, 'Private paper') RETURNING id
    `, accountID).Scan(&privateExam); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
        INSERT INTO questions (exam_id, position, type, prompt)
        VALUES ($1, 1, 'short_answer', 'Explain your answer') RETURNING id
    `, privateExam).Scan(&privateQuestion); err != nil {
		t.Fatal(err)
	}

	insertAttempt := `
        INSERT INTO attempts (
            user_id, exam_id, current_question_id, current_question_entered_at, settings, deadline_at, idempotency_key
        )
        VALUES ($1, $2, $3, now(), '{}', now() + interval '1 hour', $4)
        RETURNING id
    `
	var attemptID, unused pgtype.UUID
	err = pool.QueryRow(ctx, insertAttempt, accountID, demoExam, privateQuestion, "different-exam").Scan(&unused)
	requireExamConstraint(t, err, "attempts_current_question_fkey")
	if err := pool.QueryRow(ctx, insertAttempt, accountID, demoExam, demoQuestion, "first-start").Scan(&attemptID); err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, insertAttempt, accountID, demoExam, demoQuestion, "second-start").Scan(&unused)
	requireExamConstraint(t, err, "attempts_one_active_per_user_exam")

	insertAnswer := "INSERT INTO attempt_answers (attempt_id, exam_id, question_id, flagged) VALUES ($1, $2, $3, true)"
	_, err = pool.Exec(ctx, insertAnswer, attemptID, demoExam, privateQuestion)
	requireExamConstraint(t, err, "attempt_answers_question_fkey")
	_, err = pool.Exec(ctx, insertAnswer, attemptID, privateExam, privateQuestion)
	requireExamConstraint(t, err, "attempt_answers_attempt_fkey")
	if _, err := pool.Exec(ctx, insertAnswer, attemptID, demoExam, demoQuestion); err != nil {
		t.Fatal(err)
	}

	_, err = pool.Exec(ctx, "UPDATE attempts SET status = 'submitted' WHERE id = $1", attemptID)
	requireExamConstraint(t, err, "attempts_submission_check")
	if _, err = pool.Exec(ctx, `
        UPDATE attempts SET status = 'submitted', submitted_at = now(), submission_reason = 'manual'
        WHERE id = $1
    `, attemptID); err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, insertAttempt, accountID, demoExam, demoQuestion, "first-start").Scan(&unused)
	requireExamConstraint(t, err, "attempts_start_request_key")
	if err = pool.QueryRow(ctx, insertAttempt, accountID, demoExam, demoQuestion, "second-start").Scan(&unused); err != nil {
		t.Fatal(err)
	}
}

func requireExamConstraint(t *testing.T, err error, name string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != name {
		t.Fatalf("expected violation of %s, got %v", name, err)
	}
}

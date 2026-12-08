-- name: LockExamStudent :exec
SELECT id FROM local_accounts WHERE id = $1 FOR UPDATE;

-- name: AttemptClock :one
SELECT clock_timestamp()::timestamptz;

-- name: FindAttemptStartKey :one
SELECT * FROM attempts WHERE user_id = $1 AND exam_id = $2 AND idempotency_key = $3;

-- name: LockActiveExamAttempt :one
SELECT * FROM attempts WHERE user_id = $1 AND exam_id = $2 AND status = 'in_progress' FOR UPDATE;

-- name: LockOwnedAttempt :one
SELECT * FROM attempts WHERE id = $1 AND user_id = $2 FOR UPDATE;

-- name: FirstExamQuestion :one
SELECT id FROM questions WHERE exam_id = $1 ORDER BY position LIMIT 1;

-- name: CreateOwnedAttempt :one
INSERT INTO attempts (
    user_id, exam_id, current_question_id, settings, started_at, deadline_at,
    current_question_entered_at, idempotency_key
)
VALUES ($1, $2, $3, $4, $5, $6, $5, $7)
RETURNING *;

-- name: ListOwnedExamAttempts :many
SELECT * FROM attempts WHERE user_id = $1 AND exam_id = $2 ORDER BY started_at DESC, id DESC;

-- name: GetAttemptExamTitle :one
SELECT title FROM exams WHERE id = $1;

-- name: ListAttemptQuestions :many
SELECT * FROM questions WHERE exam_id = $1 ORDER BY position;

-- name: ListAttemptChoices :many
SELECT choice.* FROM question_choices AS choice JOIN questions AS question ON question.id = choice.question_id
WHERE question.exam_id = $1 ORDER BY question.position, choice.position;

-- name: ListAttemptAnswers :many
SELECT * FROM attempt_answers WHERE attempt_id = $1;

-- name: GetAttemptQuestion :one
SELECT * FROM questions WHERE exam_id = $1 AND id = $2;

-- name: ListAttemptQuestionChoiceIDs :many
SELECT id FROM question_choices WHERE question_id = $1;

-- name: SaveOwnedAttemptAnswer :one
INSERT INTO attempt_answers (attempt_id, exam_id, question_id, response, flagged, eliminated_choices, revision, saved_at)
VALUES ($1, $2, $3, $4, $5, $6, 1, sqlc.arg(saved_at)::timestamptz)
ON CONFLICT (attempt_id, question_id) DO UPDATE SET
    response = EXCLUDED.response, flagged = EXCLUDED.flagged, eliminated_choices = EXCLUDED.eliminated_choices,
    revision = attempt_answers.revision + 1, saved_at = EXCLUDED.saved_at
WHERE attempt_answers.revision = sqlc.arg(expected_revision)::integer
RETURNING revision, saved_at;

-- name: GetAttemptAnswerRevision :one
SELECT revision FROM attempt_answers WHERE attempt_id = $1 AND question_id = $2;

-- name: AddOwnedAttemptQuestionTime :exec
INSERT INTO attempt_answers (attempt_id, exam_id, question_id, time_spent_seconds)
VALUES ($1, $2, $3, $4)
ON CONFLICT (attempt_id, question_id) DO UPDATE SET
    time_spent_seconds = attempt_answers.time_spent_seconds + EXCLUDED.time_spent_seconds;

-- name: SetOwnedAttemptQuestion :one
UPDATE attempts SET current_question_id = $2, current_question_entered_at = $3 WHERE id = $1 RETURNING *;

-- name: FinalizeOwnedAttempt :one
UPDATE attempts SET status = 'submitted', submitted_at = $2, submission_reason = $3 WHERE id = $1 RETURNING *;

-- name: GetPublishedExamPDF :one
SELECT document.id, document.original_filename
FROM exam_documents AS link
JOIN documents AS document ON document.id = link.document_id AND document.upload_status = 'ready'
WHERE link.exam_id = $1 AND link.role = $2;

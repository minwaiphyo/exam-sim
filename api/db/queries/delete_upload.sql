-- name: LockOwnedExamForDelete :one
SELECT id FROM exams
WHERE id = $1 AND owner_id = $2 AND NOT is_demo
FOR UPDATE;

-- name: LockExamDocumentsForDelete :many
SELECT d.id FROM documents d
WHERE EXISTS (SELECT 1 FROM exam_documents ed WHERE ed.exam_id = $1 AND ed.document_id = d.id)
ORDER BY d.id FOR UPDATE;

-- name: LockExamAttemptsForDelete :exec
SELECT id FROM attempts WHERE exam_id = $1 ORDER BY id FOR UPDATE;

-- name: DeleteExamAttemptAnswers :exec
DELETE FROM attempt_answers WHERE exam_id = $1;

-- name: DeleteExamAttempts :exec
DELETE FROM attempts WHERE exam_id = $1;

-- name: DeleteExamPreferences :exec
DELETE FROM exam_preferences WHERE exam_id = $1;

-- name: DeleteExamQuestionSources :exec
DELETE FROM question_sources WHERE exam_id = $1;

-- name: DeleteExamChoices :exec
DELETE FROM question_choices WHERE question_id IN (SELECT id FROM questions WHERE exam_id = $1);

-- name: DeleteExamQuestions :exec
DELETE FROM questions WHERE exam_id = $1;

-- name: DeleteExamImportJobs :exec
DELETE FROM import_jobs WHERE exam_id = $1;

-- name: DeleteUploadedExam :exec
DELETE FROM exams WHERE id = $1;

-- name: QueueUnlinkedPDFDeletions :exec
WITH removed AS (
    DELETE FROM documents d
    WHERE d.id = ANY(sqlc.arg(document_ids)::uuid[])
        AND d.owner_id = sqlc.arg(owner_id)::uuid
        AND NOT EXISTS (SELECT 1 FROM exam_documents ed WHERE ed.document_id = d.id)
        AND NOT EXISTS (SELECT 1 FROM import_jobs j WHERE j.question_document_id = d.id OR j.answer_key_document_id = d.id)
    RETURNING d.object_key
)
INSERT INTO pending_pdf_deletions (object_key)
SELECT object_key FROM removed
ON CONFLICT DO NOTHING;

-- name: ListPendingPDFDeletions :many
SELECT object_key FROM pending_pdf_deletions ORDER BY object_key LIMIT 50;

-- name: FinishPDFDeletion :exec
DELETE FROM pending_pdf_deletions WHERE object_key = $1;

-- name: LockPublishedExamForAttempt :one
SELECT id FROM exams WHERE id = $1 AND publication_state = 'published' FOR KEY SHARE;

-- name: CreateImportExam :one
INSERT INTO exams (owner_id, title, course)
VALUES ($1, $2, $3)
RETURNING *;

-- name: CreateImportDocument :one
INSERT INTO documents (owner_id, object_key, original_filename, content_type, size_bytes, page_count, upload_status)
VALUES ($1, $2, $3, 'application/pdf', $4, $5, 'ready')
RETURNING *;

-- name: AttachImportDocument :exec
INSERT INTO exam_documents (exam_id, role, document_id) VALUES ($1, $2, $3);

-- name: GetImportDocument :one
SELECT * FROM documents WHERE id = $1 AND upload_status = 'ready';

-- name: GetVisibleDocument :one
SELECT d.* FROM documents d
WHERE d.id = $1 AND d.upload_status = 'ready'
AND (d.owner_id = $2 OR EXISTS (
    SELECT 1 FROM exam_documents ed JOIN exams e ON e.id = ed.exam_id
    WHERE ed.document_id = d.id AND e.is_demo AND e.publication_state = 'published'
));

-- name: ListImportExams :many
SELECT e.* FROM exams e
WHERE e.owner_id = $1 AND e.publication_state = 'draft'
AND EXISTS (SELECT 1 FROM import_jobs j WHERE j.exam_id = e.id)
ORDER BY e.created_at DESC, e.id;

-- name: LockImportExam :one
SELECT * FROM exams WHERE id = $1 AND owner_id = $2 AND publication_state = 'draft' FOR UPDATE;

-- name: LatestImportJob :one
SELECT * FROM import_jobs WHERE exam_id = $1 ORDER BY run_number DESC LIMIT 1;

-- name: QueueImportJob :one
INSERT INTO import_jobs (exam_id, question_document_id, answer_key_document_id, run_number, pages_total, retry_of_job_id)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: ExpireImportJobs :exec
UPDATE import_jobs SET status = 'failed', finished_at = clock_timestamp(), claim_token = NULL,
lease_expires_at = NULL, error_code = 'worker_interrupted', error_message = 'Conversion was interrupted. Please retry.'
WHERE status = 'processing' AND lease_expires_at <= clock_timestamp();

-- name: ClaimImportJob :one
WITH next_job AS (
    SELECT id FROM import_jobs WHERE status = 'queued'
    ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
)
UPDATE import_jobs j SET status = 'processing', started_at = clock_timestamp(),
claim_token = gen_random_uuid(), lease_expires_at = clock_timestamp() + interval '8 minutes'
FROM next_job WHERE j.id = next_job.id RETURNING j.*;

-- name: LockClaimedImportJob :one
SELECT * FROM import_jobs WHERE id = $1 AND claim_token = $2 AND status = 'processing'
AND lease_expires_at > clock_timestamp() FOR UPDATE;

-- name: SaveImportProgress :execrows
UPDATE import_jobs SET pages_processed = $3 WHERE id = $1 AND claim_token = $2 AND status = 'processing';

-- name: CompleteImportJob :execrows
UPDATE import_jobs SET status = 'succeeded', finished_at = clock_timestamp(), pages_processed = COALESCE(pages_total, pages_processed),
claim_token = NULL, lease_expires_at = NULL WHERE id = $1 AND claim_token = $2 AND status = 'processing';

-- name: FailImportJob :exec
UPDATE import_jobs SET status = 'failed', finished_at = clock_timestamp(),
claim_token = NULL, lease_expires_at = NULL, error_code = 'conversion_failed', error_message = $3
WHERE id = $1 AND claim_token = $2 AND status = 'processing';

-- name: CreateImportedQuestion :one
INSERT INTO questions (exam_id, position, type, prompt, model_answer)
VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: CreateImportedChoice :exec
INSERT INTO question_choices (question_id, position, label, content, is_correct)
VALUES ($1, $2, $3, $4, $5);

-- name: CreateImportedSource :exec
INSERT INTO question_sources (exam_id, question_id, document_role, document_id, kind, page_number)
VALUES ($1, $2, 'question_paper', $3, 'prompt', $4);

-- name: UpdateImportedQuestion :execrows
UPDATE questions SET prompt = $3, model_answer = $4 WHERE exam_id = $1 AND id = $2;

-- name: UpdateImportedChoice :execrows
UPDATE question_choices c SET content = $3, is_correct = $4
WHERE c.question_id = $1 AND c.id = $2;

-- name: PublishImportExam :execrows
UPDATE exams SET publication_state = 'published', published_at = clock_timestamp(), updated_at = clock_timestamp()
WHERE id = $1 AND owner_id = $2 AND publication_state = 'draft';

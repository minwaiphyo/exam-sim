-- name: CancelImportJob :one
UPDATE import_jobs SET status = 'failed', finished_at = clock_timestamp(),
claim_token = NULL, lease_expires_at = NULL, error_code = 'cancelled', error_message = 'Conversion cancelled. You can retry the import.'
WHERE id = $1 AND status IN ('queued','processing') RETURNING *;

-- name: HasActiveImportClaim :one
SELECT EXISTS(SELECT 1 FROM import_jobs WHERE id = $1 AND claim_token = $2 AND status = 'processing');

-- name: SetImportExtraction :execrows
UPDATE import_jobs SET extraction_version = $3, extraction_config = $4
WHERE id = $1 AND claim_token = $2 AND status = 'processing';

-- name: AddImportReviewIssue :exec
INSERT INTO import_review_issues (job_id, page_number, severity, reason, evidence)
VALUES ($1, $2, $3, $4, $5);

-- name: ListImportReviewIssues :many
SELECT id, page_number, severity, reason, evidence, resolved_at
FROM import_review_issues WHERE job_id = $1
ORDER BY page_number, CASE severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END, id;

-- name: HasUnresolvedImportRegions :one
SELECT EXISTS (
    SELECT 1 FROM import_review_issues WHERE job_id = $1 AND severity = 'critical' AND resolved_at IS NULL
);

-- name: GetUnresolvedImportRegion :one
SELECT page_number FROM import_review_issues
WHERE id = $1 AND job_id = $2 AND severity = 'critical' AND resolved_at IS NULL
FOR UPDATE;

-- name: RepairImportQuestion :execrows
UPDATE questions q SET type = sqlc.arg(type), prompt = sqlc.arg(prompt), content = sqlc.narg(content),
    model_answer = CASE WHEN q.type = sqlc.arg(type) THEN q.model_answer ELSE NULL END
WHERE q.exam_id = sqlc.arg(exam_id) AND q.id = sqlc.arg(id)
AND EXISTS (
    SELECT 1 FROM question_sources s WHERE s.question_id = q.id AND s.kind = 'prompt' AND s.page_number = sqlc.arg(page_number)
);

-- name: ListDraftRepairChoiceText :many
SELECT content FROM question_choices
WHERE question_id = $1 AND label = chr(64 + position) ORDER BY position;

-- name: DeleteImportQuestionChoices :exec
DELETE FROM question_choices WHERE question_id = $1;

-- name: ListDraftQuestionPages :many
SELECT question_id, array_agg(DISTINCT page_number ORDER BY page_number)::integer[] AS pages
FROM question_sources WHERE exam_id = $1 AND kind = 'prompt' GROUP BY question_id;

-- name: GetDraftQuestionContent :one
SELECT content FROM questions WHERE exam_id = $1 AND id = $2;

-- name: ResolveImportRegion :exec
UPDATE import_review_issues SET resolved_at = clock_timestamp() WHERE id = $1;

-- name: AddHybridQuestion :one
INSERT INTO questions (exam_id, position, type, prompt, content)
VALUES ($1, $2, $3, $4, $5) RETURNING id;

-- name: AddCropQuestionSource :one
INSERT INTO question_sources (exam_id, question_id, document_role, document_id, kind, page_number, bounding_box)
VALUES ($1, $2, 'question_paper', $3, 'prompt', $4, $5) RETURNING id;

-- name: SetHybridQuestionContent :exec
UPDATE questions SET content = $2 WHERE id = $1;

-- name: GetDraftQuestionCrop :one
SELECT d.object_key, s.page_number, s.bounding_box
FROM question_sources s JOIN documents d ON d.id = s.document_id JOIN exams e ON e.id = s.exam_id
WHERE s.id = $1 AND e.id = $2 AND e.owner_id = $3 AND e.publication_state = 'draft'
AND s.document_role = 'question_paper' AND s.kind = 'prompt' AND s.bounding_box IS NOT NULL;

-- name: GetAttemptQuestionCrop :one
SELECT d.object_key, s.page_number, s.bounding_box
FROM question_sources s JOIN documents d ON d.id = s.document_id JOIN attempts a ON a.exam_id = s.exam_id
WHERE s.id = $1 AND a.id = $2 AND a.user_id = $3
AND s.document_role = 'question_paper' AND s.kind = 'prompt' AND s.bounding_box IS NOT NULL
AND (a.status = 'submitted' OR a.settings->>'backwardNavigation' = 'true' OR a.current_question_id = s.question_id);

-- name: FindImportRegionPosition :one
SELECT (COALESCE((
    SELECT max(q.position) FROM questions q
    WHERE q.exam_id = sqlc.arg(exam_id) AND EXISTS (
        SELECT 1 FROM question_sources s WHERE s.question_id = q.id AND s.kind = 'prompt'
        AND s.page_number <= sqlc.arg(page_number)
    )
),0)+1)::integer AS position;

-- name: StageImportPositionShift :exec
UPDATE questions SET position = position + 1000
WHERE exam_id = $1 AND position >= $2;

-- name: CompleteImportPositionShift :exec
UPDATE questions SET position = position - 999
WHERE exam_id = $1 AND position >= 1000;

-- name: SetImportedQuestionDetails :exec
UPDATE questions SET explanation = sqlc.narg(explanation),
    marks = COALESCE(sqlc.narg(marks)::text::numeric, marks)
WHERE exam_id = sqlc.arg(exam_id) AND id = sqlc.arg(id);

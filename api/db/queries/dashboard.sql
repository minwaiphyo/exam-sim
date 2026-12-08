-- name: ListDashboardExams :many
SELECT
    exam.id, exam.title, exam.course, exam.is_demo,
    (SELECT count(*)::integer FROM questions WHERE exam_id = exam.id) AS question_count,
    COALESCE(preferences.duration_minutes, 60)::integer AS duration_minutes,
    active.id AS active_attempt_id,
    active.settings AS active_attempt_settings,
    active.started_at AS active_attempt_started_at,
    active.deadline_at AS active_attempt_deadline_at,
    latest.id AS latest_attempt_id,
    COALESCE(latest.status, '')::text AS latest_attempt_status,
    latest.started_at AS latest_attempt_started_at,
    latest.deadline_at AS latest_attempt_deadline_at,
    latest.submitted_at AS latest_attempt_submitted_at
FROM exams AS exam
LEFT JOIN exam_preferences AS preferences
    ON preferences.exam_id = exam.id AND preferences.user_id = sqlc.arg(user_id)::uuid
LEFT JOIN attempts AS active
    ON active.exam_id = exam.id AND active.user_id = sqlc.arg(user_id)::uuid
    AND active.status = 'in_progress' AND active.deadline_at > now()
LEFT JOIN LATERAL (
    SELECT attempt.id, attempt.status, attempt.started_at, attempt.deadline_at, attempt.submitted_at
    FROM attempts AS attempt
    WHERE attempt.exam_id = exam.id AND attempt.user_id = sqlc.arg(user_id)::uuid
    ORDER BY attempt.started_at DESC, attempt.id DESC
    LIMIT 1
) AS latest ON true
WHERE exam.publication_state = 'published'
    AND (exam.is_demo OR exam.owner_id = sqlc.arg(user_id)::uuid)
ORDER BY exam.created_at DESC, exam.id;

-- name: GetDashboardExam :one
SELECT
    exam.id, exam.title, exam.course, exam.description, exam.is_demo,
    (SELECT count(*)::integer FROM questions WHERE exam_id = exam.id) AS question_count,
    ARRAY(SELECT DISTINCT type FROM questions WHERE exam_id = exam.id ORDER BY type)::text[] AS question_types,
    COALESCE(preferences.duration_minutes, 60)::integer AS duration_minutes,
    COALESCE(preferences.backward_navigation, true)::boolean AS backward_navigation,
    COALESCE(preferences.basic_calculator, true)::boolean AS basic_calculator,
    preferences.reference_sheet
FROM exams AS exam
LEFT JOIN exam_preferences AS preferences
    ON preferences.exam_id = exam.id AND preferences.user_id = sqlc.arg(user_id)::uuid
WHERE exam.id = sqlc.arg(exam_id)::uuid
    AND exam.publication_state = 'published'
    AND (exam.is_demo OR exam.owner_id = sqlc.arg(user_id)::uuid);

-- name: SaveDashboardExamPreferences :one
INSERT INTO exam_preferences (
    user_id, exam_id, duration_minutes, backward_navigation, basic_calculator, reference_sheet
)
SELECT sqlc.arg(user_id)::uuid, exam.id, sqlc.arg(duration_minutes)::integer,
    sqlc.arg(backward_navigation)::boolean, sqlc.arg(basic_calculator)::boolean,
    sqlc.arg(reference_sheet)::boolean
FROM exams AS exam
WHERE exam.id = sqlc.arg(exam_id)::uuid
    AND exam.publication_state = 'published'
    AND (exam.is_demo OR exam.owner_id = sqlc.arg(user_id)::uuid)
ON CONFLICT (user_id, exam_id) DO UPDATE SET
    duration_minutes = EXCLUDED.duration_minutes,
    backward_navigation = EXCLUDED.backward_navigation,
    basic_calculator = EXCLUDED.basic_calculator,
    reference_sheet = EXCLUDED.reference_sheet,
    updated_at = now()
RETURNING exam_id, duration_minutes, backward_navigation, basic_calculator, reference_sheet;

-- name: FinalizeExpiredDashboardAttempts :exec
WITH expired AS (
    UPDATE attempts
    SET status = 'submitted', submitted_at = deadline_at, submission_reason = 'timeout'
    WHERE attempts.user_id = sqlc.arg(user_id)::uuid AND status = 'in_progress' AND deadline_at <= now()
    RETURNING id, exam_id, current_question_id, current_question_entered_at, deadline_at
)
INSERT INTO attempt_answers (attempt_id, exam_id, question_id, time_spent_seconds)
SELECT id, exam_id, current_question_id,
    GREATEST(0, floor(extract(epoch FROM deadline_at - current_question_entered_at)))::integer
FROM expired
WHERE current_question_id IS NOT NULL
ON CONFLICT (attempt_id, question_id) DO UPDATE SET
    time_spent_seconds = attempt_answers.time_spent_seconds + EXCLUDED.time_spent_seconds;

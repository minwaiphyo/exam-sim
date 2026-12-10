-- +goose Up
DROP TABLE hidden_shared_exams;

UPDATE exams
SET title = '[Sample Paper] Introduction to Computer Science', updated_at = now()
WHERE id = '00000000-0000-4000-8000-000000000101' AND is_demo;

-- +goose Down
UPDATE exams
SET title = 'Introduction to Computer Science', updated_at = now()
WHERE id = '00000000-0000-4000-8000-000000000101' AND is_demo;

CREATE TABLE hidden_shared_exams (
    user_id uuid NOT NULL REFERENCES local_accounts(id) ON DELETE CASCADE,
    exam_id uuid NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, exam_id)
);

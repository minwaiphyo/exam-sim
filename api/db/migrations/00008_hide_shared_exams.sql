-- +goose Up
CREATE TABLE hidden_shared_exams (
    user_id uuid NOT NULL REFERENCES local_accounts(id) ON DELETE CASCADE,
    exam_id uuid NOT NULL REFERENCES exams(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, exam_id)
);

-- +goose Down
DROP TABLE hidden_shared_exams;

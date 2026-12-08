-- +goose Up
CREATE TABLE exams (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid REFERENCES local_accounts(id),
    title text NOT NULL CHECK (btrim(title) <> ''),
    course text,
    description text,
    is_demo boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT exams_owner_required CHECK (is_demo OR owner_id IS NOT NULL)
);

CREATE INDEX exams_owner_id_idx ON exams(owner_id);

CREATE TABLE questions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    exam_id uuid NOT NULL REFERENCES exams(id),
    position integer NOT NULL CHECK (position > 0),
    type text NOT NULL CHECK (type IN ('multiple_choice', 'short_answer')),
    prompt text NOT NULL CHECK (btrim(prompt) <> ''),
    marks numeric NOT NULL DEFAULT 1 CHECK (marks >= 0),
    content jsonb CHECK (jsonb_typeof(content) = 'object'),
    model_answer text,
    explanation text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT questions_exam_position_key UNIQUE (exam_id, position),
    CONSTRAINT questions_exam_id_key UNIQUE (exam_id, id)
);

CREATE TABLE question_choices (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    question_id uuid NOT NULL REFERENCES questions(id),
    position integer NOT NULL CHECK (position > 0),
    label text NOT NULL CHECK (btrim(label) <> ''),
    content text NOT NULL CHECK (btrim(content) <> ''),
    is_correct boolean,
    CONSTRAINT question_choices_position_key UNIQUE (question_id, position),
    CONSTRAINT question_choices_label_key UNIQUE (question_id, label)
);

CREATE TABLE exam_preferences (
    user_id uuid NOT NULL REFERENCES local_accounts(id),
    exam_id uuid NOT NULL REFERENCES exams(id),
    duration_minutes integer NOT NULL CHECK (duration_minutes > 0),
    backward_navigation boolean NOT NULL,
    basic_calculator boolean NOT NULL,
    reference_sheet boolean NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, exam_id)
);

CREATE INDEX exam_preferences_exam_id_idx ON exam_preferences(exam_id);

CREATE TABLE attempts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES local_accounts(id),
    exam_id uuid NOT NULL REFERENCES exams(id),
    current_question_id uuid,
    settings jsonb NOT NULL CHECK (jsonb_typeof(settings) = 'object'),
    status text NOT NULL DEFAULT 'in_progress',
    started_at timestamptz NOT NULL DEFAULT now(),
    deadline_at timestamptz NOT NULL,
    submitted_at timestamptz,
    submission_reason text,
    current_question_entered_at timestamptz,
    idempotency_key text CHECK (btrim(idempotency_key) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT attempts_exam_id_key UNIQUE (exam_id, id),
    CONSTRAINT attempts_start_request_key UNIQUE (user_id, exam_id, idempotency_key),
    CONSTRAINT attempts_current_question_fkey
        FOREIGN KEY (exam_id, current_question_id) REFERENCES questions(exam_id, id),
    CONSTRAINT attempts_current_question_time_check
        CHECK ((current_question_id IS NULL) = (current_question_entered_at IS NULL)),
    CONSTRAINT attempts_deadline_check CHECK (deadline_at > started_at),
    CONSTRAINT attempts_submission_check CHECK (
        (status = 'in_progress' AND submitted_at IS NULL AND submission_reason IS NULL)
        OR (
            status = 'submitted'
            AND submitted_at IS NOT NULL
            AND submitted_at BETWEEN started_at AND deadline_at
            AND submission_reason IS NOT NULL
            AND (
                submission_reason = 'manual'
                OR (submission_reason = 'timeout' AND submitted_at = deadline_at)
            )
        )
    )
);

CREATE UNIQUE INDEX attempts_one_active_per_user_exam
    ON attempts(user_id, exam_id) WHERE status = 'in_progress';
CREATE INDEX attempts_user_exam_history_idx ON attempts(user_id, exam_id, started_at DESC);

CREATE TABLE attempt_answers (
    attempt_id uuid NOT NULL,
    question_id uuid NOT NULL,
    exam_id uuid NOT NULL,
    response jsonb CHECK (jsonb_typeof(response) = 'string'),
    flagged boolean NOT NULL DEFAULT false,
    eliminated_choices jsonb NOT NULL DEFAULT '[]'::jsonb
        CHECK (jsonb_typeof(eliminated_choices) = 'array'),
    revision integer NOT NULL DEFAULT 0 CHECK (revision >= 0),
    time_spent_seconds integer NOT NULL DEFAULT 0 CHECK (time_spent_seconds >= 0),
    saved_at timestamptz,
    PRIMARY KEY (attempt_id, question_id),
    CONSTRAINT attempt_answers_attempt_fkey
        FOREIGN KEY (exam_id, attempt_id) REFERENCES attempts(exam_id, id),
    CONSTRAINT attempt_answers_question_fkey
        FOREIGN KEY (exam_id, question_id) REFERENCES questions(exam_id, id)
);

CREATE INDEX attempt_answers_question_idx ON attempt_answers(exam_id, question_id);

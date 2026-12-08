-- +goose Up
ALTER TABLE exams
    ADD COLUMN publication_state text NOT NULL DEFAULT 'draft',
    ADD COLUMN published_at timestamptz;

UPDATE exams
SET publication_state = 'published', published_at = created_at
WHERE EXISTS (SELECT 1 FROM questions WHERE questions.exam_id = exams.id)
   OR EXISTS (SELECT 1 FROM attempts WHERE attempts.exam_id = exams.id);

ALTER TABLE exams ADD CONSTRAINT exams_publication_state_check CHECK (
    (publication_state = 'draft' AND published_at IS NULL)
    OR (publication_state = 'published' AND published_at IS NOT NULL AND published_at >= created_at)
);

CREATE TABLE documents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid REFERENCES local_accounts(id),
    object_key text NOT NULL UNIQUE CHECK (btrim(object_key) <> ''),
    original_filename text NOT NULL CHECK (btrim(original_filename) <> ''),
    content_type text CHECK (content_type = 'application/pdf'),
    size_bytes bigint CHECK (size_bytes > 0),
    page_count integer CHECK (page_count > 0),
    upload_status text NOT NULL DEFAULT 'pending' CHECK (upload_status IN ('pending', 'ready', 'failed')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT documents_ready_metadata_check CHECK (
        upload_status <> 'ready' OR (content_type IS NOT NULL AND size_bytes IS NOT NULL)
    )
);

CREATE INDEX documents_owner_id_idx ON documents(owner_id);

CREATE TABLE exam_documents (
    exam_id uuid NOT NULL REFERENCES exams(id),
    role text NOT NULL CHECK (role IN ('question_paper', 'answer_key', 'reference_sheet')),
    document_id uuid NOT NULL REFERENCES documents(id),
    PRIMARY KEY (exam_id, role),
    CONSTRAINT exam_documents_source_key UNIQUE (exam_id, role, document_id)
);

CREATE INDEX exam_documents_document_id_idx ON exam_documents(document_id);

CREATE TABLE import_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    exam_id uuid NOT NULL REFERENCES exams(id),
    question_document_id uuid NOT NULL REFERENCES documents(id),
    answer_key_document_id uuid REFERENCES documents(id),
    run_number integer NOT NULL CHECK (run_number > 0),
    status text NOT NULL DEFAULT 'queued',
    pages_processed integer NOT NULL DEFAULT 0 CHECK (pages_processed >= 0),
    pages_total integer CHECK (pages_total >= 0 AND pages_processed <= pages_total),
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    error_code text CHECK (btrim(error_code) <> ''),
    error_message text CHECK (btrim(error_message) <> ''),
    retry_of_job_id uuid CHECK (retry_of_job_id <> id),
    claim_token uuid,
    lease_expires_at timestamptz,
    CONSTRAINT import_jobs_same_exam_key UNIQUE (exam_id, id),
    CONSTRAINT import_jobs_run_number_key UNIQUE (exam_id, run_number),
    CONSTRAINT import_jobs_retry_fkey
        FOREIGN KEY (exam_id, retry_of_job_id) REFERENCES import_jobs(exam_id, id),
    CONSTRAINT import_jobs_timestamps_check CHECK (
        (started_at IS NULL OR started_at >= created_at)
        AND (finished_at IS NULL OR finished_at >= COALESCE(started_at, created_at))
    ),
    CONSTRAINT import_jobs_claim_check CHECK (
        (claim_token IS NULL) = (lease_expires_at IS NULL)
        AND (claim_token IS NULL OR status = 'processing')
    ),
    CONSTRAINT import_jobs_lifecycle_check CHECK (
        (status = 'queued' AND started_at IS NULL AND finished_at IS NULL AND error_code IS NULL AND error_message IS NULL)
        OR (status = 'processing' AND started_at IS NOT NULL AND finished_at IS NULL AND error_code IS NULL AND error_message IS NULL)
        OR (status = 'succeeded' AND started_at IS NOT NULL AND finished_at IS NOT NULL AND error_code IS NULL AND error_message IS NULL)
        OR (status = 'failed' AND finished_at IS NOT NULL AND error_code IS NOT NULL AND error_message IS NOT NULL)
    )
);

CREATE UNIQUE INDEX import_jobs_one_active_per_exam
    ON import_jobs(exam_id) WHERE status IN ('queued', 'processing');
CREATE INDEX import_jobs_queued_idx ON import_jobs(created_at, id) WHERE status = 'queued';

CREATE TABLE question_sources (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    exam_id uuid NOT NULL,
    question_id uuid NOT NULL,
    document_role text NOT NULL CHECK (document_role IN ('question_paper', 'answer_key')),
    document_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('prompt', 'solution')),
    page_number integer NOT NULL CHECK (page_number > 0),
    bounding_box jsonb CHECK (jsonb_typeof(bounding_box) = 'object'),
    crop_object_key text CHECK (btrim(crop_object_key) <> ''),
    CONSTRAINT question_sources_question_fkey
        FOREIGN KEY (exam_id, question_id) REFERENCES questions(exam_id, id),
    CONSTRAINT question_sources_document_fkey
        FOREIGN KEY (exam_id, document_role, document_id) REFERENCES exam_documents(exam_id, role, document_id)
);

CREATE INDEX question_sources_question_idx ON question_sources(question_id);
CREATE INDEX question_sources_document_idx ON question_sources(exam_id, document_role, document_id);

-- +goose StatementBegin
CREATE FUNCTION check_exam_document_link() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    target_exam exams%ROWTYPE;
    target_document documents%ROWTYPE;
BEGIN
    IF TG_OP = 'DELETE' THEN
        SELECT * INTO target_exam FROM exams WHERE id = OLD.exam_id FOR UPDATE;
    ELSE
        IF TG_OP = 'UPDATE' AND NEW.exam_id <> OLD.exam_id THEN
            RAISE EXCEPTION 'An exam attachment cannot move to another exam'
                USING ERRCODE = '23514', CONSTRAINT = 'exam_documents_exam_immutable';
        END IF;
        SELECT * INTO target_exam FROM exams WHERE id = NEW.exam_id FOR UPDATE;
    END IF;

    -- Trusted demo assets can be backfilled once per role after publication.
    IF target_exam.publication_state = 'published' AND NOT (TG_OP = 'INSERT' AND target_exam.is_demo) THEN
        RAISE EXCEPTION 'Published exam attachments cannot change'
            USING ERRCODE = '23514', CONSTRAINT = 'exam_documents_published_locked';
    END IF;
    IF EXISTS (
        SELECT 1 FROM import_jobs WHERE exam_id = target_exam.id AND status IN ('queued', 'processing')
    ) THEN
        RAISE EXCEPTION 'Attachments cannot change while an import is active'
            USING ERRCODE = '23514', CONSTRAINT = 'exam_documents_active_import_locked';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;

    SELECT * INTO target_document FROM documents WHERE id = NEW.document_id FOR SHARE;
    IF target_exam.id IS NOT NULL AND target_document.id IS NOT NULL AND (
        (target_exam.is_demo AND target_document.owner_id IS NOT NULL)
        OR (NOT target_exam.is_demo AND target_document.owner_id IS DISTINCT FROM target_exam.owner_id)
    ) THEN
        RAISE EXCEPTION 'The document does not belong to this exam owner'
            USING ERRCODE = '23514', CONSTRAINT = 'exam_documents_owner_check';
    END IF;
    IF target_exam.publication_state = 'published' AND target_document.upload_status <> 'ready' THEN
        RAISE EXCEPTION 'Published exams can only link ready documents'
            USING ERRCODE = '23514', CONSTRAINT = 'exam_documents_ready_check';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER exam_documents_check_link
BEFORE INSERT OR UPDATE OR DELETE ON exam_documents
FOR EACH ROW EXECUTE FUNCTION check_exam_document_link();

-- +goose StatementBegin
CREATE FUNCTION check_document_identity() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'Document ownership, storage keys and verified file identity are immutable'
        USING ERRCODE = '23514', CONSTRAINT = 'documents_identity_immutable';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER documents_check_identity
BEFORE UPDATE OF owner_id, object_key, upload_status, content_type, size_bytes ON documents
FOR EACH ROW
WHEN (
    OLD.owner_id IS DISTINCT FROM NEW.owner_id OR OLD.object_key IS DISTINCT FROM NEW.object_key
    OR (OLD.upload_status = 'ready'
        AND ROW(OLD.upload_status, OLD.content_type, OLD.size_bytes)
            IS DISTINCT FROM ROW(NEW.upload_status, NEW.content_type, NEW.size_bytes))
)
EXECUTE FUNCTION check_document_identity();

-- +goose StatementBegin
CREATE FUNCTION check_import_job_inputs() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    target_exam_state text;
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF ROW(NEW.exam_id, NEW.run_number, NEW.question_document_id, NEW.answer_key_document_id, NEW.retry_of_job_id)
            IS DISTINCT FROM ROW(OLD.exam_id, OLD.run_number, OLD.question_document_id, OLD.answer_key_document_id, OLD.retry_of_job_id) THEN
            RAISE EXCEPTION 'Import job inputs are immutable'
                USING ERRCODE = '23514', CONSTRAINT = 'import_jobs_inputs_immutable';
        END IF;
        IF NEW.status <> OLD.status AND NOT (
            (OLD.status = 'queued' AND NEW.status IN ('processing', 'failed'))
            OR (OLD.status = 'processing' AND NEW.status IN ('succeeded', 'failed'))
        ) THEN
            RAISE EXCEPTION 'Invalid import job status transition'
                USING ERRCODE = '23514', CONSTRAINT = 'import_jobs_status_transition';
        END IF;
        RETURN NEW;
    END IF;

    IF NEW.status <> 'queued' THEN
        RAISE EXCEPTION 'An import job starts queued'
            USING ERRCODE = '23514', CONSTRAINT = 'import_jobs_starts_queued';
    END IF;
    SELECT publication_state INTO target_exam_state FROM exams WHERE id = NEW.exam_id FOR UPDATE;
    IF target_exam_state IS DISTINCT FROM 'draft' THEN
        RAISE EXCEPTION 'Imports require a draft exam'
            USING ERRCODE = '23514', CONSTRAINT = 'import_jobs_requires_draft';
    END IF;
    -- The exam row lock serializes claims for the next run number.
    SELECT COALESCE(max(run_number), 0) + 1 INTO NEW.run_number FROM import_jobs WHERE exam_id = NEW.exam_id;
    IF NOT EXISTS (
        SELECT 1 FROM exam_documents AS link JOIN documents AS document ON document.id = link.document_id
        WHERE link.exam_id = NEW.exam_id AND link.role = 'question_paper'
            AND link.document_id = NEW.question_document_id AND document.upload_status = 'ready'
    ) OR NEW.answer_key_document_id IS DISTINCT FROM (
        SELECT document_id FROM exam_documents WHERE exam_id = NEW.exam_id AND role = 'answer_key'
    ) OR (NEW.answer_key_document_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM exam_documents AS link JOIN documents AS document ON document.id = link.document_id
        WHERE link.exam_id = NEW.exam_id AND link.role = 'answer_key'
            AND link.document_id = NEW.answer_key_document_id AND document.upload_status = 'ready'
    )) THEN
        RAISE EXCEPTION 'Import inputs must be ready documents linked to the draft'
            USING ERRCODE = '23514', CONSTRAINT = 'import_jobs_ready_inputs';
    END IF;
    IF NEW.retry_of_job_id IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM import_jobs AS previous
        WHERE previous.id = NEW.retry_of_job_id AND previous.exam_id = NEW.exam_id AND previous.status = 'failed'
            AND previous.question_document_id = NEW.question_document_id
            AND previous.answer_key_document_id IS NOT DISTINCT FROM NEW.answer_key_document_id
    ) THEN
        RAISE EXCEPTION 'A retry must use the inputs of a failed run on the same exam'
            USING ERRCODE = '23514', CONSTRAINT = 'import_jobs_retry_inputs_check';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER import_jobs_check_inputs
BEFORE INSERT OR UPDATE ON import_jobs
FOR EACH ROW EXECUTE FUNCTION check_import_job_inputs();

-- +goose StatementBegin
CREATE FUNCTION check_exam_publication() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.publication_state = 'published'
        AND ROW(NEW.publication_state, NEW.published_at) IS DISTINCT FROM ROW(OLD.publication_state, OLD.published_at) THEN
        RAISE EXCEPTION 'A published exam keeps its publication state and time'
            USING ERRCODE = '23514', CONSTRAINT = 'exams_publication_immutable';
    END IF;
    IF ROW(NEW.owner_id, NEW.is_demo) IS DISTINCT FROM ROW(OLD.owner_id, OLD.is_demo)
        AND (EXISTS (SELECT 1 FROM exam_documents WHERE exam_id = OLD.id)
            OR EXISTS (SELECT 1 FROM import_jobs WHERE exam_id = OLD.id)) THEN
        RAISE EXCEPTION 'An exam with documents or import history cannot change its ownership'
            USING ERRCODE = '23514', CONSTRAINT = 'exams_document_owner_immutable';
    END IF;
    IF OLD.publication_state = 'draft' AND NEW.publication_state = 'published' AND (
        NOT EXISTS (SELECT 1 FROM questions WHERE exam_id = OLD.id)
        OR EXISTS (
            SELECT 1 FROM exam_documents AS link JOIN documents AS document ON document.id = link.document_id
            WHERE link.exam_id = OLD.id AND document.upload_status <> 'ready'
        )
        OR EXISTS (
            SELECT 1 FROM (
                SELECT status, question_document_id, answer_key_document_id
                FROM import_jobs WHERE exam_id = OLD.id
                ORDER BY run_number DESC LIMIT 1
            ) AS latest
            WHERE latest.status <> 'succeeded'
                OR latest.question_document_id IS DISTINCT FROM (
                    SELECT document_id FROM exam_documents WHERE exam_id = OLD.id AND role = 'question_paper'
                )
                OR latest.answer_key_document_id IS DISTINCT FROM (
                    SELECT document_id FROM exam_documents WHERE exam_id = OLD.id AND role = 'answer_key'
                )
        )
    ) THEN
        RAISE EXCEPTION 'Publication requires questions and completed processing'
            USING ERRCODE = '23514', CONSTRAINT = 'exams_publication_requires_ready_draft';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER exams_check_publication
BEFORE UPDATE OF publication_state, published_at, owner_id, is_demo ON exams
FOR EACH ROW EXECUTE FUNCTION check_exam_publication();

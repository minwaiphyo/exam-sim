-- +goose Up
ALTER TABLE import_jobs
    ADD COLUMN extraction_version text,
    ADD COLUMN extraction_config jsonb CHECK (jsonb_typeof(extraction_config) = 'object');

CREATE TABLE import_review_issues (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    job_id uuid NOT NULL REFERENCES import_jobs(id) ON DELETE CASCADE,
    page_number integer NOT NULL CHECK (page_number > 0),
    severity text NOT NULL CHECK (severity IN ('info','warning','critical')),
    reason text NOT NULL CHECK (btrim(reason) <> ''),
    evidence jsonb CHECK (jsonb_typeof(evidence) = 'object'),
    resolved_at timestamptz
);

CREATE INDEX import_review_job_idx ON import_review_issues(job_id);

-- +goose StatementBegin
CREATE FUNCTION check_import_review_completion() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.publication_state = 'draft' AND NEW.publication_state = 'published'
       AND EXISTS (
           SELECT 1
           FROM import_review_issues
           WHERE job_id = (
               SELECT id FROM import_jobs WHERE exam_id = NEW.id ORDER BY run_number DESC LIMIT 1
           )
           AND severity = 'critical' AND resolved_at IS NULL
       ) THEN
        RAISE EXCEPTION 'A source region still needs review'
            USING ERRCODE = '23514', CONSTRAINT = 'exams_import_regions_resolved';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER exams_check_import_review
BEFORE UPDATE OF publication_state ON exams
FOR EACH ROW EXECUTE FUNCTION check_import_review_completion();

-- +goose Down
DROP TRIGGER exams_check_import_review ON exams;
DROP FUNCTION check_import_review_completion();
DROP TABLE import_review_issues;
ALTER TABLE import_jobs DROP COLUMN extraction_config, DROP COLUMN extraction_version;

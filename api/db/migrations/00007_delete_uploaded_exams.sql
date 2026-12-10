-- +goose Up
ALTER TABLE exam_documents
    DROP CONSTRAINT exam_documents_exam_id_fkey,
    ADD CONSTRAINT exam_documents_exam_id_fkey
        FOREIGN KEY (exam_id) REFERENCES exams(id) ON DELETE CASCADE;

CREATE TABLE pending_pdf_deletions (
    object_key text PRIMARY KEY CHECK (btrim(object_key) <> '')
);

-- +goose Down
DROP TABLE pending_pdf_deletions;

ALTER TABLE exam_documents
    DROP CONSTRAINT exam_documents_exam_id_fkey,
    ADD CONSTRAINT exam_documents_exam_id_fkey
        FOREIGN KEY (exam_id) REFERENCES exams(id);

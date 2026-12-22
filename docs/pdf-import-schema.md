# PDF import schema

Migration `00006_pdf_import_schema.sql` adds the storage and conversion model for uploaded papers. It preserves existing exams and attempts. Drafts and published exams have separate lifecycle rules.

| Structure | What it stores and enforces |
| --- | --- |
| `exams.publication_state`, `exams.published_at` | Existing exams with questions or attempts are backfilled as published. New exams start as drafts. Publishing requires questions, ready attachments, and a successful latest run with the current inputs if the draft has import history. |
| `documents` | One PDF and its private object key, owner, original filename, verified MIME type and byte size, optional page count, upload state, and timestamps. Ownership and object keys are fixed. Confirmed files retain their verified identity. |
| `exam_documents` | One document per role per exam. A combined question-and-answer PDF may occupy both roles. Private links require the same owner, while demo links use ownerless assets. Active imports and publication protect attachment links. Trusted demo PDFs can be attached once per role after publication. |
| `import_jobs` | One run with exact question and answer input IDs, progress, lifecycle timestamps, failure details, optional worker claim, and an optional retry link. One queued or processing run is allowed per exam. A per-exam run number orders retries even when timestamps are equal. |
| `question_sources` | A prompt or solution source page, with optional location and crop key. Composite foreign keys pin the source to a specific attachment on the same exam as the question. |

A failed import keeps its document rows and job history. Retrying creates a new job for the same inputs. Replacing PDFs is a new import. Remove old draft source references before replacing an attachment they reference, then regenerate them from the new inputs.

## Import implementation

- The upload and preview endpoints store document metadata in PostgreSQL and preserve the original PDF in the private Docker `pdf_data` volume.
- The Go worker claims jobs, updates progress, and writes extracted questions, choices, and source pages before marking conversion complete.
- The dashboard displays real conversion states and lets students correct a draft before publishing.

## Local conversion

Rebuild the API image once with `docker compose up -d --build api` to install Poppler and Tesseract. Each PDF can be up to 20 MB and 80 pages. The hybrid importer uses Poppler for embedded text and runs Tesseract on suspicious or image-only pages. It extracts numbered questions and lettered choices, and keeps ruled tables as source images. Numbered answer keys and simple choice grids can supply answers. Unresolved regions, including image-only pages, require review before publication.

With `EXAMSIM_LLM_API_KEY` set, a language model works out the question structure after extraction, pointing at the extracted lines and pictures rather than retyping them. It handles figures and picture options, shared scenarios, worked solutions, garbled equation fonts and multiple-select questions. See [How PDF import works](llm-import-pipeline.md).

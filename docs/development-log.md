# Development log

Add an entry when a branch is ready for review. Record the contributor, the branch or PR, what changed, and what a teammate should verify.

## AI structure pass for PDF import

`feat/llm-structure-import`

- After the hybrid extractor, page images and numbered text lines go to a language model in batches of six pages. The model points at line and region IDs; it never retypes text. Code checks every answer, retries with the problems listed, and moves a batch that fails twice to a stronger model.
- Added general figure detection for drawings, diagrams, graphs and pictures. Equations whose layout the text lost are shown as crops of the original lines.
- Correct options are taken from tick marks, inline answers in solution papers are blanked and stored as model answers, and explanations and marks are saved. Figures from worked solutions are kept away from other questions.
- Pictures are shown at their printed size next to the text, crops avoid neighbouring text, sub- and superscripts are formatted, and wrapped lines are joined into paragraphs.
- Pictures embedded in the PDF are found at their exact position. Options can be pictures or contain one, and text and pictures keep their printed order.
- Papers whose equation fonts garble the text layer (such as Word's Cambria Math) show their maths as printed. A worked solution now ends at the next line the model placed in a question, so lettered numbering such as "5A." works.
- Students can answer multiple-select questions with tick boxes; such questions score only when exactly the right options are picked. Reviewers can switch the mode per question.
- The structure package is split into one file per job (see the code map in the guide).
- Teammates should verify: upload a paper with `EXAMSIM_LLM_API_KEY` set, open **Review conversion**, check figures, picture options, multiple-select questions and flagged pages, and compare against `api/cmd/llmimport` on a paper from their faculty. See [How PDF import works](llm-import-pipeline.md).

## Hybrid PDF import experiment

- Replaced the original question-paper converter with a Poppler and Tesseract importer with source geometry, spelling reconciliation and ruled-table crops.
- Added source-region review, an explicit publication block while critical regions remain open, and cancellation with retry.
- Added a reproducible [PDF extraction benchmark](ocr-benchmark.md) and importer tests. Private source PDFs and transcripts stay in ignored local storage.

## PDF upload and OCR

Min Wai Phyo · `feat/pdf-import-ocr`

- Added private upload storage and a queued worker using Poppler and Tesseract.
- Connected import status, retry, preview, draft review, and publication to the dashboard.

## Dashboard and exam API

Min Wai Phyo · `feat/exam-api`

- Added authenticated dashboard, preferences, and attempt endpoints.
- Connected the React dashboard and player to PostgreSQL-backed exams, autosave, timed submission, review, and history.

## Database schema

Min Wai Phyo · `feat/database-schema`

- Migrated local auth relationships to account UUIDs and preserved existing sessions.
- Added exam, attempt, PDF, and import constraints with a repeatable CS101 seed.

## Backend database tooling

| Field | Details |
| --- | --- |
| Contributor | Min Wai Phyo |
| Branch | `feat/backend-database-tooling` |
| Status | Local review |

- Added versioned Goose migrations for local accounts and sessions, including an upgrade path for the previous database layout.
- Added sqlc with pgx/v5 and moved all account and session queries into `api/db/queries/`. Go calls the generated methods and manages the login transaction.
- Updated local Compose to apply migrations and regenerate query code before starting the API. Pinned the sqlc version for Compose and CI in one file.
- Added `sqlc diff` to PR checks. The PostgreSQL tests use the same migrations as local development.

**For review**, start the API against an existing local volume and sign in with an existing account. Run the database and code generation checks in the [developer setup guide](developer-setup.md#go-and-postgresql-checks).

## Earlier foundations

| Contributor | PR | Change |
| --- | --- | --- |
| Min Wai Phyo | [#5](https://github.com/minwaiphyo/exam-sim/pull/5) | Persisted local accounts in PostgreSQL. |
| KaungKhantMinn | [#6](https://github.com/minwaiphyo/exam-sim/pull/6) | Built the paper dashboard and browser-backed mock assessment. |
| KaungKhantMinn | [#8](https://github.com/minwaiphyo/exam-sim/pull/8) | Added persistent cookie sessions, protected screens, and the developer setup guide. |

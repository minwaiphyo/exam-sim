# Phase 1 database schema

The Goose migrations create the core exam tables and seed the existing CS101 practice paper. This phase implements persistence and database constraints. The frontend still uses prototype data.

| Table | Relationships and rules |
| --- | --- |
| `local_accounts`, `local_sessions` | Accounts use a generated UUID as their primary key. Email stays unique for login. The migration links existing sessions to the new IDs and keeps their token hashes and expiry times. |
| `exams` | Private papers require an account owner. The CS101 demo has no owner. Create a new exam when revising published content so prior attempts retain their original questions. |
| `questions`, `question_choices` | Questions are ordered within an exam. Choices are ordered and uniquely labelled within a question. Answer keys and model answers are optional. |
| `exam_preferences` | One set of preferences per account and exam. Later changes apply to future attempts. |
| `attempts` | Stores the settings snapshot, fixed deadline, current question, and submission state. A partial unique index allows one active attempt per account and exam. Supplied start keys are unique across that account and exam's attempt history. |
| `attempt_answers` | Stores one response per attempt and question. It also carries `exam_id` so composite foreign keys can prove that the attempt and question belong to the same exam. A response is a JSON string or SQL NULL for an unanswered question. |

The seed reserves a fixed exam UUID and inserts the ten questions and 24 choices only on the first insert. The prototype has no per-question weights, so the seed uses the schema default of one mark per question. Short-answer model responses are retained for review.

The API phase must enforce ownership, published content immutability, choice membership, navigation, atomic revision checks, and deadline-based finalization. The schema can constrain stored state, such as a submitted attempt having a valid reason and time. Request-level rules run in Go transactions.

To apply and verify the schema while keeping your local volume, follow the [developer setup guide](developer-setup.md#go-and-postgresql-checks). The PostgreSQL tests cover legacy session preservation, the repeatable seed, and the attempt and answer constraints.

For document storage, conversion jobs and draft publication, see the [PDF import schema](pdf-import-schema.md).

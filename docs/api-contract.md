# Dashboard API contract

The dashboard uses three JSON endpoints. Each request uses the existing ExamSim session cookie. Private exams are visible only to their owner. All responses apply to the signed-in account.

## List exams

`GET /api/exams` returns `200` with an `exams` array. The array contains accessible published demo and private exams. Drafts appear through the import and review endpoints. Each item contains:

| Field | Shape |
| --- | --- |
| `id`, `title` | Strings. `id` is a UUID. |
| `course` | String or null |
| `isDemo` | Boolean |
| `questionCount` | Number of questions in the exam |
| `durationMinutes` | Saved preference for the next attempt, or 60 |
| `activeAttempt` | Attempt summary with an additional `settings` object, or null |
| `latestAttempt` | Most recent attempt summary, or null |

An attempt summary contains `id`, `status` (`in_progress` or `submitted`), `startedAt`, `deadlineAt`, and `submittedAt`. Timestamps are RFC 3339 strings and `submittedAt` is null until submission. Before returning the list, the API finalizes expired attempts for this account. A timeout uses the original deadline as the submission time.

## Get exam details

`GET /api/exams/{id}` returns `200` with the fields below. Convert a missing course or description to the dashboard's empty state.

```json
{
  "id": "00000000-0000-4000-8000-000000000101",
  "title": "[Sample Paper] Introduction to Computer Science",
  "course": "CS101",
  "description": "CS101 · Practice assessment",
  "isDemo": true,
  "questionCount": 10,
  "questionTypes": ["multiple_choice", "short_answer"],
  "availableTools": { "basicCalculator": true, "referenceSheet": true },
  "settings": {
    "durationMinutes": 60,
    "backwardNavigation": true,
    "basicCalculator": true,
    "referenceSheet": true
  },
  "sourcePdf": { "url": "/mock/cs101-practice-paper.pdf", "filename": "CS101_Practice_Assessment.pdf" },
  "referenceSheetUrl": "/mock/cs101-reference.pdf"
}
```

`sourcePdf` and `referenceSheetUrl` are nullable. CS101 uses static assets. Uploaded documents use authenticated `/api/documents/{id}` URLs. Use `availableTools` to enable controls and `settings` to populate them. Defaults are 60 minutes, backward navigation, and a calculator. The reference-sheet preference defaults to enabled when a sheet is available.

## Save exam settings

`PUT /api/me/exams/{id}/settings` accepts all four fields shown in the `settings` object. Duration must be an integer from 1 to 1440 minutes. The reference sheet can be enabled for a paper with an available sheet. The API returns `200` with `examId` and the four saved fields at the top level. A saved preference applies to future attempts. An active attempt keeps its original settings and deadline.

## Errors

Errors have an `error` object with a `code` and `message`. For example:

```json
{ "error": { "code": "exam_not_found", "message": "Exam not found." } }
```

| Status | Codes |
| --- | --- |
| `400` | `invalid_exam_id`, `invalid_settings`, `reference_sheet_unavailable` |
| `401` | `unauthorized` |
| `404` | `exam_not_found` for an unknown or inaccessible exam |
| `500` | `exams_unavailable`, `settings_unavailable` |
| `503` | `session_unavailable` |

## Exam attempts

| Endpoint | Behavior |
| --- | --- |
| `POST /api/exams/{id}/attempts` | Starts an attempt with saved settings, or resumes the active one. Use an `Idempotency-Key` header to repeat a start request safely. |
| `GET /api/exams/{id}/attempts` | Lists the signed-in student's attempt history. |
| `GET /api/attempts/{id}` | Returns the attempt, server clock, current question, settings, and saved answers. |
| `PUT /api/attempts/{id}/answers/{questionId}` | Accepts `{ expectedRevision, response: { value, flagged, eliminated } }`. An unsaved question has revision 0. For a multiple-choice question, `value` is the chosen option id; for a multiple-select question (`selection: "multiple"`), it is the chosen option ids in option order, joined by commas. Every id must belong to the question, appear once and not be eliminated. |
| `POST /api/attempts/{id}/navigation` | Accepts `{ targetQuestionId }` and returns the updated attempt. |
| `POST /api/attempts/{id}/submit` | Finalizes the attempt and returns the review state. |
| `GET /api/attempts/{id}/review` | Returns submitted answers and available solutions. |

Solutions are included after submission. The server enforces deadlines, account ownership, and forward-only navigation. A stale answer revision returns `409`.

## PDF imports

| Endpoint | Behavior |
| --- | --- |
| `POST /api/imports` | Accepts multipart fields `question_paper`, and optionally `answer_key` and `reference_sheet`. Returns the queued draft. |
| `GET /api/imports` | Lists drafts and their current conversion status and progress. |
| `GET /api/imports/{id}` | Returns draft questions, source page numbers, ordered text or crop blocks when available, `selection: "multiple"` for multiple-select questions, and crop blocks for options printed as pictures. |
| `PUT /api/imports/{id}/draft` | Saves edits to prompts, model answers, existing options and the selection mode. More than one correct option requires `selection: "multiple"`; otherwise it returns `400`. |
| `GET /api/imports/{id}/issues` | Lists page-level review issues, evidence, and resolution state. |
| `POST /api/imports/{id}/issues/{issueId}/resolve` | Saves a verified prompt and choices, optionally editing the selected draft question on the same page. Send `regionComplete: true` after verifying the full region. |
| `GET /api/imports/{id}/crops/{sourceId}` | Renders a source crop for the draft owner. |
| `GET /api/attempts/{id}/crops/{sourceId}` | Renders a crop from an authorized attempt subject to its navigation settings. |
| `POST /api/imports/{id}/cancel` | Cancels a queued or processing conversion and leaves the draft available to retry. |
| `POST /api/imports/{id}/retry` | Queues a new conversion run after a failed run. |
| `POST /api/imports/{id}/publish` | Makes a successfully converted draft playable by its owner. Unresolved critical issues return `409`. |
| `GET /api/documents/{id}` | Streams an authorized PDF preview. |
| `DELETE /api/exams/{id}` | Deletes a private paper owned by the signed-in account. Returns `204` on success. |

Deletion removes the exam, saved attempts and answers, metadata for unshared PDFs, and conversion history in one transaction. The worker removes the unshared PDF files from private storage and retries failed cleanup. The built-in CS101 sample remains available to every account. Requests to delete a sample or another account's paper return `404`.

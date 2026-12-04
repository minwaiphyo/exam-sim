# ExamSim

ExamSim is a web app for practising university exam papers under configurable exam conditions. The frontend includes an interactive Examplify-style practice assessment using synthetic data. The Go backend exposes a health endpoint and optional PostgreSQL-backed local sign-up and login endpoints.

## Run locally

You need Node.js 24 with npm and either Docker Compose or Go 1.26 or newer. Both services are reachable only from your machine.

To run the optional local-auth backend, first create a gitignored `.env` in the repository root and set `POSTGRES_PASSWORD` to a local development password. With Docker running, start the API and PostgreSQL from the repository root. The database is exposed at `127.0.0.1:5433` for local database clients; the API uses the Compose service connection.

```powershell
docker compose up api
```

For a native Go setup, run `go run .` from `api/`. If you keep a portable Windows Go toolchain in `.local/go`, use `..\.local\go\bin\go.exe run .` from `api/`.

Start the web app in a second terminal from the repository root.

```powershell
cd web
npm.cmd ci
npm.cmd run dev
```

Open the [paper dashboard](http://127.0.0.1:5173). Select the ready CS101 sample and choose **Start assessment**, or open the [exam screen directly](http://127.0.0.1:5173/exam). Both practice screens work without the Go service. The existing [sign-in and sign-up screen](http://127.0.0.1:5173/auth) is accessible from the account link in the dashboard header and uses the optional Go local-auth endpoints. The API health check remains available at [the health endpoint](http://127.0.0.1:8080/api/health). On macOS or Linux, use `npm` in place of `npm.cmd`.

## Frontend paper dashboard

The homepage adapts Examplify’s left-hand exam list to your own uploaded papers. Papers are grouped into Ready to practise, Converting, Needs review, and Conversion failed. Selecting a paper shows its exam settings, source document, and available action. Search and status filters operate on the library.

**Upload paper** accepts a PDF up to 20 MB, checks its file signature, and saves the original file in IndexedDB in this browser. Conversion progress is a twelve-second simulation that resumes from its saved start time after reload. Uploaded files stop at Needs review: the interface does not invent questions or allow an uploaded PDF to start the unrelated sample assessment. The source PDF opens in the read-only viewer. Retry restarts the simulated conversion for a failed paper. Real extraction, OCR, and the editable question-review workflow remain backend integration work.

The ready CS101 sample includes an actual synthetic three-page question PDF. Its duration and permitted tools can be configured before starting. An existing sample attempt can be resumed or reviewed without resetting its responses or deadline. After completion, **Try again** on the dashboard starts a fresh timed attempt after confirmation; this replaces the previous attempt and its responses. Returning to the dashboard does not pause its timer; the mock continues synchronizing pending responses while that dashboard is open.

Dashboard source lives in `web/src/pages/DashboardPage.tsx`, `web/src/dashboard.css`, and `web/src/library/`. The library adapter is separate from the screen so it can later be replaced with the Go upload/import-job APIs. Its layout reference is ExamSoft’s [download and remove exams guide](https://support.examsoft.com/hc/en-us/articles/11146072153357-Examplify-Download-or-Remove-Exams), whose desktop screenshot is labeled version 3.5.0. The adaptation replaces institution downloads and passwords with personal PDF uploads and conversion states.

## Frontend mock assessment

The assessment screen follows the [Examplify preset](docs/exam-presets/examplify.md): a desktop exam shell with a question rail, multiple-choice and short typed answers, a fixed-deadline timer, Previous/Next controls, and a collapsible Tool Kit. It includes a basic calculator and one optional read-only PDF reference sheet. Exam Controls lets you submit or start a new demo attempt with different duration, navigation, and tool settings. Starting a new attempt replaces the previous demo responses in this browser.

Responses and the deadline survive reloads using browser local storage. Pending responses are stored separately from simulated committed responses. Disconnecting keeps pending edits on the device; reconnecting before expiry syncs them to the demo. Expiry uses only responses already synced. Forward-only attempts require a connection and completed saves before advancing. After submission, the screen provides read-only responses, demo solutions, a multiple-choice score, and approximate time per question. Short answers are not automatically graded.

This is a frontend prototype, not a connected exam service. Both device saves and simulated committed responses live in the same browser. Deadline and navigation enforcement are illustrative until the Go API implements the server-owned rules in the system design. The practice screens do not use the local-auth account database. PDF conversion, exam/attempt PostgreSQL persistence, Cognito, and cloud services are not connected. The separate `/auth` route preserves the existing local sign-up/login form; it does not establish an authenticated practice session. Reload recovery assumes the application itself can be loaded; offline application delivery is not implemented.

Frontend entry points:

- `web/src/pages/ExamSessionPage.tsx`: the assessment screen and dialogs.
- `web/src/components/`: question controls, Tool Kit, calculator, icons, and modal.
- `web/src/exam/fixtures.ts`: synthetic questions and review material.
- `web/src/exam/mockApi.ts`: device persistence and simulated attempt operations.
- `web/src/exam/useExamSession.ts`: session state and synchronization.
- `web/src/exam/types.ts`: shared frontend types and the mock adapter interface. Real API integration will require asynchronous loading and server-time reconciliation here and in the session hook.

Visual reference: the desktop images in ExamSoft’s [exam-taking guide](https://support.examsoft.com/hc/en-us/articles/11167472754445-Examplify-Exam-Taking-Features-and-Options-Windows-Mac-iPad) and [calculator guide](https://support.examsoft.com/hc/en-us/articles/11167186200205-Examplify-Use-the-Basic-Calculator-During-an-Assessment), including the 1440 × 899 calculator reference labeled `1M.8.0`. The prototype reproduces the supported layout and basic tools; it is not verified against a current installed Examplify version. ExamSim branding and save-status messaging identify the practice environment.

## Verify

- From `api/`, run `go test ./...`.
- From `web/`, run `npm.cmd run build` to type-check and build the frontend.
- From `web/`, run `npx playwright install chromium` once, then `npm.cmd run test:e2e` for the browser acceptance checks. The test runner starts Vite when needed.

## Project documentation

- [Project description](docs/project-description.md)
- [System design](docs/system-design.md)
- [Release plan](docs/release-plan.md)

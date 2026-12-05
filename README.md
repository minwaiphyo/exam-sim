# ExamSim

ExamSim helps students practise university exam papers under configurable exam conditions, with an Examplify-style exam interface and ExamSim branding.

The current build includes a paper dashboard, a timed practice assessment, and PostgreSQL-backed local account and session authentication. Students can configure the sample assessment, answer multiple-choice and short-answer questions, resume an attempt, and review or retry it.

Automatic PDF-to-exam conversion and backend exam persistence are planned. Uploaded PDFs and practice responses currently stay in browser storage, separated by account. See the [frontend prototype notes](docs/frontend-prototype.md) for the current implementation boundaries.

## Getting started

Follow the [developer setup guide](docs/developer-setup.md) for installation, environment configuration, starting the application, pgAdmin, tests, and troubleshooting.

## Technology

| Part | Technology |
| --- | --- |
| Frontend | React, TypeScript, Vite |
| Backend | Go HTTP API |
| Local database | PostgreSQL |
| Development services | Docker Compose |

## Documentation

- [Developer setup](docs/developer-setup.md)
- [Local authentication](docs/authentication.md)
- [Frontend prototype](docs/frontend-prototype.md)
- [Project description](docs/project-description.md)
- [System design](docs/system-design.md)
- [Release plan](docs/release-plan.md)
- [Exam presets](docs/exam-presets/README.md)

# ExamSim

ExamSim helps students practise university exam papers under configurable exam conditions, with an Examplify-style exam interface and ExamSim branding.

The current build includes a paper dashboard, a timed practice assessment, and PostgreSQL-backed local account and session authentication. Students can configure the sample assessment, answer multiple-choice and short-answer questions, resume an attempt, and review or retry it.

Uploaded PDFs are converted into editable exam drafts on the server: Poppler and Tesseract read the text, and with a model key configured a language model works out the question structure. See [How PDF import works](docs/llm-import-pipeline.md). Drafts, attempts and responses are stored in PostgreSQL.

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
- [Development log](docs/development-log.md)
- [Project description](docs/project-description.md)
- [System design](docs/system-design.md)
- [Release plan](docs/release-plan.md)
- [Exam presets](docs/exam-presets/README.md)

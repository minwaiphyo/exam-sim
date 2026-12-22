# ExamSim System Design

Open the [editable draw.io blueprint](system-architecture.drawio) in draw.io. It has five tabs covering the system overview, PDF import and timed exams, identity and email, course-grounded AI review, and delivery and operations. The diagram distinguishes implemented work, changes under review, planned features, and open decisions.

## Main Flows

- **Exam simulation (v0.1).** React and TypeScript provide the paper library, conversion review, timed player, and results. Exam-specific layouts share a Go-controlled exam engine. The first preset supports multiple-choice and short answers, configurable duration and navigation, an optional basic calculator, and one read-only PDF reference sheet. The server enforces the deadline and navigation. The browser buffers unsynced responses and retries before expiry. At expiry the attempt uses the last server-confirmed answers. Results show saved answers, available solutions, per-question time, and a score when the key supports it.
- **PDF import (v0.1).** The Go API stores private source files and records ownership and file references in PostgreSQL. A Go worker claims import jobs, reports progress, and saves the draft and review issues together. [Hybrid OCR (PR #18)](https://github.com/minwaiphyo/exam-sim/pull/18) uses Poppler for embedded text and positions and targeted Tesseract for suspicious or scanned pages. Reviewers can edit questions, add missing questions, and resolve blocking regions before publishing. Ruled tables can be retained as source crops. With a model key configured, an AI structure pass (`feat/llm-structure-import`) works out questions, options, shared exhibits, figures and correct answers by pointing at the extracted lines and pictures; code checks every answer, retries or escalates a failed batch, and falls back to the rule-based parser. It supports diagrams and pasted formulas as crops, picture options and multiple-select questions. See [How PDF import works](llm-import-pipeline.md).
- **Identity and email.** The Go API owns password sign-in, email verification, cookie sessions, password recovery, and resource ownership checks. Mailpit captures local mail. Resend is the planned production SMTP provider. [Auth rate limiting (PR #17)](https://github.com/minwaiphyo/exam-sim/pull/17) adds PostgreSQL-backed account and IP counters. Google OAuth is a later sign-in option, with account linking to be defined.
- **Course-grounded review (v0.2).** Students upload lecture notes and link selected files to an exam. A proposed Python indexing worker extracts passages and page references, generates embeddings, and writes them to pgvector in the same PostgreSQL database. After submission, the Go API checks ownership and usage, retrieves from linked materials only, and generates a cited explanation or short follow-up. Titan Text Embeddings V2 and Nova 2 Lite through Amazon Bedrock are the benchmark baselines. The API validates citation references and indicates when the notes provide insufficient evidence. Retrieval and generation stay outside the timed exam.
- **AI usage and later work.** Check request limits and application-wide budgets before model calls. Cap input, output, and retries, and measure token usage, latency, and citation support. The planned free allowance is about three prompts per account, followed by a paywall. The payment provider and pricing are open. Agentic recommendations based on weak topics and attempt history and additional exam presets are later candidates.
- **Delivery.** The single repository uses GitHub Actions for Go and web checks, generated SQL validation, and vulnerability and secret scanning. Docker Compose supports local development. The production plan includes HTTPS, Docker images tagged to commits, managed PostgreSQL backups, private object storage, secrets, logs and alerts, a manual initial deployment, smoke tests, and rollback. The earlier AWS design is a candidate using Singapore EC2, ECR, RDS, S3, and CloudWatch. Managed alternatives such as Railway remain open pending costs and operational fit.

## Draw.io setup

The file is editable in draw.io. The optional MCP tool server can be registered in your local Codex CLI.

```powershell
codex mcp add drawio -- npx -y @drawio/mcp
```

[Project description](project-description.md) · [Release plan](release-plan.md) · [Exam presets](exam-presets/README.md)

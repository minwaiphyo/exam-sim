# ExamSim System Design

## Current implementation

Open [the editable draw.io diagram](system-architecture.drawio) from your device in draw.io. The two tabs show the local runtime and PDF import flow. Hybrid OCR is shown from [PR #18](https://github.com/minwaiphyo/exam-sim/pull/18), and [PR #17](https://github.com/minwaiphyo/exam-sim/pull/17) is marked as pending.

To register the optional draw.io MCP tool server in your local Codex CLI, run:

```powershell
codex mcp add drawio -- npx -y @drawio/mcp
```

## Proposed architecture


This diagram shows the proposed application architecture. Solid arrows show the flows for exam simulation (`v0.1.0`). Dashed arrows show the additions for course-grounded review (`v0.2.0`).

```mermaid
flowchart TB
    subgraph frontend[Frontend]
        web[React browser app]
    end

    subgraph backend[Backend and workers]
        api[Go API]
        jobs["Amazon SQS<br/>Background job queue"]
        worker["Python background worker<br/>pdfplumber and Tesseract"]
    end

    subgraph data[Data and storage]
        db[("Amazon RDS for PostgreSQL<br/>pgvector extension in v0.2.0")]
        files[("Private object storage<br/>Amazon S3")]
    end

    auth[Amazon Cognito]
    bedrock["Amazon Bedrock v0.2.0<br/>Titan Text Embeddings V2 and Nova 2 Lite"]

    web -->|Sign up and sign in| auth
    web -->|Upload, edit, attempt and review| api
    api -->|Read and save exams and attempts| db
    api -->|Store uploaded documents| files
    api -->|Queue a paper import| jobs
    jobs -->|Run the import| worker
    worker -->|Read PDFs and save page crops| files
    worker -->|Save the editable draft| db

    api -.->|Queue lecture note indexing| jobs
    jobs -.->|Run note indexing| worker
    worker -.->|Read uploaded notes| files
    worker -.->|Embed note passages| bedrock
    worker -.->|Store passages, embeddings and page references| db
    api -.->|Retrieve from authorized linked notes| db
    api -.->|Embed the question and generate an explanation| bedrock
```

## Main Flows

- **Exam sessions.** The Go API enforces deadlines and navigation rules. Each attempt uses a fixed version of the exam. The API confirms saves after PostgreSQL commits them. During a connection loss, the browser stores unsynced answers on the device and retries before the server deadline. At expiry, the attempt uses the last answers committed on the server. Timed attempts run independently of PDF import and AI review.
- **PDF import.** A background worker reads the original PDF, extracts questions, preserves useful page crops, and saves an editable draft. PostgreSQL holds exam records and file references. Private object storage holds the files themselves.
- **AI review.** The Python worker indexes notes in the background using Titan Text Embeddings V2. PostgreSQL stores the passages, embeddings, and document and page references. After submission, the Go API checks access, searches the authorized materials linked to the exam with pgvector, and calls Nova 2 Lite through Amazon Bedrock. The API validates citation references and indicates when the retrieved material provides insufficient evidence.

[Project description](project-description.md) · [Release plan](release-plan.md) · [Exam presets](exam-presets/README.md)

# PDF extraction benchmark

The hybrid importer is available for local testing through the Compose override. The standard Compose setup uses the existing importer.

## Run the prototype

From the worktree root, copy your development `.env` into this worktree and use its own Compose project and database. Free the default local ports if a different ExamSim stack is running on them.

```powershell
docker compose -f compose.yaml -f compose.hybrid.yaml up -d --build api
cd web
npm ci
npm run dev
```

Upload a paper and open **Review conversion**. When critical issues block publication, select **Resolve issues** in the review footer. The dialog lists the regions that need verification or correction. Select **Repair region** to edit that page’s questions directly or add a missing question. The draft’s **Open original PDF** link is available for comparison. Confirm each affected region is complete before publishing. In this pilot, image-only pages require review because OCR can omit entire questions. A correction can be saved before finishing the region. Ruled tables can appear as ordered source images among editable text and choices. The server renders these images from the owner's original PDF on demand and checks access for drafts and attempts.

The worker uses local Poppler, Tesseract and PostgreSQL. `EXAMSIM_IMPORT_WORKERS` sets concurrency from 1 to 4 and defaults to 1. Cancelling a conversion releases its database claim and makes the draft retryable. A retry starts a new run and keeps the original files available. The import tracks the extractor version and processed page count.

## Reproduce the comparison

The initial fixture has 20 questions on seven pages, 100 answer choices and two required visual regions. It was reviewed against rendered PDF pages. The user-supplied PDF, manually checked transcription and per-engine text stay under the ignored `.local/ocr-benchmark/` directory. Use the original file and the reviewed `gold.json` together. The fixture stores a SHA-256 digest, page and question identifiers, verbatim prompts, ordered labeled choices and visual boxes expressed as fractions of visible page width and height.

From the worktree root after building the API image:

```powershell
$bench = (Resolve-Path .local/ocr-benchmark).Path
docker compose run --rm --no-deps -v "${bench}:/bench:ro" --entrypoint go api run ./cmd/importbench -mode legacy -gold /bench/gold.json -pdf /bench/midterm-practice-1.pdf
docker compose run --rm --no-deps -v "${bench}:/bench:ro" --entrypoint go api run ./cmd/importbench -mode hybrid -gold /bench/gold.json -pdf /bench/midterm-practice-1.pdf
```

For configurations C and D, run `api/cmd/importbench/docling_pages.py` in the Docling experiment environment from `feat/docling-ocr` or an equivalent local image and save its output to `.local/ocr-benchmark/docling-geometry.json`. It uses full-page RapidOCR and two CPU threads. Use the experiment's pinned dependencies and preloaded model cache. Then rerun the benchmark command with `-mode docling` or `-mode hybrid-docling`, adding `-pages /bench/docling-geometry.json`. D uses geometry and a separate line confidence threshold for the slash correction. Its reported time includes full-document Docling extraction plus reconciliation.

The same parser scores every mode. Use `-reconcile-confidence` and `-critical-confidence` to evaluate different Tesseract thresholds without changing the application defaults. Prompt accuracy normalizes whitespace. Native prose and choice accuracy are scored separately from visual coverage. The visual metric checks that at least 85% of the reviewed visual area is present. Numerical and symbol error counts compare token sequences in the prompts and choices. The end-to-end test additionally checks that the two table images can be fetched and rendered by the owner and are denied to a second account. Run it with `EXAMSIM_TEST_DATABASE_URL` pointing to a dedicated test database and `EXAMSIM_TEST_OCR_PDF` pointing to the private sample.

## Initial results

| Configuration | Questions matched | Exact prompts | Exact choices | Prompt word edits | Numeric / symbol edits | Required visual crops | Time |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| A · Poppler with OCR on empty pages | 20/20 | 1/20 | 90/100 | 81 | 7 / 0 | 0/2 | 0.4 s |
| B · Poppler + targeted Tesseract | 20/20 | 19/20 | 100/100 | 1 | 0 / 0 | 2/2 | 31.2 s |
| C · Full-page Docling + RapidOCR | 20/20 | 10/20 | 92/100 | 39 | 10 / 1 | 0/2 | 114.0 s |
| D · Poppler + Docling/RapidOCR line reconciliation | 20/20 | 12/20 | 100/100 | 13 | 0 / 0 | 2/2 | 118.1 s |

B measured 1 prompt word edit out of 1,212 words, 2 character edits out of 6,849 characters and correct choice order on all 20 questions. It had no errors detected by the numerical, symbol, question-boundary or required-visual checks on this document. Seventeen questions had exact editable prose and choices without relying on a visual crop.

The benchmark uses one printed English exam. A raster-only copy of the same paper matched 11 of 20 questions and extracted 28 of 100 choices exactly. It preserved neither required table. The prototype flagged all seven image-only pages and blocks publication until they are verified. Scanned, rotated, multi-column and mixed-format papers still need a separate reviewed corpus before enabling the hybrid extractor by default. The initial visual detector handles ruled tables. General diagram and whole-question detection, advanced question types and section-aware answer matching remain pending. The key reader accepts numbered model answers and validates numbered or simple grid-based choice keys. Ambiguous answers stay blank. Comparable CPU and peak memory scores and standalone RapidOCR configuration E remain pending.

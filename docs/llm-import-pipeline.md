# How PDF import works

This page explains how an uploaded exam PDF becomes practice questions. It covers what each step does, why it is built that way, and how to change the model or provider.

## The short version

The app reads the exact words from the PDF itself. A language model then works out the structure: where each question starts and ends, which lines are the options, which picture belongs to which question, and which option is ticked. The model only **points at** lines and pictures by their IDs. It never retypes text, so it cannot change a number or drop a "not". Code checks every answer the model gives. Anything the app is unsure about is flagged, and nothing is published until a person has reviewed the critical flags.

## The flow

```
1. UPLOAD
   You upload the question paper (and optionally an answer key).
   The server saves it and queues a conversion job.

2. READ THE TEXT  (Poppler, free, on our server)
   Every line of text and where it sits on the page.
   A small word printed against the one before it, set lower or
   higher, is written as a subscript x_{a} or superscript x^{2}.
   Some equation fonts (Word's Cambria Math, for example) break the
   PDF's text layer: x₁ comes out as "𝑥#". Such lines are spotted
   (maths letters next to subscripts made of punctuation), and once a
   paper has one, every line with maths letters is shown to students
   as a picture of the printed line instead of its text.
   Pages with no text (scans) go through Tesseract OCR.

3. PICTURE EACH PAGE AND FIND VISUALS  (free, on our server)
   Each page is rendered as an image about 1200 px tall.
   Three detectors mark visual regions:
     - pictures embedded in the PDF (pasted formulas, plots, photos),
       at the exact position the PDF records (Poppler's pdftohtml)
     - ruled tables (grids of lines)
     - anything else that is ink but not text: circuits, graphs,
       trees, chemical structures, drawn diagrams
   Each region gets an ID such as 12:R1 (page 12, region 1).
   A region's edges are pulled back from any text line outside it, so
   a crop never shows the bottom of the sentence above it.

4. ASK THE MODEL FOR THE STRUCTURE  (paid, about 5-6 cents per 40 pages)
   Pages go to the model in batches of 6. For each page it gets:
     - the page image, with every region outlined in red
     - the numbered text lines, such as "12:7 What is the entropy..."
   It also sees the page before and after its batch, so a question
   that crosses a batch boundary is not cut in half.
   It answers by calling one tool with a fixed JSON format:
     "Question 25 = lines 20:3-20:6, then region 20:R1, then line 20:8.
      Its answer 0.88 is written inside line 20:8. Marks: 2.0."

5. CHECK THE ANSWER  (free, in code)
   Rejected and retried (with the problems listed) if:
     - a line or region ID does not exist, or a range runs backwards
     - a question has no number or no text
     - more than a quarter of the lines were not placed anywhere
   After two failed tries on the cheap model, the batch goes to a
   stronger model once. If that fails too, the whole paper falls back
   to the old rule-based parser.

6. BUILD THE QUESTIONS  (free, in code)
   - Text and pictures keep their printed order, even when the model
     lists a picture after the text around it.
   - An answer option can be a picture, or have one between its words,
     such as a formula pasted as an image.
   - Text comes from the PDF lines the model pointed at. Lines the PDF
     wrapped only because the page ran out of width are joined into
     paragraphs; list items and short lines keep their own line.
   - A tick mark (✓) on an option is read directly from the text, so the
     correct answer does not depend on the model.
   - Written answers inside a question line are blanked to "____" and
     stored as the model answer.
   - Lines whose meaning depends on layout (stacked fractions, sums with
     limits, matrices, code) are shown as a picture of the original
     lines. Lines with only sub- and superscripts stay as text.
   - Shared material, such as a scenario or data table used by several
     questions, is attached to every question that needs it. If a batch
     names it differently, the question gets its section's material.
   - Answers printed apart from their questions, as in an "Answers"
     section ("2B. a, c, d, e") or an answer key at the end, are matched
     to the question by its number, even when they are in a later batch.
   - Figures printed under "Notes:" or "Solution:" are never attached to
     a question, because they can reveal its answer. The solution ends at
     the next line the model placed in a question, so it works whatever
     the numbering looks like ("Question #: 5", "5A.", "Q5(a)").
   - Marks printed on their own line ("Item Weight: 1.0") win over the
     model's reading when the two differ.
   - Question numbers are checked against the printed "Question #: N"
     labels. A missed line between the question text and its options is
     put back.

7. FLAG ANYTHING UNCERTAIN
   critical  blocks publishing: number gaps, repeated numbers, a
             page line that looks like a missing question, scanned pages
   warning   check it: lines not placed anywhere, unattached
             figures, the model's own notes of doubt

8. SAVE AS A DRAFT -> YOU REVIEW -> PUBLISH

9. SHOW IT TO STUDENTS
   Multiple-select questions show tick boxes; the rest show one choice.
   Text shows x_{a} and x^{2} as real sub- and superscripts.
   Crops are served at 3 pixels per PDF point and shown at their
   printed size next to the text (taking 11pt as the paper's body
   text), so they grow with the student's text size setting.
   Diagrams and tables are centred; formulas sit with the text, and a
   small pasted symbol (such as ŷ) sits inside its sentence.
   Picture backgrounds blend with the colour behind them.
```

## Question types

| Type | When | What students do |
| --- | --- | --- |
| Multiple choice, one answer | The paper prints lettered options | Pick one option |
| Multiple choice, several answers | The wording allows several ("select all that apply", "one or more", "statement(s) is/are"), or the solution ticks more than one option | Tick every option that applies |
| Short answer | No options | Type an answer |

A multiple-select question counts as correct only when the student picks exactly the right options; there is no partial credit yet. In the review screen, "Students can select several options" switches a question between one answer and several. The mode is stored in the question's content as `"selection": "multiple"`, and an answer stores the chosen option ids joined by commas.

## Why the model points instead of typing

| If the model typed the text | Because the model points at lines |
| --- | --- |
| It could silently change "11" to "17" or drop "not" | The words are always the PDF's own |
| Output is long, and output tokens are the expensive part | Output is short: IDs and labels |
| Nothing to check its typing against | Code can check every ID it returns |

## Cost and speed

Measured on a 42-page solution paper (CS2109S midterm, 58 questions, 21 figures) with Claude Haiku 5.5 through Command Code:

| | Per paper |
| --- | --- |
| Model calls | 8-10 (7 batches plus retries) |
| Input tokens | about 90k, most read back from the prompt cache on retries |
| Output tokens | about 85-100k, mostly the model's reasoning |
| Cost | about $0.05-0.06, up to about $0.13 when a batch escalates to Sonnet |
| Time | about 2-2.5 minutes |

Haiku costs $0.10 per million input tokens and $0.50 per million output tokens. Sonnet 5.5, the fallback, costs 20 times more, so it only runs on a batch Haiku failed twice. Tested on the same paper, raising effort from `low` to `high` made Haiku run out of output space without improving the result, so the default is `low`.

## Accuracy

Four CS2109S papers have been tested:

| Paper | Format | Result |
| --- | --- | --- |
| AY24/25 Sem 1 midterm, with solutions (42 pages, 58 questions) | Examplify export, ticks mark answers | Scored against a reviewed answer file: 58 of 58 on every check in the latest runs |
| AY24/25 Sem 1 final, no solutions (40 pages, 39 questions) | Examplify export, formulas and options pasted as images | All 39 questions, every picture option attached |
| AY24/25 Sem 2 final, with solutions (34 pages, 35 questions) | Word, Cambria Math equations, "1A"-style numbering | All 35 questions, all tables and diagrams; garbled maths shown as printed |
| AY25/26 Sem 1 final, with solutions (32 pages, 35 questions) | Word, lowercase a-g options, answers in "Answers" sections after each part, fill-in blanks | All 35 questions, every answer from the "Answers" sections, every shared scenario (after the answer-key and section repairs) |

The midterm is scored by `api/cmd/llmimport` against `.local/llm-benchmark/gold.json` (not committed). Five runs on 21 December 2026, with the repairs below added between them:

| Check | Result per run |
| --- | --- |
| Questions found | 58 of 58 in every run |
| Option counts, correct options, written answers | 58 of 58 in every run |
| Marks | 57-58 of 58 (58 in both runs after the marks repair) |
| Required figures and tables attached | 57-58 of 58 (58 in all three runs after the prompt change) |
| Answer marks (✓, "Notes:") leaking into student text | 0, except one run before the leak filter was added |
| Questions flagged critical | 0 |
| Cost per paper | about $0.05, or $0.13-0.14 when a batch was escalated to the fallback model |
| Time | 2-3 minutes |

The model gives slightly different results each run, so the code checks and repairs its answer instead of trusting it:

- Questions repeated by two neighbouring batches are merged, and numbers the model shifted are corrected from the printed "Question #" labels.
- If the model leaves out a question's marks, they are read from the single "Item Weight" or "Marks" line between that question and the next. A long worked solution can push that line into the next batch.
- Before a question is saved, its text is cleaned. Lines with a tick, copies of its own answer options, marks or question labels, group titles and repeated lines are removed.
- The prompt says that a follow-up question ("You decide to start by...") gets the scenario's table even when it does not mention it.

Earlier runs, before these repairs, sometimes lost, doubled or misnumbered questions where batches met. The numbering checks flagged every such case as critical, so none could be published unnoticed.

## Where the code is

| File | Job |
| --- | --- |
| `api/internal/extraction/line_text.go` | A line's text, with sub- and superscripts written as `x_{a}` and `x^{2}` |
| `api/internal/extraction/figures.go` | Rendering pages, finding embedded pictures and drawn figures, outlining them for the model |
| `api/internal/structure/pipeline.go` | Splitting the paper into batches, building each request, retrying and escalating |
| `api/internal/structure/prompt.go` | The model's instructions and the JSON format it must answer in |
| `api/internal/structure/check.go` | Rejecting an answer with ids that do not exist or too many lines left out |
| `api/internal/structure/assemble.go` | Turning checked answers into questions: copying text, crops and options |
| `api/internal/structure/finish.go` | Whole-paper repairs (numbers, marks, solution figures, leaks) and review flags |
| `api/internal/structure/text.go` | Joining wrapped lines, spotting garbled maths, tidying answers |
| `api/internal/structure/patterns.go` | Every label the code recognises on a page; the first place to look for a new paper format |
| `api/internal/structure/anthropic.go`, `model.go`, `config.go` | The provider call, the `Model` interface and the `EXAMSIM_LLM_*` settings |
| `api/structured_import.go` | Saving the result as a draft |
| `api/choice_selection.go` | One-answer or several-answer questions and how a multiple-select answer is stored |
| `api/cmd/llmimport` | The benchmark tool |
| `web/src/components/QuestionRenderer.tsx`, `SourceCrop.tsx`, `RichText.tsx` | Showing questions, crops and sub- and superscripts to students |

Each repair in `finish.go` exists because a real paper failed without it; the tests in `pipeline_test.go` name the case each one covers.

## Settings

Set these in `.env`. Without an API key the importer uses the old rule-based parser.

| Variable | Default | Meaning |
| --- | --- | --- |
| `EXAMSIM_LLM_API_KEY` | falls back to `COMMAND_CODE_API_KEY` | Provider key |
| `EXAMSIM_LLM_BASE_URL` | `https://api.commandcode.ai/provider` | Any Anthropic Messages-format endpoint |
| `EXAMSIM_LLM_MODEL` | `claude-haiku-5-5` | Model for every batch |
| `EXAMSIM_LLM_FALLBACK_MODEL` | `claude-sonnet-5-5` | Model for a batch that failed twice; `none` turns it off |
| `EXAMSIM_LLM_EFFORT` | `low` | Reasoning effort |
| `EXAMSIM_LLM_PARALLEL` | `3` | Batches sent at once. Set `1` if the provider refuses requests while others are running |
| `EXAMSIM_LLM_ZDR` | off | `true` asks Command Code to use zero-data-retention providers only |

After changing these, run `docker compose up -d api`.

## Changing provider

- **Anthropic directly:** set `EXAMSIM_LLM_BASE_URL=https://api.anthropic.com` and an Anthropic API key. No code changes.
- **A provider with a different API format** (OpenAI-style, Gemini): write a new type that implements `structure.Model` in `api/internal/structure/model.go`. It has one method that sends the parts (text and images) plus the tool schema and returns the tool's JSON. Nothing else changes.

## Testing a paper

Put the PDF in `.local/llm-benchmark/` (git-ignored), then run from the repository root:

```sh
docker compose run --rm -T -v "$PWD/.local/llm-benchmark:/bench" api \
  go run ./cmd/llmimport -pdf /bench/paper.pdf -gold /bench/gold.json
```

The API key comes from `.env` through `compose.yaml`. The tool prints every question as students would see it, the review flags, the cost, and with `-gold` a score against a reviewed answer file.

`-figures /bench/figures` writes each page with its detected regions outlined, and each region as a crop image, without calling the model. `-limit 6` uses only the first pages.

## Known limits

- **Answer format not enforced by the provider:** on 22 December 2026, Command Code stopped enforcing the tool's strict JSON format: a test call returned a field the format forbids and left out one it requires. Haiku then sometimes leaves out whole parts of its answer, so more batches are retried or sent to Sonnet. A midterm run that day cost $0.19 instead of $0.05, and one batch failed all three tries, which sends the paper to the rule-based parser. Anthropic's own API documents strict tool use as enforced, so pointing `EXAMSIM_LLM_BASE_URL` at it should avoid this; it has not been tested here yet.
- **No partial credit:** a multiple-select question scores only when every correct option, and nothing else, is ticked.
- **Explanations:** the review screen shows explanations as text only. A worked-solution figure is noted but not shown.
- **Questions longer than one batch plus one page:** the marks line can fall outside every batch. The code reads it from the page when exactly one "Item Weight" or "Marks" line sits between the question and the next one.
- **Sub- and superscripts glued into one word:** when the PDF stores a subscript inside a word, as in "RMD" for MD with a subscript R, the text cannot show it. The model usually shows such formulas as a picture.
- **Edited text:** the review screen shows the x_{a} notation as typed; students see it formatted. Editing the text of an option that has a picture between its words does not change what students see.
- **Several blanks in one question:** a question such as "fill in [ 1 , 2 , 3 ]" is stored as one short answer with one answer box.
- **Provider limits:** if the key is rejected, the plan's usage limit is reached or the balance runs out (Command Code reports this as a 400 saying "insufficient credits"), the import stops calling the model and uses the rule-based parser.
- **Privacy:** page images and text are sent to the model provider. Set `EXAMSIM_LLM_ZDR=true` to limit where they go.
- **Testing so far:** four papers, from one course: the CS2109S midterm with solutions and the final without (both Examplify exports), and two finals with solutions made in Word, with Cambria Math equations, "1A"-style numbering and separate answer sections. Scanned papers, two-column layouts, other languages and other faculties still need test papers.

# ExamSim Project Description

ExamSim is a planned web app that turns university past-year and practice papers into configurable digital exams. It is designed for students who want to practise with a time limit, navigation rules, and permitted tools similar to those they expect on exam day.

## How It Works

1. **Import a paper.** Upload a question paper, an answer document, or a combined PDF. ExamSim extracts text and uses optical character recognition (OCR) for scanned pages.
2. **Check and configure it.** Correct extracted questions, answer choices, and solutions before saving the exam. Set the time limit, navigation rules, and permitted tools.
3. **Take the exam.** Answer multiple-choice (one or several answers) and short-answer questions in a timed session with autosave and visible save and connection status. The exam submits when time expires.
4. **Review the attempt.** See submitted answers, available solutions and their sources, and time spent per question. See a score where the answer key supports scoring.

## What Makes It Useful

- **Practice with papers students already have.** Students can turn lecturer-provided PDFs into editable mock exams. Page crops preserve diagrams, equations, tables, and shared exhibits when they are difficult to extract as text.
- **Get explanations grounded in course materials.** A later release will let students upload lecture notes, link them to an exam, and ask follow-up questions after submission. Explanations will cite the source document and page.

## Project Documentation

- [System design](system-design.md)
- [Exam presets](exam-presets/README.md)
- [Release plan](release-plan.md)

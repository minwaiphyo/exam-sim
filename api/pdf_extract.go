package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
)

var (
	pdfPages         = regexp.MustCompile("(?m)^Pages:[ \\t]+([0-9]+)")
	numberedQuestion = regexp.MustCompile("^([0-9]{1,4})[.)][ \\t]+(.+)$")
	letteredChoice   = regexp.MustCompile("^([A-Fa-f])[.)][ \\t]+(.+)$")
)

func pdfTool(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.Output()
	return string(output), err
}
func inspectPDF(ctx context.Context, path string) (int32, error) {
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		return 0, apiProblem{503, "pdf_tools_unavailable", "PDF processing tools are unavailable."}
	}
	output, err := pdfTool(ctx, "pdfinfo", path)
	matches := pdfPages.FindStringSubmatch(output)
	if err != nil || len(matches) < 2 {
		return 0, apiProblem{400, "invalid_pdf", "Choose a readable PDF without password protection."}
	}
	pages, err := strconv.Atoi(matches[1])
	if err != nil || pages < 1 || pages > 80 {
		return 0, apiProblem{400, "invalid_pdf_pages", "Choose a PDF with 1 to 80 pages."}
	}
	return int32(pages), nil
}

type extractedQuestion struct {
	number  string
	prompt  string
	page    int32
	choices []draftChoice
	answer  string
}

func extractQuestions(pages []string) ([]extractedQuestion, error) {
	var questions []extractedQuestion
	var current *extractedQuestion
	for page, text := range pages {
		for line := range strings.SplitSeq(text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if match := numberedQuestion.FindStringSubmatch(line); match != nil {
				questions = append(questions, extractedQuestion{number: match[1], prompt: match[2], page: int32(page + 1)})
				current = &questions[len(questions)-1]
			} else if current != nil {
				match := letteredChoice.FindStringSubmatch(line)
				if match != nil {
					label := strings.ToUpper(match[1])
					duplicate := false
					for _, choice := range current.choices {
						if choice.Label == label {
							duplicate = true
						}
					}
					if !duplicate {
						current.choices = append(current.choices, draftChoice{Label: label, Text: match[2]})
						continue
					}
				}
				if n := len(current.choices); n > 0 {
					current.choices[n-1].Text += "\n" + line
				} else {
					current.prompt += "\n" + line
				}
			}
		}
	}
	if len(questions) == 0 {
		for page, text := range pages {
			if text = strings.TrimSpace(text); text != "" {
				questions = append(questions, extractedQuestion{prompt: text, page: int32(page + 1)})
			}
		}
	}
	if len(questions) == 0 || len(questions) > 300 {
		return nil, apiProblem{422, "unreadable_questions", "The converter could not identify a usable set of questions. Try uploading a clearer or shorter paper."}
	}
	for i := range questions {
		question := &questions[i]
		if len(question.choices) == 1 {
			choice := question.choices[0]
			question.prompt += "\n" + choice.Label + ". " + choice.Text
			question.choices = nil
		}
	}
	return questions, nil
}
func (p paperImports) readPages(ctx context.Context, job dbgen.ImportJob, doc dbgen.Document, processed *int32) ([]string, error) {
	if doc.ObjectKey != filepath.Base(doc.ObjectKey) {
		return nil, os.ErrNotExist
	}
	path := filepath.Join(p.dir, doc.ObjectKey)
	output, err := pdfTool(ctx, "pdftotext", "-layout", "-enc", "UTF-8", path, "-")
	if err != nil {
		return nil, fmt.Errorf("extract PDF text: %w", err)
	}
	raw := strings.Split(output, "\f")
	pages := make([]string, doc.PageCount.Int32)
	temp, err := os.MkdirTemp("", "examsim-ocr-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	prefix := filepath.Join(temp, "page")
	for i := range pages {
		if i < len(raw) {
			pages[i] = strings.TrimSpace(raw[i])
		}
		if pages[i] == "" {
			number := strconv.Itoa(i + 1)
			if _, err = pdfTool(ctx, "pdftoppm", "-f", number, "-l", number, "-scale-to", "1800", "-singlefile", "-png", path, prefix); err != nil {
				return nil, err
			}
			pages[i], err = pdfTool(ctx, "tesseract", prefix+".png", "stdout")
			if err != nil {
				return nil, err
			}
		}
		*processed += 1
		count, err := dbgen.New(p.db).SaveImportProgress(ctx, dbgen.SaveImportProgressParams{ID: job.ID, ClaimToken: job.ClaimToken, PagesProcessed: *processed})
		if err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, pgx.ErrNoRows
		}
	}
	return pages, nil
}
func (p paperImports) convert(ctx context.Context, job dbgen.ImportJob) error {
	q := dbgen.New(p.db)
	doc, err := q.GetImportDocument(ctx, job.QuestionDocumentID)
	if err != nil {
		return err
	}
	var processed int32
	pages, err := p.readPages(ctx, job, doc, &processed)
	if err != nil {
		return err
	}
	questions, err := extractQuestions(pages)
	if err != nil {
		return err
	}
	if job.AnswerKeyDocumentID.Valid {
		key, err := q.GetImportDocument(ctx, job.AnswerKeyDocumentID)
		if err != nil {
			return err
		}
		pages, err := p.readPages(ctx, job, key, &processed)
		if err != nil {
			return err
		}
		answers := make(map[string]string)
		for line := range strings.SplitSeq(strings.Join(pages, "\n"), "\n") {
			if m := numberedQuestion.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				answers[m[1]] = strings.TrimSpace(m[2])
			}
		}
		for i := range questions {
			question := &questions[i]
			answer := answers[question.number]
			if len(question.choices) == 0 {
				question.answer = answer
				continue
			}
			for j := range question.choices {
				choice := &question.choices[j]
				choice.Correct = strings.EqualFold(choice.Label, strings.TrimRight(answer, ".)"))
			}
		}
	}
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.LockImportExam(ctx, dbgen.LockImportExamParams{ID: job.ExamID, OwnerID: doc.OwnerID}); err != nil {
			return err
		}
		if _, err := q.LockClaimedImportJob(ctx, dbgen.LockClaimedImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken}); err != nil {
			return err
		}
		for i, question := range questions {
			kind := "short_answer"
			if len(question.choices) > 0 {
				kind = "multiple_choice"
			}
			id, err := q.CreateImportedQuestion(ctx, dbgen.CreateImportedQuestionParams{ExamID: job.ExamID, Position: int32(i + 1), Type: kind, Prompt: question.prompt, ModelAnswer: pgtype.Text{String: question.answer, Valid: question.answer != ""}})
			if err != nil {
				return err
			}
			if err = q.CreateImportedSource(ctx, dbgen.CreateImportedSourceParams{ExamID: job.ExamID, QuestionID: id, DocumentID: doc.ID, PageNumber: question.page}); err != nil {
				return err
			}
			for j, choice := range question.choices {
				if err = q.CreateImportedChoice(ctx, dbgen.CreateImportedChoiceParams{QuestionID: id, Position: int32(j + 1), Label: choice.Label, Content: choice.Text, IsCorrect: pgtype.Bool{Bool: choice.Correct, Valid: choice.Correct}}); err != nil {
					return err
				}
			}
		}
		count, err := q.CompleteImportJob(ctx, dbgen.CompleteImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken})
		if err == nil && count != 1 {
			return pgx.ErrNoRows
		}
		return err
	})
}

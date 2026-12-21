package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
	"github.com/minwaiphyo/exam-sim/api/internal/structure"
)

// cloneDocument copies the pages and visuals the structure pass appends to,
// so a failed pass leaves the basic parser's input untouched.
func cloneDocument(doc extraction.Document) extraction.Document {
	out := doc
	out.Pages = make([]extraction.Page, len(doc.Pages))
	for i, page := range doc.Pages {
		page.Visuals = slices.Clone(page.Visuals)
		out.Pages[i] = page
	}
	return out
}

func (p paperImports) saveStructured(ctx context.Context, job dbgen.ImportJob, doc dbgen.Document, converted extraction.Document, result structure.Result, answers map[string]string, policy extraction.ConfidencePolicy) error {
	config, err := json.Marshal(map[string]any{
		"native": "poppler", "ocr": "tesseract", "device": "cpu", "correctionConfidence": policy.MinCorrection, "scannedCriticalConfidence": policy.MinScannedCritical,
		"structure": map[string]any{
			"version": structure.Version, "model": result.Model, "calls": result.Calls, "retries": result.Retries, "escalated": result.Escalated,
			"inputTokens": result.Usage.InputTokens, "cacheReadTokens": result.Usage.CacheReadTokens, "cacheWriteTokens": result.Usage.CacheWriteTokens,
			"outputTokens": result.Usage.OutputTokens, "estimatedCostUSD": result.Usage.CostUSD,
		},
	})
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.LockImportExam(ctx, dbgen.LockImportExamParams{ID: job.ExamID, OwnerID: doc.OwnerID}); err != nil {
			return err
		}
		if _, err := q.LockClaimedImportJob(ctx, dbgen.LockClaimedImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken}); err != nil {
			return err
		}
		n, err := q.SetImportExtraction(ctx, dbgen.SetImportExtractionParams{ID: job.ID, ClaimToken: job.ClaimToken,
			ExtractionVersion: pgtype.Text{String: converted.Version + "+" + structure.Version, Valid: true}, ExtractionConfig: config})
		if err != nil {
			return err
		}
		if n != 1 {
			return pgx.ErrNoRows
		}
		recorded := make(map[string]bool)
		addIssue := func(page int, severity, reason string, evidence []byte) error {
			key := fmt.Sprintf("%d:%s:%s", page, severity, reason)
			if recorded[key] {
				return nil
			}
			recorded[key] = true
			return q.AddImportReviewIssue(ctx, dbgen.AddImportReviewIssueParams{JobID: job.ID, PageNumber: int32(min(max(page, 1), len(converted.Pages))), Severity: severity, Reason: reason, Evidence: evidence})
		}
		for _, page := range converted.Pages {
			for _, issue := range page.Issues {
				evidence, err := json.Marshal(issue)
				if err != nil {
					return err
				}
				if err := addIssue(page.Number, issue.Severity, issue.Reason, evidence); err != nil {
					return err
				}
			}
		}
		for _, issue := range result.Issues {
			if err := addIssue(issue.Page, issue.Severity, issue.Reason, nil); err != nil {
				return err
			}
		}
		if len(result.Questions) == 0 {
			if err := addIssue(1, "critical", "No questions were identified. Review the original PDF and add the questions before publishing.", nil); err != nil {
				return err
			}
		}
		numbers := make(map[string]int)
		for _, question := range result.Questions {
			numbers[question.Number]++
		}
		for i, question := range result.Questions {
			keyAnswer := ""
			if numbers[question.Number] == 1 {
				keyAnswer = answers[question.Number]
			}
			if err := saveStructuredQuestion(ctx, q, job, doc, converted, question, int32(i+1), keyAnswer); err != nil {
				return err
			}
		}
		count, err := q.CompleteImportJob(ctx, dbgen.CompleteImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken})
		if err == nil && count != 1 {
			return pgx.ErrNoRows
		}
		return err
	})
}

func saveStructuredQuestion(ctx context.Context, q *dbgen.Queries, job dbgen.ImportJob, doc dbgen.Document, converted extraction.Document, question structure.Question, position int32, keyAnswer string) error {
	kind := "short_answer"
	if len(question.Choices) > 0 {
		kind = "multiple_choice"
	}
	var prose []string
	for _, b := range question.Blocks {
		if b.Text != "" {
			prose = append(prose, b.Text)
		}
	}
	plain := strings.TrimSpace(strings.Join(prose, "\n"))
	if plain == "" {
		plain = "See the original question region."
	}
	id, err := q.AddHybridQuestion(ctx, dbgen.AddHybridQuestionParams{ExamID: job.ExamID, Position: position, Type: kind, Prompt: plain})
	if err != nil {
		return err
	}
	for page := max(question.FirstPage, 1); page <= min(max(question.LastPage, question.FirstPage), len(converted.Pages)); page++ {
		if err = q.CreateImportedSource(ctx, dbgen.CreateImportedSourceParams{ExamID: job.ExamID, QuestionID: id, DocumentID: doc.ID, PageNumber: int32(page)}); err != nil {
			return err
		}
	}
	content := importQuestionContent{Version: 1, Number: question.Number, Topic: question.Topic}
	if question.MultiSelect {
		content.Selection = "multiple"
	}
	crop := func(b structure.Block) (importContentBlock, error) {
		page := converted.Pages[b.Page-1]
		box, err := json.Marshal(sourceGeometry{Width: page.Width, Height: page.Height, Box: page.Visuals[b.Region].Box})
		if err != nil {
			return importContentBlock{}, err
		}
		sourceID, err := q.AddCropQuestionSource(ctx, dbgen.AddCropQuestionSourceParams{ExamID: job.ExamID, QuestionID: id, DocumentID: doc.ID, PageNumber: int32(b.Page), BoundingBox: box})
		area := page.Visuals[b.Region].Box
		return importContentBlock{Type: b.Kind, SourceID: sourceID.String(), Width: math.Round((area.Right-area.Left)*10) / 10, Height: math.Round((area.Bottom-area.Top)*10) / 10}, err
	}
	for _, b := range question.Blocks {
		if b.Kind == "text" {
			content.Blocks = append(content.Blocks, importContentBlock{Type: "text", Text: b.Text})
			continue
		}
		block, err := crop(b)
		if err != nil {
			return err
		}
		content.Blocks = append(content.Blocks, block)
	}
	choices := normalisedChoices(question.Choices)
	for i, choice := range choices {
		if len(choice.Blocks) == 0 {
			continue
		}
		picture := importChoiceContent{PictureOnly: strings.TrimSpace(question.Choices[i].Text) == ""}
		for _, b := range choice.Blocks {
			if b.Kind == "text" {
				picture.Blocks = append(picture.Blocks, importContentBlock{Type: "text", Text: b.Text})
				continue
			}
			block, err := crop(b)
			if err != nil {
				return err
			}
			picture.Blocks = append(picture.Blocks, block)
		}
		if content.Choices == nil {
			content.Choices = map[string]importChoiceContent{}
		}
		content.Choices[choice.Label] = picture
	}
	serialized, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if err = q.SetHybridQuestionContent(ctx, dbgen.SetHybridQuestionContentParams{ID: id, Content: serialized}); err != nil {
		return err
	}
	modelAnswer := strings.TrimSpace(question.ModelAnswer)
	if kind == "short_answer" && modelAnswer == "" {
		modelAnswer = keyAnswer
	}
	if kind == "short_answer" && modelAnswer != "" {
		if _, err = q.UpdateImportedQuestion(ctx, dbgen.UpdateImportedQuestionParams{ExamID: job.ExamID, ID: id, Prompt: plain, ModelAnswer: pgtype.Text{String: modelAnswer, Valid: true}}); err != nil {
			return err
		}
	}
	explanation := strings.TrimSpace(question.Explanation)
	for _, b := range question.ExplanationBlocks {
		if b.Kind == "table" || b.Kind == "figure" {
			explanation = strings.TrimSpace(explanation + "\n(The worked solution includes a figure; see the original PDF.)")
			break
		}
	}
	if err = q.SetImportedQuestionDetails(ctx, dbgen.SetImportedQuestionDetailsParams{ExamID: job.ExamID, ID: id,
		Explanation: pgtype.Text{String: explanation, Valid: explanation != ""}, Marks: pgtype.Text{String: question.Marks, Valid: question.Marks != ""}}); err != nil {
		return err
	}
	known := slices.ContainsFunc(choices, func(c structure.Choice) bool { return c.Correct != nil })
	if !known && keyAnswer != "" {
		label := strings.ToUpper(strings.Trim(keyAnswer, "(). "))
		if slices.ContainsFunc(choices, func(c structure.Choice) bool { return c.Label == label }) {
			for i := range choices {
				correct := choices[i].Label == label
				choices[i].Correct = &correct
			}
			known = true
		}
	}
	for i, choice := range choices {
		correct := choice.Correct != nil && *choice.Correct
		if err = q.CreateImportedChoice(ctx, dbgen.CreateImportedChoiceParams{QuestionID: id, Position: int32(i + 1), Label: choice.Label, Content: choice.Text,
			IsCorrect: pgtype.Bool{Bool: correct, Valid: known}}); err != nil {
			return err
		}
	}
	return nil
}

// normalisedChoices guarantees the unique, non-empty labels and text the
// schema requires.
func normalisedChoices(choices []structure.Choice) []structure.Choice {
	out := slices.Clone(choices)
	seen := map[string]bool{}
	relabel := false
	for _, c := range out {
		if c.Label == "" || seen[c.Label] {
			relabel = true
		}
		seen[c.Label] = true
	}
	for i := range out {
		if relabel {
			out[i].Label = string(rune('A' + i))
		}
		if strings.TrimSpace(out[i].Text) == "" {
			out[i].Text = "Option " + out[i].Label
		}
	}
	return out
}

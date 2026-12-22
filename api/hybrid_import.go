package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/minwaiphyo/exam-sim/api/internal/dbgen"
	"github.com/minwaiphyo/exam-sim/api/internal/examparse"
	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

type importContentBlock struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	SourceID string `json:"sourceId,omitempty"`
	// Width and Height give a crop's printed size in PDF points, so the
	// page can lay it out before the image loads.
	Width  float64 `json:"width,omitempty"`
	Height float64 `json:"height,omitempty"`
}

type importQuestionContent struct {
	Version   int                  `json:"version"`
	Number    string               `json:"number,omitempty"`
	Topic     string               `json:"topic,omitempty"`
	Selection string               `json:"selection,omitempty"`
	Blocks    []importContentBlock `json:"blocks"`
	// Choices holds pictures printed as answer options, by option label.
	Choices map[string]importChoiceContent `json:"choices,omitempty"`
}

type importChoiceContent struct {
	Blocks []importContentBlock `json:"blocks"`
	// PictureOnly marks an option printed only as a picture; its stored
	// text is a placeholder.
	PictureOnly bool `json:"pictureOnly,omitempty"`
}

type sourceGeometry struct {
	Width, Height float64
	Box           extraction.Box
}

var importedAnswerLine = regexp.MustCompile(`^(?i:Q\s*)?(\d{1,4})[.):\s]+(.+)$`)
var answerGridSeparator = regexp.MustCompile(`[ \t]{2,}|\|`)
var answerGridNumber = regexp.MustCompile(`^(?i:Q\s*)?(\d{1,4})[.):]?$`)
var answerGridLabel = regexp.MustCompile(`^(?:[A-La-l][.)]?|\([A-La-l]\))$`)

func (p paperImports) convert(ctx context.Context, job dbgen.ImportJob) error {
	q := dbgen.New(p.db)
	doc, err := q.GetImportDocument(ctx, job.QuestionDocumentID)
	if err != nil {
		return err
	}
	if !filepath.IsLocal(doc.ObjectKey) || filepath.Base(doc.ObjectKey) != doc.ObjectKey {
		return errors.New("invalid PDF storage key")
	}
	policy := extraction.DefaultConfidencePolicy()
	saveProgress := func(page int) error {
		count, err := q.SaveImportProgress(ctx, dbgen.SaveImportProgressParams{ID: job.ID, ClaimToken: job.ClaimToken, PagesProcessed: int32(page)})
		if err == nil && count == 0 {
			return pgx.ErrNoRows
		}
		return err
	}
	converted, err := extraction.Hybrid(ctx, extraction.Commands{}, filepath.Join(p.dir, doc.ObjectKey), int(doc.PageCount.Int32), policy, saveProgress)
	if err != nil {
		return err
	}
	answers := map[string]string{}
	if job.AnswerKeyDocumentID.Valid {
		key, err := q.GetImportDocument(ctx, job.AnswerKeyDocumentID)
		if err != nil {
			return err
		}
		if !filepath.IsLocal(key.ObjectKey) || filepath.Base(key.ObjectKey) != key.ObjectKey {
			return errors.New("invalid answer key storage key")
		}
		pages, err := extraction.ReadAnswerKeyText(ctx, extraction.Commands{}, filepath.Join(p.dir, key.ObjectKey), int(key.PageCount.Int32), func(page int) error {
			return saveProgress(len(converted.Pages) + page)
		})
		if err != nil {
			return err
		}
		answers = indexImportAnswers(pages)
	}
	structureStatus := "disabled"
	if p.structurer != nil {
		structured := cloneDocument(converted)
		result, err := p.structurer.Run(ctx, filepath.Join(p.dir, doc.ObjectKey), &structured, job.ID.String())
		log.Printf("Import job %s: structure pass by %s used %d calls, %d input and %d output tokens, about $%.4f",
			job.ID.String(), result.Model, result.Calls, result.Usage.InputTokens+result.Usage.CacheReadTokens+result.Usage.CacheWriteTokens, result.Usage.OutputTokens, result.Usage.CostUSD)
		if err == nil {
			return p.saveStructured(ctx, job, doc, structured, result, answers, policy)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Printf("Import job %s: structure pass failed, using the basic parser: %v", job.ID.String(), err)
		structureStatus = "failed"
	}
	questions, issues, err := examparse.Parse(converted.DraftPages())
	if err != nil {
		return err
	}
	if len(questions) == 0 && len(issues) == 0 {
		issues = append(issues, examparse.RegionIssue{Page: 1, Reason: "No question boundaries could be established. Review the original PDF before publishing."})
	}
	issues = append(issues, evaluateVisualAssignments(converted, questions)...)
	config, err := json.Marshal(map[string]any{
		"native": "poppler", "ocr": "tesseract", "device": "cpu", "correctionConfidence": policy.MinCorrection, "scannedCriticalConfidence": policy.MinScannedCritical,
		"structure": structureStatus,
	})
	if err != nil {
		return err
	}
	numbers := make(map[string]int)
	for _, question := range questions {
		numbers[question.Number]++
	}
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if _, err := q.LockImportExam(ctx, dbgen.LockImportExamParams{ID: job.ExamID, OwnerID: doc.OwnerID}); err != nil {
			return err
		}
		if _, err := q.LockClaimedImportJob(ctx, dbgen.LockClaimedImportJobParams{ID: job.ID, ClaimToken: job.ClaimToken}); err != nil {
			return err
		}
		n, err := q.SetImportExtraction(ctx, dbgen.SetImportExtractionParams{ID: job.ID, ClaimToken: job.ClaimToken, ExtractionVersion: pgtype.Text{String: converted.Version, Valid: true}, ExtractionConfig: config})
		if err != nil {
			return err
		}
		if n != 1 {
			return pgx.ErrNoRows
		}
		reviewed := make(map[string]bool)
		addIssue := func(page int, severity, reason string, evidence []byte) error {
			key := fmt.Sprintf("%d:%s:%s", page, severity, reason)
			if severity == "critical" && reviewed[key] {
				return nil
			}
			reviewed[key] = true
			return q.AddImportReviewIssue(ctx, dbgen.AddImportReviewIssueParams{JobID: job.ID, PageNumber: int32(page), Severity: severity, Reason: reason, Evidence: evidence})
		}
		fullPageReview := make(map[int]bool)
		for _, page := range converted.Pages {
			fullPageReview[page.Number] = page.Classification == "scanned" || page.Classification == "unresolved"
		}
		for _, issue := range issues {
			if fullPageReview[issue.Page] {
				continue
			}
			if err := addIssue(issue.Page, "critical", issue.Reason, nil); err != nil {
				return err
			}
		}
		for _, page := range converted.Pages {
			for _, issue := range page.Issues {
				evidence, err := json.Marshal(issue)
				if err != nil {
					return err
				}
				if err = addIssue(page.Number, issue.Severity, issue.Reason, evidence); err != nil {
					return err
				}
			}
		}
		for i, question := range questions {
			answer := answers[question.Number]
			if numbers[question.Number] > 1 {
				answer = ""
			}
			answer, answerKnown := verifiedImportAnswer(question, answer)
			if job.AnswerKeyDocumentID.Valid && !answerKnown {
				if err := addIssue(question.Page, "warning", "An answer key entry could not be matched reliably.", nil); err != nil {
					return err
				}
			}
			if err := saveHybridQuestion(ctx, q, job, doc, converted, question, int32(i+1), answer, answerKnown); err != nil {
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

// Leave ambiguous visual regions for review instead of silently dropping them
// or placing an internal region marker in answer text.
func evaluateVisualAssignments(document extraction.Document, questions []examparse.Question) []examparse.RegionIssue {
	assigned := make(map[string]bool)
	for _, question := range questions {
		for line := range strings.SplitSeq(question.Prompt, "\n") {
			if strings.HasPrefix(line, extraction.RegionMarker) {
				assigned[line] = true
			}
		}
		for i := range question.Choices {
			seen := question.Choices[i].Text
			question.Choices[i].Text = withoutCropMarkers(seen)
		}
	}
	var issues []examparse.RegionIssue
	for _, page := range document.Pages {
		for index := range page.Visuals {
			marker := fmt.Sprintf("%s%d:%d", extraction.RegionMarker, page.Number, index)
			if !assigned[marker] {
				issues = append(issues, examparse.RegionIssue{Page: page.Number, Reason: "A visual region could not be attached to a question. Check the original page before publishing."})
			}
		}
	}
	return issues
}

func indexImportAnswers(pages []string) map[string]string {
	answers := make(map[string]string)
	for _, text := range pages {
		for line := range strings.SplitSeq(text, "\n") {
			pairs := answerGridPairs(line)
			if pairs == nil {
				if m := importedAnswerLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
					pairs = [][2]string{{m[1], strings.TrimSpace(m[2])}}
				}
			}
			for _, pair := range pairs {
				if _, exists := answers[pair[0]]; exists {
					answers[pair[0]] = ""
				} else {
					answers[pair[0]] = pair[1]
				}
			}
		}
	}
	return answers
}

// Require a complete alternating grid of question identifiers and choice labels.
func answerGridPairs(line string) [][2]string {
	cells := answerGridSeparator.Split(strings.Trim(strings.TrimSpace(line), "|"), -1)
	var columns []string
	for _, cell := range cells {
		if cell = strings.TrimSpace(cell); cell != "" {
			columns = append(columns, cell)
		}
	}
	if len(columns) < 2 || len(columns)%2 != 0 {
		return nil
	}
	var pairs [][2]string
	for i := 0; i < len(columns); i += 2 {
		number := answerGridNumber.FindStringSubmatch(columns[i])
		if number == nil || !answerGridLabel.MatchString(columns[i+1]) {
			return nil
		}
		pairs = append(pairs, [2]string{number[1], columns[i+1]})
	}
	return pairs
}

func verifiedImportAnswer(question examparse.Question, answer string) (string, bool) {
	if len(question.Choices) == 0 {
		return answer, answer != ""
	}
	label := strings.ToUpper(strings.Trim(answer, "()."))
	for _, option := range question.Choices {
		if option.Label == label {
			return label, true
		}
	}
	return "", false
}

func saveHybridQuestion(ctx context.Context, q *dbgen.Queries, job dbgen.ImportJob, doc dbgen.Document, converted extraction.Document, question examparse.Question, position int32, answer string, answerKnown bool) error {
	kind := "short_answer"
	if len(question.Choices) > 0 {
		kind = "multiple_choice"
	}
	plain := withoutCropMarkers(question.Prompt)
	if plain == "" {
		plain = "See the original question region."
	}
	id, err := q.AddHybridQuestion(ctx, dbgen.AddHybridQuestionParams{ExamID: job.ExamID, Position: position, Type: kind, Prompt: plain})
	if err != nil {
		return err
	}
	for page := question.Page; page <= question.LastPage; page++ {
		if err = q.CreateImportedSource(ctx, dbgen.CreateImportedSourceParams{ExamID: job.ExamID, QuestionID: id, DocumentID: doc.ID, PageNumber: int32(page)}); err != nil {
			return err
		}
	}
	content := importQuestionContent{Version: 1, Number: question.Number}
	if kind == "multiple_choice" && multipleSelectPhrase.MatchString(plain) {
		content.Selection = "multiple"
	}
	var text []string
	flush := func() {
		if segment := strings.TrimSpace(strings.Join(text, "\n")); segment != "" {
			content.Blocks = append(content.Blocks, importContentBlock{Type: "text", Text: segment})
		}
		text = text[:0]
	}
	for line := range strings.SplitSeq(question.Prompt, "\n") {
		if !strings.HasPrefix(line, extraction.RegionMarker) {
			text = append(text, line)
			continue
		}
		flush()
		pageString, indexString, _ := strings.Cut(strings.TrimPrefix(line, extraction.RegionMarker), ":")
		pageNumber, errPage := strconv.Atoi(pageString)
		index, errIndex := strconv.Atoi(indexString)
		if errPage != nil || errIndex != nil || pageNumber < 1 || pageNumber > len(converted.Pages) {
			return errors.New("invalid extracted visual page")
		}
		page := converted.Pages[pageNumber-1]
		if index < 0 || index >= len(page.Visuals) {
			return errors.New("invalid extracted visual index")
		}
		visual := page.Visuals[index]
		box, err := json.Marshal(sourceGeometry{Width: page.Width, Height: page.Height, Box: visual.Box})
		if err != nil {
			return err
		}
		sourceID, err := q.AddCropQuestionSource(ctx, dbgen.AddCropQuestionSourceParams{ExamID: job.ExamID, QuestionID: id, DocumentID: doc.ID, PageNumber: int32(pageNumber), BoundingBox: box})
		if err != nil {
			return err
		}
		content.Blocks = append(content.Blocks, importContentBlock{Type: visual.Kind, SourceID: sourceID.String()})
	}
	flush()
	serialized, err := json.Marshal(content)
	if err != nil {
		return err
	}
	if err = q.SetHybridQuestionContent(ctx, dbgen.SetHybridQuestionContentParams{ID: id, Content: serialized}); err != nil {
		return err
	}
	if answerKnown && kind == "short_answer" {
		if _, err = q.UpdateImportedQuestion(ctx, dbgen.UpdateImportedQuestionParams{ExamID: job.ExamID, ID: id, Prompt: plain, ModelAnswer: pgtype.Text{String: answer, Valid: true}}); err != nil {
			return err
		}
	}
	for i, option := range question.Choices {
		if err = q.CreateImportedChoice(ctx, dbgen.CreateImportedChoiceParams{QuestionID: id, Position: int32(i + 1), Label: option.Label, Content: option.Text, IsCorrect: pgtype.Bool{Bool: option.Label == answer, Valid: answerKnown}}); err != nil {
			return err
		}
	}
	return nil
}

func withoutCropMarkers(text string) string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, extraction.RegionMarker) {
			lines = append(lines, line)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

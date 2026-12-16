// importbench compares extraction runs against a locally reviewed fixture.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/minwaiphyo/exam-sim/api/internal/examparse"
	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

type goldQuestion struct {
	examparse.Question
	RequiredVisuals []struct {
		Type   string
		Page   int
		Bounds [4]float64
	}
}
type goldFixture struct {
	PDFSHA256 string
	Questions []goldQuestion
}
type counts struct {
	Expected, Extracted, Matched, Missing, Duplicate                 int
	ExactPrompts, ExactChoices, CorrectChoiceOrder                   int
	ExpectedChoices, WordErrors, Words, CharacterErrors, Characters  int
	CriticalQuestions, FlaggedPages, RequiredVisuals, CoveredVisuals int
	ExactEditableProseAndChoices                                     int
	NumericTokens, NumericEdits, SymbolTokens, SymbolEdits           int
	QuestionsWithCriticalErrors, MissingChoices                      int
}

var numeric = regexp.MustCompile(`(?:[$€£])?[-−–]?\d+(?:[,.]\d+)*(?:%|/[A-Za-z0-9]+)?`)
var symbols = regexp.MustCompile(`[$€£][A-Za-z][A-Za-z0-9]*|[<>≤≥=÷×^]+|_{3,}|(?i:\b(?:not|except|incorrect)\b)`)
var minus = strings.NewReplacer("–", "-", "−", "-")

func main() {
	goldPath := flag.String("gold", "", "verified private JSON fixture")
	pdf := flag.String("pdf", "", "original PDF for hash validation and hybrid extraction")
	input := flag.String("pages", "", "baseline extraction text or Docling JSON")
	mode := flag.String("mode", "native", "legacy, native, docling, hybrid or hybrid-docling")
	policy := extraction.DefaultConfidencePolicy()
	flag.Float64Var(&policy.MinCorrection, "reconcile-confidence", policy.MinCorrection, "Tesseract confidence threshold for a correction")
	flag.Float64Var(&policy.MinScannedCritical, "critical-confidence", policy.MinScannedCritical, "Tesseract confidence threshold for numbers and symbols on scanned pages")
	flag.Parse()
	if err := run(*goldPath, *pdf, *input, *mode, policy); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(goldPath, pdf, input, mode string, policy extraction.ConfidencePolicy) error {
	if !(policy.MinCorrection >= 0 && policy.MinCorrection <= 100 && policy.MinScannedCritical >= 0 && policy.MinScannedCritical <= 100) {
		return fmt.Errorf("confidence thresholds must be between 0 and 100")
	}
	if goldPath == "" {
		return fmt.Errorf("supply -gold")
	}
	raw, err := os.ReadFile(goldPath)
	if err != nil {
		return err
	}
	var gold goldFixture
	if err = json.Unmarshal(raw, &gold); err != nil {
		return err
	}
	if len(gold.Questions) == 0 {
		return fmt.Errorf("fixture contains no questions")
	}
	pageCount := 0
	for _, q := range gold.Questions {
		pageCount = max(pageCount, q.Page)
	}
	if pdf != "" {
		raw, err = os.ReadFile(pdf)
		if err != nil {
			return err
		}
		if gold.PDFSHA256 != "" && !strings.EqualFold(fmt.Sprintf("%x", sha256.Sum256(raw)), gold.PDFSHA256) {
			return fmt.Errorf("PDF does not match the verified fixture")
		}
	}
	started := time.Now()
	var pages []string
	var document extraction.Document
	var externalSeconds float64
	switch mode {
	case "hybrid", "hybrid-docling":
		if pdf == "" {
			return fmt.Errorf("hybrid requires -pdf")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
		defer cancel()
		if mode == "hybrid-docling" {
			data, readErr := os.ReadFile(input)
			if readErr != nil {
				return readErr
			}
			var alternate extraction.LineOCRDocument
			if err = json.Unmarshal(data, &alternate); err != nil {
				return err
			}
			externalSeconds = alternate.EngineSeconds
			document, err = extraction.CompareLineOCR(ctx, extraction.Commands{}, pdf, pageCount, alternate)
		} else {
			document, err = extraction.Hybrid(ctx, extraction.Commands{}, pdf, pageCount, policy, nil)
		}
		if err != nil {
			return err
		}
		pages = document.TextPages()
	case "legacy":
		if pdf == "" {
			return fmt.Errorf("legacy requires -pdf")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
		defer cancel()
		pages, err = extraction.ReadLegacyText(ctx, extraction.Commands{}, pdf, pageCount, nil)
		if err != nil {
			return err
		}
	case "native", "docling":
		raw, err = os.ReadFile(input)
		if err != nil {
			return err
		}
		if mode == "docling" {
			if len(raw) > 0 && raw[0] == '{' {
				var alternate extraction.LineOCRDocument
				if err = json.Unmarshal(raw, &alternate); err != nil {
					return err
				}
				pages, externalSeconds = alternate.TextPages, alternate.EngineSeconds
			} else if err = json.Unmarshal(raw, &pages); err != nil {
				return err
			}
		} else {
			pages = strings.Split(string(raw), "\f")
			if len(pages) == pageCount+1 && strings.TrimSpace(pages[len(pages)-1]) == "" {
				pages = pages[:len(pages)-1]
			}
		}
	default:
		return fmt.Errorf("unknown mode %q", mode)
	}
	if len(pages) != pageCount {
		return fmt.Errorf("expected %d pages, got %d", pageCount, len(pages))
	}
	questions, issues, err := examparse.Parse(pages)
	if err != nil {
		return err
	}
	metrics := compare(gold.Questions, questions, document, issues)
	result := struct {
		Mode, Version, GoOS, GoArch string
		CPUs                        int
		WallSeconds                 float64
		Metrics                     counts
	}{mode, document.Version, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), time.Since(started).Seconds() + externalSeconds, metrics}
	output := json.NewEncoder(os.Stdout)
	output.SetIndent("", "  ")
	return output.Encode(result)
}

func compare(want []goldQuestion, got []examparse.Question, doc extraction.Document, issues []examparse.RegionIssue) counts {
	c := counts{Expected: len(want), Extracted: len(got)}
	type location struct {
		page   int
		number string
	}
	report := make(map[location]examparse.Question)
	flagged := make(map[int]bool)
	for _, issue := range issues {
		flagged[issue.Page] = true
	}
	for _, p := range doc.Pages {
		for _, issue := range p.Issues {
			if issue.Severity == "critical" {
				flagged[p.Number] = true
			}
		}
	}
	c.FlaggedPages = len(flagged)
	for _, q := range got {
		key := location{q.Page, q.Number}
		if _, exists := report[key]; exists {
			c.Duplicate++
			continue
		}
		report[key] = q
	}
	for _, expected := range want {
		actual, matched := report[location{expected.Page, expected.Number}]
		if matched {
			c.Matched++
		} else {
			c.Missing++
		}
		words := strings.Fields(expected.Prompt)
		actualWords := strings.Fields(actual.Prompt)
		c.Words += len(words)
		c.WordErrors += editDistance(words, actualWords)
		expectedChars := []rune(strings.Join(words, " "))
		actualChars := []rune(strings.Join(actualWords, " "))
		c.Characters += len(expectedChars)
		c.CharacterErrors += editDistance(expectedChars, actualChars)
		exactPrompt := strings.Join(words, " ") == strings.Join(actualWords, " ")
		if exactPrompt {
			c.ExactPrompts++
		}
		order := matched && len(expected.Choices) == len(actual.Choices)
		allChoices := order
		criticalError := compareCritical(&c, expected.Prompt, actual.Prompt) || !matched
		for i, choice := range expected.Choices {
			c.ExpectedChoices++
			if i >= len(actual.Choices) {
				c.MissingChoices++
				compareCritical(&c, choice.Text, "")
				criticalError = true
				continue
			}
			got := actual.Choices[i]
			if !strings.EqualFold(choice.Label, got.Label) {
				order = false
				criticalError = true
			}
			if strings.EqualFold(choice.Label, got.Label) && strings.Join(strings.Fields(choice.Text), " ") == strings.Join(strings.Fields(got.Text), " ") {
				c.ExactChoices++
			} else {
				allChoices = false
			}
			if compareCritical(&c, choice.Text, got.Text) {
				criticalError = true
			}
		}
		if order {
			c.CorrectChoiceOrder++
		}
		for _, required := range expected.RequiredVisuals {
			c.RequiredVisuals++
			covered := false
			if required.Page > 0 && required.Page <= len(doc.Pages) {
				page := doc.Pages[required.Page-1]
				for _, v := range page.Visuals {
					if v.Kind != required.Type {
						continue
					}
					l, t, r, b := required.Bounds[0]*page.Width, required.Bounds[1]*page.Height, required.Bounds[2]*page.Width, required.Bounds[3]*page.Height
					w, h := max(0, min(r, v.Box.Right)-max(l, v.Box.Left)), max(0, min(b, v.Box.Bottom)-max(t, v.Box.Top))
					if w*h >= (r-l)*(b-t)*.85 {
						covered = true
						break
					}
				}
			}
			if covered {
				c.CoveredVisuals++
			} else {
				criticalError = true
			}
		}
		if exactPrompt && allChoices && len(expected.RequiredVisuals) == 0 {
			c.ExactEditableProseAndChoices++
		}
		if criticalError {
			c.QuestionsWithCriticalErrors++
			if !flagged[expected.Page] {
				c.CriticalQuestions++
			}
		}
	}
	return c
}

func compareCritical(c *counts, want, got string) bool {
	wantNumeric := numeric.FindAllString(minus.Replace(want), -1)
	gotNumeric := numeric.FindAllString(minus.Replace(got), -1)
	wantSymbols := symbols.FindAllString(want, -1)
	gotSymbols := symbols.FindAllString(got, -1)
	numbers, symbolEdits := editDistance(wantNumeric, gotNumeric), editDistance(wantSymbols, gotSymbols)
	c.NumericTokens += len(wantNumeric)
	c.SymbolTokens += len(wantSymbols)
	c.NumericEdits += numbers
	c.SymbolEdits += symbolEdits
	return numbers != 0 || symbolEdits != 0
}

func editDistance[T comparable](a, b []T) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i, x := range a {
		prev := row[0]
		row[0] = i + 1
		for j, y := range b {
			cost := prev
			if x != y {
				cost++
			}
			prev, row[j+1] = row[j+1], min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}

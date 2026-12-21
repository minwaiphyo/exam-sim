// llmimport runs the hybrid extractor and the model structure pass on a PDF,
// prints what a student would see, and scores it against a reviewed fixture.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
	"github.com/minwaiphyo/exam-sim/api/internal/structure"
)

type goldQuestion struct {
	Number   string   `json:"number"`
	Choices  int      `json:"choices"`
	Correct  []string `json:"correct"`
	Answer   string   `json:"answer"`
	Marks    string   `json:"marks"`
	Visuals  int      `json:"visuals"`
	Includes []string `json:"includes"`
}

func main() {
	pdf := flag.String("pdf", "", "PDF to import")
	gold := flag.String("gold", "", "reviewed fixture to score against")
	out := flag.String("out", "", "write the structured result as JSON")
	figures := flag.String("figures", "", "only detect figures and write annotated pages to this directory")
	model := flag.String("model", "", "override EXAMSIM_LLM_MODEL")
	limit := flag.Int("limit", 0, "only use the first N pages")
	flag.Parse()
	if err := run(*pdf, *gold, *out, *figures, *model, *limit); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(pdf, goldPath, outPath, figureDir, model string, limit int) error {
	if pdf == "" {
		return fmt.Errorf("supply -pdf")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	count, err := pageCount(ctx, pdf)
	if err != nil {
		return err
	}
	started := time.Now()
	doc, err := extraction.Hybrid(ctx, extraction.Commands{}, pdf, count, extraction.DefaultConfidencePolicy(), nil)
	if err != nil {
		return err
	}
	fmt.Printf("extracted %d pages in %.1fs\n", len(doc.Pages), time.Since(started).Seconds())
	if limit > 0 && limit < len(doc.Pages) {
		doc.Pages = doc.Pages[:limit]
	}
	if figureDir != "" {
		return writeFigures(ctx, pdf, doc, figureDir)
	}
	if model != "" {
		os.Setenv("EXAMSIM_LLM_MODEL", model)
	}
	pipeline, err := structure.FromEnv(os.Getenv)
	if err != nil {
		return err
	}
	if pipeline == nil {
		return fmt.Errorf("set EXAMSIM_LLM_API_KEY")
	}
	pipeline.Log = func(format string, args ...any) { fmt.Printf("  call: "+format+"\n", args...) }
	started = time.Now()
	result, err := pipeline.Run(ctx, pdf, &doc, fmt.Sprintf("bench-%d", time.Now().UnixNano()))
	fmt.Printf("model %s: %d calls (%d retries, %d escalated), %d input + %d output tokens (cache read %d, write %d), about $%.4f, %.1fs\n",
		result.Model, result.Calls, result.Retries, result.Escalated, result.Usage.InputTokens, result.Usage.OutputTokens,
		result.Usage.CacheReadTokens, result.Usage.CacheWriteTokens, result.Usage.CostUSD, time.Since(started).Seconds())
	if err != nil {
		return err
	}
	for _, q := range result.Questions {
		fmt.Printf("\n── Q%s [%s] pages %d-%d marks=%s multi=%v\n", q.Number, q.Topic, q.FirstPage, q.LastPage, q.Marks, q.MultiSelect)
		for _, b := range q.Blocks {
			if b.Kind == "text" {
				fmt.Println(indent(b.Text))
			} else {
				fmt.Printf("    [%s crop, page %d]\n", b.Kind, b.Page)
			}
		}
		for _, c := range q.Choices {
			mark := " "
			if c.Correct != nil && *c.Correct {
				mark = "✓"
			}
			fmt.Printf("   %s %s. %s\n", mark, c.Label, c.Text)
		}
		if q.ModelAnswer != "" {
			fmt.Printf("    answer: %s\n", q.ModelAnswer)
		}
	}
	fmt.Println("\nreview issues:")
	for _, issue := range result.Issues {
		fmt.Printf("  p%d %s: %s\n", issue.Page, issue.Severity, issue.Reason)
	}
	if outPath != "" {
		raw, _ := json.MarshalIndent(result, "", "  ")
		if err := os.WriteFile(outPath, raw, 0600); err != nil {
			return err
		}
	}
	if goldPath != "" {
		return score(goldPath, result)
	}
	return nil
}

func indent(text string) string {
	return "    " + strings.ReplaceAll(text, "\n", "\n    ")
}

func pageCount(ctx context.Context, pdf string) (int, error) {
	raw, err := extraction.Commands{}.Run(ctx, "pdfinfo", pdf)
	if err != nil {
		return 0, err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if rest, ok := strings.CutPrefix(line, "Pages:"); ok {
			var n int
			_, err := fmt.Sscan(strings.TrimSpace(rest), &n)
			return n, err
		}
	}
	return 0, fmt.Errorf("pdfinfo did not report a page count")
}

func writeFigures(ctx context.Context, pdf string, doc extraction.Document, dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	embedded, err := extraction.EmbeddedImages(ctx, nil, pdf, doc.Pages)
	if err != nil {
		fmt.Println("embedded image positions unavailable:", err)
	}
	for i, page := range doc.Pages {
		img, err := extraction.RenderPage(ctx, nil, pdf, page.Number, 1200)
		if err != nil {
			return err
		}
		page.Visuals = append(page.Visuals, embedded[page.Number]...)
		page.Visuals = append(page.Visuals, extraction.DetectFigures(img, page)...)
		jpg, err := extraction.AnnotatedJPEG(img, page, page.Visuals)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("page-%02d.jpg", i+1)), jpg, 0600); err != nil {
			return err
		}
		var kinds []string
		for j, v := range page.Visuals {
			kinds = append(kinds, v.Kind)
			out, err := os.Create(filepath.Join(dir, fmt.Sprintf("crop-%02d-%d-%s.png", i+1, j, v.Kind)))
			if err != nil {
				return err
			}
			err = extraction.RenderCrop(ctx, out, pdf, page.Number, page.Width, page.Height, v.Box)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
		fmt.Printf("page %d: %d lines, regions %v\n", page.Number, len(page.Lines), kinds)
	}
	return nil
}

func score(path string, result structure.Result) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var gold []goldQuestion
	if err := json.Unmarshal(raw, &gold); err != nil {
		return err
	}
	byNumber := map[string]structure.Question{}
	for _, q := range result.Questions {
		byNumber[q.Number] = q
	}
	var found, choices, correct, answers, marks, visuals, includes, leaks int
	var failures []string
	for _, g := range gold {
		q, ok := byNumber[g.Number]
		if !ok {
			failures = append(failures, "Q"+g.Number+": missing")
			continue
		}
		found++
		if len(q.Choices) == g.Choices {
			choices++
		} else {
			failures = append(failures, fmt.Sprintf("Q%s: %d choices, expected %d", g.Number, len(q.Choices), g.Choices))
		}
		var got []string
		for _, c := range q.Choices {
			if c.Correct != nil && *c.Correct {
				got = append(got, c.Label)
			}
		}
		if slices.Equal(got, g.Correct) || (len(got) == 0 && len(g.Correct) == 0) {
			correct++
		} else {
			failures = append(failures, fmt.Sprintf("Q%s: correct %v, expected %v", g.Number, got, g.Correct))
		}
		if strings.TrimSpace(q.ModelAnswer) == g.Answer || (g.Answer != "" && strings.HasPrefix(strings.TrimSpace(q.ModelAnswer), g.Answer)) {
			answers++
		} else {
			failures = append(failures, fmt.Sprintf("Q%s: answer %q, expected %q", g.Number, q.ModelAnswer, g.Answer))
		}
		if q.Marks == g.Marks || strings.TrimSuffix(q.Marks, ".0") == strings.TrimSuffix(g.Marks, ".0") {
			marks++
		} else {
			failures = append(failures, fmt.Sprintf("Q%s: marks %q, expected %q", g.Number, q.Marks, g.Marks))
		}
		crops := 0
		var text []string
		for _, b := range q.Blocks {
			if b.Kind == "table" || b.Kind == "figure" {
				crops++
			}
			text = append(text, b.Text)
		}
		for _, c := range q.Choices {
			text = append(text, c.Text)
		}
		if crops >= g.Visuals {
			visuals++
		} else {
			failures = append(failures, fmt.Sprintf("Q%s: %d visuals, expected %d", g.Number, crops, g.Visuals))
		}
		all := strings.Join(text, "\n")
		ok = true
		for _, phrase := range g.Includes {
			if !strings.Contains(all, phrase) {
				ok = false
				failures = append(failures, fmt.Sprintf("Q%s: prompt is missing %q", g.Number, phrase))
			}
		}
		if ok {
			includes++
		}
		for _, leak := range []string{"✓", "Notes:", "Item Weight", "Question #"} {
			if strings.Contains(all, leak) {
				leaks++
				failures = append(failures, fmt.Sprintf("Q%s: student text contains %q", g.Number, leak))
				break
			}
		}
		if g.Answer != "" && strings.Contains(all, " "+g.Answer+" ") {
			failures = append(failures, fmt.Sprintf("Q%s: student text may reveal the answer %q", g.Number, g.Answer))
		}
	}
	n := len(gold)
	fmt.Printf("\nscore against %d reviewed questions\n", n)
	fmt.Printf("  questions found       %d/%d (extra: %d)\n", found, n, len(result.Questions)-found)
	fmt.Printf("  choice counts         %d/%d\n", choices, n)
	fmt.Printf("  correct options       %d/%d\n", correct, n)
	fmt.Printf("  written answers       %d/%d\n", answers, n)
	fmt.Printf("  marks                 %d/%d\n", marks, n)
	fmt.Printf("  required visuals      %d/%d\n", visuals, n)
	fmt.Printf("  key phrases in prompt %d/%d\n", includes, n)
	fmt.Printf("  answer-mark leaks     %d\n", leaks)
	for _, f := range failures {
		fmt.Println("  -", f)
	}
	return nil
}

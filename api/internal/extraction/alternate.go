package extraction

import (
	"context"
	"fmt"
	"strings"
)

// LineOCRDocument is the benchmark interchange for OCR engines that report
// line geometry but lack measured word boxes. All coordinates are visible-page points.
type LineOCRDocument struct {
	Pages         []LineOCRPage
	TextPages     []string
	EngineSeconds float64
}

type LineOCRPage struct {
	Number        int
	Width, Height float64
	Lines         []LineOCRReading
}

type LineOCRReading struct {
	Text  string
	Box   Box
	Score float64 // line confidence on the producing engine's 0–1 scale
}

func CompareLineOCR(ctx context.Context, runner Runner, path string, count int, alternate LineOCRDocument) (Document, error) {
	if len(alternate.Pages) != count {
		return Document{}, fmt.Errorf("alternate OCR result contains %d of %d pages", len(alternate.Pages), count)
	}
	hasLines := false
	for _, page := range alternate.Pages {
		hasLines = hasLines || len(page.Lines) > 0
	}
	if !hasLines {
		return Document{}, fmt.Errorf("alternate OCR result contains no line geometry")
	}
	policy := ConfidencePolicy{MinCorrection: 90, MinScannedCritical: 90}
	read := func(_ context.Context, page Page, _ string) ([]Line, []comparison, error) {
		side := alternate.Pages[page.Number-1]
		if side.Number != page.Number || incompatiblePageSize(side, page) {
			return nil, nil, fmt.Errorf("alternate OCR page %d uses incompatible geometry", page.Number)
		}
		var lines []Line
		for _, reading := range side.Lines {
			line := Line{Box: reading.Box}
			score := reading.Score * 100
			for _, word := range strings.Fields(reading.Text) {
				line.Tokens = append(line.Tokens, Token{Reading: Reading{Text: word, Source: "docling-rapidocr", Confidence: &score}, Box: reading.Box})
			}
			if len(line.Tokens) > 0 {
				lines = append(lines, line)
			}
		}
		return lines, matchLineOCR(page.Lines, lines, policy.MinCorrection), nil
	}
	doc, err := runHybrid(ctx, runner, path, count, nil, "docling-rapidocr", policy, read)
	if err != nil {
		return Document{}, err
	}
	doc.Version = "hybrid-docling-experiment-v1"
	return doc, nil
}

func incompatiblePageSize(external LineOCRPage, native Page) bool {
	return external.Width < native.Width-2 || external.Width > native.Width+2 ||
		external.Height < native.Height-2 || external.Height > native.Height+2
}

func matchLineOCR(native, ocr []Line, threshold float64) []comparison {
	var matches []comparison
	for li, line := range native {
		for ti, token := range line.Tokens {
			if !slashAnomaly(token.Text) {
				continue
			}
			expected := strings.ReplaceAll(wordKey(token.Text), "/", "ti")
			var candidate Token
			count := 0
			for _, side := range ocr {
				if tokenMatch(token.Box, side.Box) == 0 {
					continue
				}
				height := min(token.Box.Bottom-token.Box.Top, side.Box.Bottom-side.Box.Top)
				if overlap(token.Box.Top, token.Box.Bottom, side.Box.Top, side.Box.Bottom) < .65*height ||
					overlap(token.Box.Left, token.Box.Right, side.Box.Left, side.Box.Right) < .8*(token.Box.Right-token.Box.Left) {
					continue
				}
				for _, word := range side.Tokens {
					if wordKey(word.Text) == expected {
						candidate = word
						count++
					}
				}
			}
			if count == 1 && candidate.Confidence != nil && *candidate.Confidence >= threshold {
				matches = append(matches, comparison{li, ti, candidate})
			}
		}
	}
	return matches
}

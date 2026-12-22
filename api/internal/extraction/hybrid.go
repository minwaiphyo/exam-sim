package extraction

import (
	"context"
	"image"
	"os"
	"regexp"
	"strings"
	"unicode"
)

const HybridVersion = "hybrid-v1"

type ConfidencePolicy struct {
	MinCorrection, MinScannedCritical float64
}

func DefaultConfidencePolicy() ConfidencePolicy {
	return ConfidencePolicy{MinCorrection: 78, MinScannedCritical: 80}
}

var protected = regexp.MustCompile(`[0-9$€£%=_+*<>≤≥−÷×^]|(?i)\b(not|except|incorrect)\b`)
var slashToken = regexp.MustCompile(`^/?[A-Za-z]*(?:/[A-Za-z]+)?[.,;:?!>)]?$`)
var ligatures = strings.NewReplacer("ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl")

type comparison struct {
	line, token int
	ocr         Token
}

type pageEvidence struct {
	matches []comparison
}

type ocrReader func(context.Context, Page, string) ([]Line, []comparison, error)

func Hybrid(ctx context.Context, runner Runner, path string, count int, policy ConfidencePolicy, progress func(int) error) (Document, error) {
	read := func(ctx context.Context, page Page, prefix string) ([]Line, []comparison, error) {
		img, err := render(ctx, runner, path, prefix, page.Number, 2400)
		if err != nil {
			return nil, nil, err
		}
		lines, err := readOCR(ctx, runner, page, prefix+".png", img.Bounds().Dx(), img.Bounds().Dy())
		return lines, matchTokens(page.Lines, lines), err
	}

	pages, err := ReadNative(ctx, runner, path, count)
	if err != nil {
		return Document{}, err
	}
	scratch, err := os.MkdirTemp("", "examsim-hybrid-")
	if err != nil {
		return Document{}, err
	}
	defer os.RemoveAll(scratch)
	doc := Document{Version: HybridVersion, Pages: pages}
	evidence := make([]pageEvidence, len(pages))
	learned := make(map[string]map[string]int)
	for i := range doc.Pages {
		page := &doc.Pages[i]
		if err := ctx.Err(); err != nil {
			return Document{}, err
		}
		prefix := tempImage(scratch, page.Number)
		preview, err := render(ctx, runner, path, prefix, page.Number, 900)
		if err != nil {
			return Document{}, err
		}
		page.Visuals = detectRuledTables(preview, *page)
		if needsOCR(*page) {
			if err := acquireOCR(ctx, read, prefix, page, &evidence[i], learned, policy, hasInk(preview)); err != nil {
				return Document{}, err
			}
		} else {
			page.Classification = "native"
		}
		_ = os.Remove(prefix + ".png")
		if progress != nil {
			if err := progress(page.Number); err != nil {
				return Document{}, err
			}
		}
	}
	// A corruption seen repeatedly on OCR-checked pages can identify other
	// pages needing validation, even if those pages contain no slash anomaly.
	for i := range doc.Pages {
		page := &doc.Pages[i]
		if page.Classification == "native" && hasLearnedAnomaly(*page, learned) {
			prefix := tempImage(scratch, page.Number)
			if err := acquireOCR(ctx, read, prefix, page, &evidence[i], learned, policy, true); err != nil {
				return Document{}, err
			}
			_ = os.Remove(prefix + ".png")
		}
		reconcile(page, evidence[i], learned, policy.MinCorrection)
	}
	return doc, nil
}

func acquireOCR(ctx context.Context, read ocrReader, prefix string, page *Page, evidence *pageEvidence, learned map[string]map[string]int, policy ConfidencePolicy, ink bool) error {
	page.Classification = "blank"
	if len(page.Lines) == 0 && !ink {
		return nil
	}
	lines, matches, err := read(ctx, *page, prefix)
	if err != nil || len(lines) == 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		page.Classification = "unresolved"
		page.Issues = append(page.Issues, Issue{Severity: "critical", Reason: "OCR could not verify this page. Review its original PDF region.", Box: Box{0, 0, page.Width, page.Height}, Source: "tesseract"})
		return nil
	}
	if len(page.Lines) == 0 {
		page.Classification = "scanned"
		page.Lines = mergeChoiceLabels(lines)
		// A single OCR read can silently omit question boundaries and figures.
		// Keep these pages in review until independent layout coverage is established.
		page.Issues = append(page.Issues, Issue{Severity: "critical", Reason: "This page needs review for missing questions, choices, figures, or values.", Box: Box{0, 0, page.Width, page.Height}, Source: "tesseract"})
		for _, line := range lines {
			for _, token := range line.Tokens {
				if token.Confidence != nil && *token.Confidence < policy.MinScannedCritical && protected.MatchString(token.Text) {
					page.Issues = append(page.Issues, Issue{Severity: "warning", Reason: "Verify a low-confidence value or symbol against the source.", Box: token.Box, Selected: token.Text, Source: token.Source})
				} else if slashAnomaly(token.Text) {
					page.Issues = append(page.Issues, Issue{Severity: "warning", Reason: "Check an unusual slash against the scanned page.", Box: token.Box, Original: token.Text, Source: token.Source})
				}
			}
		}
		return nil
	}
	page.Classification = "hybrid"
	evidence.matches = matches
	for _, m := range evidence.matches {
		native := page.Lines[m.line].Tokens[m.token].Text
		if evidenceForChange(native, m.ocr, policy.MinCorrection) && !gluedToNeighbour(page.Lines[m.line], m.token, m.ocr.Text) {
			key, value := wordKey(native), wordKey(m.ocr.Text)
			if learned[key] == nil {
				learned[key] = make(map[string]int)
			}
			learned[key][value]++
		}
	}
	return nil
}

func needsOCR(page Page) bool {
	if len(page.Lines) == 0 {
		return true
	}
	for _, line := range page.Lines {
		for _, t := range line.Tokens {
			if slashAnomaly(t.Text) || strings.ContainsRune(t.Text, '�') || strings.IndexFunc(t.Text, unicode.IsControl) >= 0 {
				return true
			}
		}
	}
	return false
}

func slashAnomaly(text string) bool {
	plain := wordKey(text)
	if len(plain) < 3 || strings.Count(plain, "/") != 1 || !slashToken.MatchString(plain) {
		return false
	}
	switch plain {
	case "and/or", "is/are", "was/were", "he/she", "s/he", "his/her", "input/output", "w/o", "n/a", "yes/no":
		return false
	}
	left, right, _ := strings.Cut(plain, "/")
	return right != "" && (len(left) > 1 || len(right) > 1)
}

func wordKey(value string) string {
	return strings.ToLower(strings.Trim(ligatures.Replace(value), ".,;:?!<>()\"“”"))
}

func evidenceForChange(native string, ocr Token, threshold float64) bool {
	old, fresh := wordKey(native), wordKey(ocr.Text)
	if old == fresh || ocr.Confidence == nil || *ocr.Confidence < threshold || protected.MatchString(strings.Trim(native, "<>")) || protected.MatchString(strings.Trim(ocr.Text, "<>")) {
		return false
	}
	if slashAnomaly(native) && strings.ReplaceAll(old, "/", "ti") == fresh {
		return true
	}
	if len(old) < 4 || !lettersOnly(old) || !lettersOnly(fresh) {
		return false
	}
	return distance(old, fresh) <= 2
}

// gluedToNeighbour reports whether OCR read a word together with the word
// printed beside it, such as "A neural" read as "Aneural". That is an OCR
// spacing slip, not a correction of the PDF text.
func gluedToNeighbour(line Line, i int, ocr string) bool {
	fresh := wordKey(ocr)
	if i > 0 && fresh == wordKey(line.Tokens[i-1].Text+line.Tokens[i].Text) {
		return true
	}
	return i+1 < len(line.Tokens) && fresh == wordKey(line.Tokens[i].Text+line.Tokens[i+1].Text)
}

func lettersOnly(text string) bool {
	return text != "" && strings.IndexFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) < 0
}

func hasLearnedAnomaly(page Page, learned map[string]map[string]int) bool {
	for _, line := range page.Lines {
		for _, t := range line.Tokens {
			for _, count := range learned[wordKey(t.Text)] {
				if count >= 2 {
					return true
				}
			}
		}
	}
	return false
}

func reconcile(page *Page, evidence pageEvidence, learned map[string]map[string]int, threshold float64) {
	for _, m := range evidence.matches {
		t := &page.Lines[m.line].Tokens[m.token]
		if !evidenceForChange(t.Text, m.ocr, threshold) || gluedToNeighbour(page.Lines[m.line], m.token, m.ocr.Text) {
			continue
		}
		old, fresh := wordKey(t.Text), wordKey(m.ocr.Text)
		accepted := slashAnomaly(t.Text) && strings.ReplaceAll(old, "/", "ti") == fresh
		if scores := learned[old]; !accepted && scores[fresh] >= 2 && len(scores) == 1 {
			accepted = true
		}
		if !accepted {
			if wordDistanceIsReviewable(old, fresh) {
				page.Issues = append(page.Issues, Issue{Severity: "warning", Reason: "Aligned sources differ in a word.", Box: t.Box, Original: t.Text, Selected: m.ocr.Text, Source: m.ocr.Source})
			}
			continue
		}
		raw := t.Reading
		corrected := strings.Replace(t.Text, strings.Trim(t.Text, ".,;:?!<>()\"“”"), strings.Trim(m.ocr.Text, ".,;:?!<>()\"“”"), 1)
		t.Reading, t.Original = Reading{Text: corrected, Source: m.ocr.Source, Confidence: m.ocr.Confidence}, &raw
		page.Issues = append(page.Issues, Issue{Severity: "info", Reason: "Selected visually aligned OCR wording.", Box: t.Box, Original: raw.Text, Selected: t.Text, Source: m.ocr.Source})
	}
	for _, line := range page.Lines {
		if inVisual(line.Box, page.Visuals) {
			continue
		}
		for _, token := range line.Tokens {
			if strings.ContainsRune(token.Text, '�') || strings.IndexFunc(token.Text, unicode.IsControl) >= 0 {
				page.Issues = append(page.Issues, Issue{Severity: "critical", Reason: "A corrupt glyph remains unresolved. Compare this text with the original PDF.", Box: token.Box, Original: token.Text, Source: token.Source})
			}
		}
	}
}

func wordDistanceIsReviewable(a, b string) bool {
	return len(a) >= 4 && distance(a, b) <= 2
}

func (p Page) Text() string {
	var out strings.Builder
	for _, line := range p.Lines {
		if inVisual(line.Box, p.Visuals) {
			continue
		}
		for i, t := range line.Tokens {
			if i > 0 {
				out.WriteByte(' ')
			}
			out.WriteString(ligatures.Replace(t.Text))
		}
		out.WriteByte('\n')
	}
	return cleanPageBreaks(out.String())
}

func (d Document) TextPages() []string {
	text := make([]string, len(d.Pages))
	for i, p := range d.Pages {
		text[i] = p.Text()
	}
	return text
}

func distance(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i, c := range x {
		prev := row[0]
		row[0] = i + 1
		for j, d := range y {
			length := prev
			if c != d {
				length++
			}
			prev, row[j+1] = row[j+1], min(length, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(y)]
}

func hasInk(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			if dark(img, x, y) {
				return true
			}
		}
	}
	return false
}

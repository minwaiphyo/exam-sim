package extraction

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestReconcileProseAndPreserveCurrency(t *testing.T) {
	conf := 94.0
	makeToken := func(text, source string, x float64) Token {
		return Token{Reading: Reading{Text: text, Source: source, Confidence: &conf}, Box: Box{x, 10, x + 20, 20}}
	}
	a := []Line{{Box: Box{0, 10, 170, 20}, Tokens: []Token{
		makeToken("prepara/on", "native", 0), makeToken("tui/on", "native", 30), makeToken("$X", "native", 60), makeToken("and/or", "native", 90), makeToken("poroolio", "native", 120),
	}}}
	b := []Line{{Box: Box{0, 10, 170, 20}, Tokens: []Token{
		makeToken("preparation", "tesseract", 0), makeToken("tuition", "tesseract", 30), makeToken("SX", "tesseract", 60), makeToken("andtior", "tesseract", 90), makeToken("portfolio", "tesseract", 120),
	}}}
	page := Page{Number: 1, Lines: a}
	matches := matchTokens(a, b)
	reconcile(&page, pageEvidence{matches: matches}, map[string]map[string]int{"poroolio": {"portfolio": 3}}, DefaultConfidencePolicy().MinCorrection)
	if got, want := page.Text(), "preparation tuition $X and/or portfolio"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if len(page.Issues) != 3 {
		t.Fatalf("expected provenance for three corrections, got %+v", page.Issues)
	}
}

func TestReconcileIgnoresWordGluedToNeighbour(t *testing.T) {
	conf := 94.0
	token := func(text, source string, x float64) Token {
		return Token{Reading: Reading{Text: text, Source: source, Confidence: &conf}, Box: Box{x, 10, x + 20, 20}}
	}
	native := []Line{{Box: Box{0, 10, 80, 20}, Tokens: []Token{token("a.", "native", 0), token("A", "native", 25), token("neural", "native", 50)}}}
	ocr := []Line{{Box: Box{0, 10, 80, 20}, Tokens: []Token{token("a.", "tesseract", 0), token("Aneural", "tesseract", 50)}}}
	page := Page{Number: 1, Lines: native}
	reconcile(&page, pageEvidence{matches: matchTokens(native, ocr)}, map[string]map[string]int{"neural": {"aneural": 6}}, DefaultConfidencePolicy().MinCorrection)
	if got, want := page.Text(), "a. A neural"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSlashCorrectionDistinguishesProseAndFormula(t *testing.T) {
	confidence := 99.0
	for _, entry := range []struct {
		native, reading string
		want            bool
	}{{"ra/o", "ratio", true}, {"x/y", "xtiy", false}, {"and/or", "andtior", false}, {"1/2", "112", false}} {
		token := Token{Reading: Reading{Text: entry.reading, Confidence: &confidence}}
		if got := evidenceForChange(entry.native, token, DefaultConfidencePolicy().MinCorrection); got != entry.want {
			t.Errorf("candidate %q to %q got %v, want %v", entry.native, entry.reading, got, entry.want)
		}
	}
}

func TestMergeColumnOfChoiceLabels(t *testing.T) {
	box := func(x, y float64) Box { return Box{x, y, x + 7, y + 10} }
	line := func(text string, x, y float64) Line {
		return Line{Box: box(x, y), Tokens: []Token{{Reading: Reading{Text: text}, Box: box(x, y)}}}
	}
	page := Page{Lines: mergeChoiceLabels([]Line{line("a.", 10, 20), line("b.", 10, 40), line("One", 30, 20), line("Two", 30, 40)})}
	if page.Text() != "a. One\nb. Two" {
		t.Fatalf("unexpected choice order: %q", page.Text())
	}
}

func TestImageOnlyPageRequiresReviewEvenWithRecognizedText(t *testing.T) {
	page := Page{Width: 595, Height: 842}
	read := func(_ context.Context, _ Page, _ string) ([]Line, []comparison, error) {
		return []Line{{Tokens: []Token{{Reading: Reading{Text: "Recognized question"}}}}}, nil, nil
	}
	err := acquireOCR(context.Background(), read, "", &page, &pageEvidence{}, nil, DefaultConfidencePolicy(), true)
	if err != nil {
		t.Fatal(err)
	}
	if page.Classification != "scanned" || len(page.Issues) != 1 || page.Issues[0].Severity != "critical" {
		t.Fatalf("single-source image-only page should require review: %+v", page.Issues)
	}
}

func TestRuledTableGeometryAndReadingOrder(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 200, 280))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, y := range []int{80, 100, 120} {
		for x := 20; x <= 155; x++ {
			img.SetGray(x, y, color.Gray{})
		}
	}
	for _, x := range []int{20, 70, 155} {
		for y := 80; y <= 120; y++ {
			img.SetGray(x, y, color.Gray{})
		}
	}
	page := Page{Number: 1, Width: 200, Height: 280}
	page.Visuals = detectRuledTables(img, page)
	if len(page.Visuals) != 1 || page.Visuals[0].Kind != "table" {
		t.Fatalf("expected one table: %+v", page.Visuals)
	}
	for _, entry := range []struct {
		text string
		top  float64
	}{{"1. Above", 60}, {"Cell", 93}, {"Below", 135}} {
		box := Box{25, entry.top, 100, entry.top + 6}
		page.Lines = append(page.Lines, Line{Box: box, Tokens: []Token{{Box: box, Reading: Reading{Text: entry.text}}}})
	}
	doc := Document{Pages: []Page{page}}
	if got := doc.DraftPages()[0]; got != "1. Above\n"+RegionMarker+"1:0\nBelow" {
		t.Fatalf("wrong crop order: %q", got)
	}
}

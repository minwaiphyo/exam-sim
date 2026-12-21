package extraction

import (
	"image"
	"image/color"
	"testing"
)

func TestDetectFiguresIgnoresTextAndFindsDrawings(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 600, 800))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	fill := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				img.Set(x, y, color.Black)
			}
		}
	}
	// A line of "text" that Poppler reported.
	fill(50, 40, 500, 52)
	// A drawing: an outlined box with a diagonal stroke.
	fill(100, 200, 400, 204)
	fill(100, 396, 400, 400)
	fill(100, 200, 104, 400)
	fill(396, 200, 400, 400)
	for i := 0; i < 190; i++ {
		fill(105+i, 205+i, 108+i, 208+i)
	}
	// A thin rule across the page should not count.
	fill(40, 600, 560, 602)
	page := Page{Width: 600, Height: 800, Lines: []Line{{Box: Box{Left: 50, Top: 40, Right: 500, Bottom: 52}}}}
	figures := DetectFigures(img, page)
	if len(figures) != 1 {
		t.Fatalf("got %d figures: %+v", len(figures), figures)
	}
	box := figures[0].Box
	if box.Left > 100 || box.Top > 200 || box.Right < 399 || box.Bottom < 399 || box.Top < 150 {
		t.Fatalf("figure box %+v does not match the drawing", box)
	}
}

func TestLineTextMarksSubscriptsAndSuperscripts(t *testing.T) {
	word := func(text string, left, right, top, bottom float64) Token {
		return Token{Reading: Reading{Text: text}, Box: Box{Left: left, Top: top, Right: right, Bottom: bottom}}
	}
	// Taken from a PDF: "=|x" then a smaller, lower "a", then "−x", "b", "|".
	line := Line{Tokens: []Token{
		word("MD(a,b)", 263.2, 302.9, 187.9, 200.1),
		word("=|x", 306.0, 320.8, 187.9, 200.1),
		word("a", 320.8, 324.4, 193.8, 201.2),
		word("−x", 324.4, 336.4, 187.9, 200.1),
		word("b", 336.3, 340.0, 193.8, 201.2),
		word("|,", 340.0, 342.9, 187.9, 200.1),
		word("where", 388.6, 418.6, 187.9, 200.1),
	}}
	if got := line.Text(); got != "MD(a,b) =|x_{a}−x_{b}|, where" {
		t.Fatalf("got %q", got)
	}
	square := Line{Tokens: []Token{word("x", 10, 16, 100, 112), word("2", 16, 20, 97, 104), word("+", 22, 28, 100, 112)}}
	if got := square.Text(); got != "x^{2} +" {
		t.Fatalf("got %q", got)
	}
	plain := Line{Tokens: []Token{word("Pick", 10, 30, 100, 112), word("one.", 33, 50, 100, 112)}}
	if got := plain.Text(); got != "Pick one." {
		t.Fatalf("got %q", got)
	}
}

func TestLineTextKeepsSpacedSubscriptTogether(t *testing.T) {
	word := func(text string, left, right, top, bottom float64) Token {
		return Token{Reading: Reading{Text: text}, Box: Box{Left: left, Top: top, Right: right, Bottom: bottom}}
	}
	line := Line{Tokens: []Token{word("z", 10, 16, 100, 112), word("m", 16, 21, 105, 113), word("+1", 22.5, 28, 105, 113), word("is", 31, 38, 100, 112)}}
	if got := line.Text(); got != "z_{m +1} is" {
		t.Fatalf("got %q", got)
	}
}

func TestLineTextKeepsPunctuationOutsideSubscript(t *testing.T) {
	word := func(text string, left, right, top, bottom float64) Token {
		return Token{Reading: Reading{Text: text}, Box: Box{Left: left, Top: top, Right: right, Bottom: bottom}}
	}
	line := Line{Tokens: []Token{word("is", 2, 8, 100, 112), word("h", 10, 16, 100, 112), word("E.", 16, 22, 105, 113)}}
	if got := line.Text(); got != "is h_{E}." {
		t.Fatalf("got %q", got)
	}
}

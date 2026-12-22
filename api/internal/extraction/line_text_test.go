package extraction

import "testing"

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

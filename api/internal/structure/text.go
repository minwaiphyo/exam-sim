package structure

// This file handles the text of source lines: joining wrapped lines into
// paragraphs, spotting garbled equation fonts and tidying answers and marks.

import (
	"math"
	"strings"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

// paragraphs joins lines that the PDF wrapped only because the page ran out
// of width, so the text reflows on screen. A break is kept after a line that
// ends early or with a colon, before a list item, at a paragraph gap and
// across pages.
func (a *assembler) paragraphs(refs []lineRef) string {
	var out strings.Builder
	for i, r := range refs {
		text := a.lineText(r)
		if i == 0 {
			out.WriteString(text)
			continue
		}
		prev := refs[i-1]
		if gap, ok := a.sameRow(prev, r); ok {
			// Pieces of one printed line, such as text split around
			// underlined blanks: "[ 1 , 2 , 3 ]".
			if gap >= 0.6 {
				out.WriteString(" ")
			}
			out.WriteString(text)
		} else if a.wrapped(prev, r) && !listStart.MatchString(text) && !strings.HasSuffix(a.lineText(prev), ":") {
			out.WriteString(" " + text)
		} else {
			out.WriteString("\n" + text)
		}
	}
	return out.String()
}

// sameRow reports whether next is printed on the same row as prev, to its
// right, and the horizontal gap between them.
func (a *assembler) sameRow(prev, next lineRef) (float64, bool) {
	if prev.page != next.page {
		return 0, false
	}
	lines := a.doc.Pages[prev.page-1].Lines
	p, n := lines[prev.line-1].Box, lines[next.line-1].Box
	shared := min(p.Bottom, n.Bottom) - max(p.Top, n.Top)
	gap := n.Left - p.Right
	return gap, shared > min(p.Bottom-p.Top, n.Bottom-n.Top)*0.5 && gap > -1 && gap < 40
}

// wrapped reports whether next continues prev on the following line: prev
// reaches close to the right edge of the page's text, next starts at the left
// edge, and there is no paragraph gap between them.
func (a *assembler) wrapped(prev, next lineRef) bool {
	if prev.page != next.page {
		return false
	}
	page := a.doc.Pages[prev.page-1]
	p, n := page.Lines[prev.line-1].Box, page.Lines[next.line-1].Box
	left, right := page.Width, 0.0
	for _, l := range page.Lines {
		left, right = min(left, l.Box.Left), max(right, l.Box.Right)
	}
	height := p.Bottom - p.Top
	return right > left && p.Right >= right-(right-left)*0.15 && n.Top > p.Top && n.Top-p.Bottom < height*0.8 && math.Abs(n.Left-left) < height*2
}

// garbledText reports a line whose PDF text layer maps maths symbols to the
// wrong characters, as some equation fonts do: maths letters next to
// subscripts made only of punctuation, such as 𝑥_{#} for x with subscript 1.
func garbledText(text string) bool {
	if strings.ContainsRune(text, '\uFFFD') {
		return true
	}
	if !punctuationScript.MatchString(text) {
		return false
	}
	return hasMathsLetter(text)
}

// brokenMaths reports whether any line of the paper has garbled maths. The
// equation font is then unreliable everywhere: it can also drop symbols
// such as φ or turn a brace into "I" without leaving a trace.
func brokenMaths(doc *extraction.Document) bool {
	for _, page := range doc.Pages {
		for _, line := range page.Lines {
			if garbledText(strings.TrimSpace(line.Text())) {
				return true
			}
		}
	}
	return false
}

func hasMathsLetter(text string) bool {
	for _, r := range text {
		if (r >= 0x1D400 && r <= 0x1D7FF) || r == 'ℎ' {
			return true
		}
	}
	return false
}

// garbled reports whether a line's text is wrong. A short line of only
// punctuation next to a garbled line, such as the limits of a sum, is
// part of the same formula.
func (a *assembler) garbled(r lineRef) bool {
	suspect := func(text string) bool {
		return garbledText(text) || (a.brokenMaths && hasMathsLetter(text))
	}
	text := a.lineText(r)
	if suspect(text) {
		return true
	}
	lines := a.doc.Pages[r.page-1].Lines
	if punctuationOnly.MatchString(text) {
		for _, n := range []int{r.line - 2, r.line} {
			if n >= 0 && n < len(lines) && garbledText(a.lineText(lineRef{r.page, n + 1})) {
				return true
			}
		}
	}
	// A piece of a formula the PDF split off on the same row, such as the
	// "1," of a two-case definition, belongs to the same picture.
	box := lines[r.line-1].Box
	for i, other := range lines {
		o := other.Box
		shared := min(box.Bottom, o.Bottom) - max(box.Top, o.Top)
		if i != r.line-1 && shared > min(box.Bottom-box.Top, o.Bottom-o.Top)*0.5 && suspect(a.lineText(lineRef{r.page, i + 1})) {
			return true
		}
	}
	return false
}

// cleanAnswer joins answer lines and drops stray punctuation that the PDF
// printed as separate pieces, as in "6" followed by ".".
func cleanAnswer(text string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.Trim(line, ".,;:_ ") != "" {
			kept = append(kept, line)
		}
	}
	out := strings.Join(strings.Fields(strings.Join(kept, " ")), " ")
	if len(out) > 40 {
		// A worked answer keeps its lines.
		return strings.Join(kept, "\n")
	}
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(out), " ._"))
}

func cleanMarks(raw string) string {
	return marksNumber.FindString(raw)
}

func bulletOnly(line string) bool {
	return strings.Trim(line, "•·▪◦‣-–— \t") == "" && line != ""
}

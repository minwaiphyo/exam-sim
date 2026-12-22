package extraction

import (
	"math"
	"strings"
)

// Text returns a line's words joined by single spaces. A small word printed
// against the word before it and set lower or higher is written as a
// subscript x_{a} or superscript x^{2}; words that touch, which the PDF
// splits where the font changes, are joined without a space.
func (l Line) Text() string {
	normal := 0.0
	for _, t := range l.Tokens {
		normal = max(normal, t.Box.Bottom-t.Box.Top)
	}
	var out strings.Builder
	var base, script Box
	open, inside := "", ""
	closeScript := func() {
		if open != "" {
			// A full stop or comma after a subscript belongs to the sentence.
			body := strings.TrimRight(inside, ".,;:?!")
			if body == "" {
				body = inside
			}
			out.WriteString(open + body + "}" + inside[len(body):])
		}
		open, inside = "", ""
	}
	for i, t := range l.Tokens {
		word := strings.ReplaceAll(ligatures.Replace(t.Text), "\x00", "")
		if i == 0 {
			out.WriteString(word)
			base = t.Box
			continue
		}
		prev := l.Tokens[i-1].Box
		gap := t.Box.Left - prev.Right
		touching := gap < 0.6 && t.Box.Right > t.Box.Left
		height := t.Box.Bottom - t.Box.Top
		small := normal > 0 && height > 0 && height < normal*0.8
		middle := (t.Box.Top + t.Box.Bottom) / 2
		// A script with spaces inside it, such as z_{m +1}, carries on while
		// the words stay small and level with it.
		if open != "" && small && gap < normal*0.5 && math.Abs(middle-(script.Top+script.Bottom)/2) < height*0.25 {
			if !touching {
				inside += " "
			}
			inside += word
			script = t.Box
			continue
		}
		closeScript()
		baseMiddle, shift := (base.Top+base.Bottom)/2, (base.Bottom-base.Top)*0.1
		switch {
		case touching && small && base.Bottom > base.Top && middle > baseMiddle+shift:
			open = "_{"
		case touching && small && base.Bottom > base.Top && middle < baseMiddle-shift:
			open = "^{"
		}
		switch {
		case open != "":
			inside = word
			script = t.Box
		case touching:
			out.WriteString(word)
			base = t.Box
		default:
			out.WriteString(" " + word)
			base = t.Box
		}
	}
	closeScript()
	return out.String()
}

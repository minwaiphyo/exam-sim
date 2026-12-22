package extraction

import (
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"regexp"
	"strings"
)

func overlap(a0, a1, b0, b1 float64) float64 { return max(0, min(a1, b1)-max(a0, b0)) }

func matchTokens(native, ocr []Line) []comparison {
	var matches []comparison
	for li, line := range native {
		for ti, token := range line.Tokens {
			var best Token
			score := 0.0
			for _, candidate := range ocr {
				height := min(line.Box.Bottom-line.Box.Top, candidate.Box.Bottom-candidate.Box.Top)
				if height <= 0 || overlap(line.Box.Top, line.Box.Bottom, candidate.Box.Top, candidate.Box.Bottom)/height < .45 {
					continue
				}
				for j, word := range candidate.Tokens {
					width := token.Box.Right - token.Box.Left
					if width <= 0 {
						continue
					}
					strength := tokenMatch(token.Box, word.Box)
					if strength > score {
						best, score = word, strength
					}
					if j+1 < len(candidate.Tokens) {
						next := candidate.Tokens[j+1]
						if next.Box.Left-word.Box.Right > width*.3 {
							continue
						}
						joined := word
						joined.Box = union(word.Box, next.Box)
						joined.Text += next.Text
						if next.Confidence != nil && (joined.Confidence == nil || *next.Confidence < *joined.Confidence) {
							joined.Confidence = next.Confidence
						}
						if strength = tokenMatch(token.Box, joined.Box) - .05; strength > score {
							best, score = joined, strength
						}
					}
				}
			}
			if score >= .50 {
				matches = append(matches, comparison{li, ti, best})
			}
		}
	}
	return matches
}

func tokenMatch(a, b Box) float64 {
	width := max(a.Right, b.Right) - min(a.Left, b.Left)
	height := min(a.Bottom-a.Top, b.Bottom-b.Top)
	if width <= 0 || height <= 0 {
		return 0
	}
	return overlap(a.Left, a.Right, b.Left, b.Right) / width * overlap(a.Top, a.Bottom, b.Top, b.Bottom) / height
}

func inVisual(box Box, visuals []Visual) bool {
	for _, v := range visuals {
		height := box.Bottom - box.Top
		width := box.Right - box.Left
		if width > 0 && height > 0 && overlap(box.Left, box.Right, v.Box.Left, v.Box.Right)/width >= .8 && overlap(box.Top, box.Bottom, v.Box.Top, v.Box.Bottom)/height >= .7 {
			return true
		}
	}
	return false
}

func dark(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return (r+g+b)/3 < 28270
}

type rasterRule struct{ left, right, y int }

func detectRuledTables(img image.Image, page Page) []Visual {
	b := img.Bounds()
	var rules []rasterRule
	for y := b.Min.Y; y < b.Max.Y; y++ {
		start := -1
		for x := b.Min.X; x <= b.Max.X; x++ {
			if x < b.Max.X && dark(img, x, y) {
				if start < 0 {
					start = x
				}
				continue
			}
			if start >= 0 && x-start >= b.Dx()/6 {
				r := rasterRule{start, x - 1, y}
				if len(rules) == 0 || y-rules[len(rules)-1].y > 2 || abs(start-rules[len(rules)-1].left) > 3 {
					rules = append(rules, r)
				}
			}
			start = -1
		}
	}
	var visuals []Visual
	for i := 0; i < len(rules); i++ {
		first, last := rules[i], rules[i]
		hits := 1
		for j := i + 1; j < len(rules); j++ {
			r := rules[j]
			if r.y-last.y > b.Dy()/9 {
				break
			}
			if abs(r.left-first.left) > 4 || abs(r.right-first.right) > 4 {
				continue
			}
			if !verticalRule(img, first.left, last.y, r.y) || !verticalRule(img, first.right, last.y, r.y) {
				break
			}
			last = r
			hits++
		}
		if hits < 3 {
			continue
		}
		sx, sy := page.Width/float64(b.Dx()), page.Height/float64(b.Dy())
		box := Box{float64(first.left-b.Min.X-2) * sx, float64(first.y-b.Min.Y-2) * sy, float64(first.right-b.Min.X+3) * sx, float64(last.y-b.Min.Y+3) * sy}
		visuals = append(visuals, Visual{Kind: "table", Box: box})
		for i+1 < len(rules) && rules[i+1].y <= last.y {
			i++
		}
	}
	return visuals
}

func verticalRule(img image.Image, x, top, bottom int) bool {
	hits := 0
	for y := top; y <= bottom; y++ {
		if dark(img, x, y) || dark(img, x-1, y) || dark(img, x+1, y) {
			hits++
		}
	}
	return hits*10 >= (bottom-top+1)*8
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// CropScale is the number of image pixels per PDF point in a crop. The web
// app relies on it to show a crop at its printed size next to the text.
const CropScale = 3.0

// RenderCrop uses the same visible crop box as extraction.
func RenderCrop(ctx context.Context, output io.Writer, path string, page int, width, height float64, box Box) error {
	if width <= 0 || height <= 0 || box.Left < 0 || box.Top < 0 || box.Right > width || box.Bottom > height || box.Right <= box.Left || box.Bottom <= box.Top {
		return errors.New("invalid PDF crop")
	}
	temp, err := os.MkdirTemp("", "examsim-crop-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	img, err := render(ctx, Commands{}, path, tempImage(temp, page), page, min(4800, int(math.Ceil(max(width, height)*CropScale))))
	if err != nil {
		return err
	}
	bounds := img.Bounds()
	sx, sy := float64(bounds.Dx())/width, float64(bounds.Dy())/height
	rect := image.Rect(bounds.Min.X+int(math.Floor(box.Left*sx)), bounds.Min.Y+int(math.Floor(box.Top*sy)), bounds.Min.X+int(math.Ceil(box.Right*sx)), bounds.Min.Y+int(math.Ceil(box.Bottom*sy))).Intersect(bounds)
	cropped, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || rect.Empty() {
		return errors.New("empty PDF crop")
	}
	return png.Encode(output, cropped.SubImage(rect))
}

var loneChoice = regexp.MustCompile(`^(?:[A-Fa-f][.)]|\([A-Fa-f]\))$`)

func mergeChoiceLabels(lines []Line) []Line {
	remove := make(map[int]bool)
	for i, line := range lines {
		if len(line.Tokens) != 1 || !loneChoice.MatchString(line.Tokens[0].Text) {
			continue
		}
		candidate := -1
		gap := 40.0
		for j, other := range lines {
			if i == j || other.Box.Left < line.Box.Right || math.Abs(other.Box.Top-line.Box.Top) > 2.5 {
				continue
			}
			if len(other.Tokens) == 1 && loneChoice.MatchString(other.Tokens[0].Text) {
				continue
			}
			if diff := other.Box.Left - line.Box.Right; diff < gap {
				gap = diff
				candidate = j
			}
		}
		if candidate < 0 {
			continue
		}
		target := &lines[candidate]
		target.Tokens = append(append([]Token(nil), line.Tokens...), target.Tokens...)
		target.Box = union(line.Box, target.Box)
		remove[i] = true
	}
	merged := make([]Line, 0, len(lines)-len(remove))
	for i, line := range lines {
		if !remove[i] {
			merged = append(merged, line)
		}
	}
	return merged
}

var wrappedHyphen = regexp.MustCompile(`([A-Za-z])-\n([a-z])`)

func cleanPageBreaks(value string) string {
	return strings.TrimSpace(wrappedHyphen.ReplaceAllString(value, "${1}-${2}"))
}

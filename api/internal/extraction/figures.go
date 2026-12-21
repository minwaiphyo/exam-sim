package extraction

import (
	"bytes"
	"context"
	"encoding/xml"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RenderPage rasterises one page with the same crop box used for text
// extraction. pixels is the length of the longer image edge.
func RenderPage(ctx context.Context, runner Runner, path string, page, pixels int) (image.Image, error) {
	if runner == nil {
		runner = Commands{}
	}
	dir, err := os.MkdirTemp("", "examsim-page-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	return render(ctx, runner, path, tempImage(dir, page), page, pixels)
}

// EmbeddedImages lists the pictures embedded in each page, such as formulas,
// plots or photos pasted into the paper, as figure regions in PDF points.
// Their positions come from the PDF itself, so even a small formula that
// sits close to others gets its own region. Whole-page images (scans) and
// specks are left out.
func EmbeddedImages(ctx context.Context, runner Runner, path string, pages []Page) (map[int][]Visual, error) {
	if runner == nil {
		runner = Commands{}
	}
	dir, err := os.MkdirTemp("", "examsim-images-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	// pdftohtml writes the image files next to its input, so give it a link
	// inside a temporary folder rather than the stored upload.
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	input := filepath.Join(dir, "paper.pdf")
	if err := os.Symlink(absolute, input); err != nil {
		return nil, err
	}
	raw, err := runner.Run(ctx, "pdftohtml", "-xml", "-stdout", "-q", input)
	if err != nil {
		return nil, err
	}
	size := map[int]Page{}
	for _, p := range pages {
		size[p.Number] = p
	}
	out := map[int][]Visual{}
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	decoder.Strict = false
	var number int
	var scaleX, scaleY float64
	attr := func(e xml.StartElement, name string) float64 {
		for _, a := range e.Attr {
			if a.Name.Local == name {
				v, _ := strconv.ParseFloat(a.Value, 64)
				return v
			}
		}
		return 0
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		e, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch e.Name.Local {
		case "page":
			number = int(attr(e, "number"))
			scaleX, scaleY = 0, 0
			if p, ok := size[number]; ok && attr(e, "width") > 0 && attr(e, "height") > 0 {
				scaleX, scaleY = p.Width/attr(e, "width"), p.Height/attr(e, "height")
			}
		case "image":
			if scaleX == 0 {
				continue
			}
			p := size[number]
			box := Box{
				Left: max(0, attr(e, "left")*scaleX), Top: max(0, attr(e, "top")*scaleY),
				Right: min(p.Width, (attr(e, "left")+attr(e, "width"))*scaleX), Bottom: min(p.Height, (attr(e, "top")+attr(e, "height"))*scaleY),
			}
			w, h := box.Right-box.Left, box.Bottom-box.Top
			if w < 8 || h < 8 || w*h > p.Width*p.Height*.85 || coveredByVisual(box, p.Visuals) {
				continue
			}
			out[number] = append(out[number], Visual{Kind: "figure", Box: box})
		}
	}
	for n, visuals := range out {
		out[n] = mergeTouching(visuals)
	}
	return out, nil
}

// mergeTouching joins images that touch or overlap, as when one picture is
// stored in strips.
func mergeTouching(visuals []Visual) []Visual {
	boxes := make([]Box, len(visuals))
	for i, v := range visuals {
		boxes[i] = v.Box
	}
	boxes = mergeNearby(boxes, 1)
	out := make([]Visual, len(boxes))
	for i, b := range boxes {
		out[i] = Visual{Kind: "figure", Box: b}
	}
	return out
}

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

// DetectFigures finds drawings, embedded pictures and other non-text ink.
// It masks every extracted text line, groups the remaining ink and keeps
// regions big enough to carry meaning: circuits, graphs, trees, photos,
// chemical structures or pictures of tables. Ruled tables already in
// page.Visuals are not reported again.
func DetectFigures(img image.Image, page Page) []Visual {
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()
	if width == 0 || height == 0 || page.Width <= 0 || page.Height <= 0 {
		return nil
	}
	const cell = 4
	gw, gh := (width+cell-1)/cell, (height+cell-1)/cell
	ink := make([]bool, gw*gh)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if inked(img.At(b.Min.X+x, b.Min.Y+y)) {
				ink[(y/cell)*gw+x/cell] = true
			}
		}
	}
	sx, sy := float64(width)/page.Width, float64(height)/page.Height
	for _, line := range page.Lines {
		left, top := int((line.Box.Left*sx-1)/cell), int((line.Box.Top*sy-1)/cell)
		right, bottom := int((line.Box.Right*sx+1)/cell), int((line.Box.Bottom*sy+1)/cell)
		for gy := max(top, 0); gy <= min(bottom, gh-1); gy++ {
			for gx := max(left, 0); gx <= min(right, gw-1); gx++ {
				ink[gy*gw+gx] = false
			}
		}
	}
	// Pictures already found, such as embedded images and ruled tables, are
	// not reported again.
	for _, v := range page.Visuals {
		left, top := int(v.Box.Left*sx/cell), int(v.Box.Top*sy/cell)
		right, bottom := int(v.Box.Right*sx/cell), int(v.Box.Bottom*sy/cell)
		for gy := max(top, 0); gy <= min(bottom, gh-1); gy++ {
			for gx := max(left, 0); gx <= min(right, gw-1); gx++ {
				ink[gy*gw+gx] = false
			}
		}
	}
	// Join strokes that belong to one drawing before grouping.
	const reach = 3
	joined := make([]bool, len(ink))
	for gy := 0; gy < gh; gy++ {
		for gx := 0; gx < gw; gx++ {
			if !ink[gy*gw+gx] {
				continue
			}
			for dy := -reach; dy <= reach; dy++ {
				for dx := -reach; dx <= reach; dx++ {
					x, y := gx+dx, gy+dy
					if x >= 0 && y >= 0 && x < gw && y < gh {
						joined[y*gw+x] = true
					}
				}
			}
		}
	}
	seen := make([]bool, len(joined))
	var boxes []Box
	for start := range joined {
		if !joined[start] || seen[start] {
			continue
		}
		left, top, right, bottom := gw, gh, -1, -1
		inkCells := 0
		stack := []int{start}
		seen[start] = true
		for len(stack) > 0 {
			at := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			gx, gy := at%gw, at/gw
			if ink[at] {
				inkCells++
				left, top, right, bottom = min(left, gx), min(top, gy), max(right, gx), max(bottom, gy)
			}
			for _, next := range [4]int{at - 1, at + 1, at - gw, at + gw} {
				if next < 0 || next >= len(joined) || seen[next] || !joined[next] {
					continue
				}
				if (next == at-1 && gx == 0) || (next == at+1 && gx == gw-1) {
					continue
				}
				seen[next] = true
				stack = append(stack, next)
			}
		}
		if right < 0 {
			continue
		}
		box := Box{float64(left*cell) / sx, float64(top*cell) / sy, float64((right+1)*cell) / sx, float64((bottom+1)*cell) / sy}
		w, h := box.Right-box.Left, box.Bottom-box.Top
		if inkCells < 25 || w < page.Width*.05 || h < page.Height*.03 || w*h > page.Width*page.Height*.85 {
			continue
		}
		boxes = append(boxes, box)
	}
	boxes = mergeNearby(boxes, min(page.Width, page.Height)*.015)
	var figures []Visual
	for _, box := range boxes {
		if coveredByVisual(box, page.Visuals) {
			continue
		}
		pad := min(page.Width, page.Height) * .006
		box = Box{max(0, box.Left-pad), max(0, box.Top-pad), min(page.Width, box.Right+pad), min(page.Height, box.Bottom+pad)}
		figures = append(figures, Visual{Kind: "figure", Box: ClearOfText(box, page.Lines)})
	}
	return figures
}

// ClearOfText pulls the edges of a figure box back from text lines that sit
// outside it, so a crop does not show the bottom of the sentence above it
// or the top of the one below. Labels inside the drawing are left alone.
func ClearOfText(box Box, lines []Line) Box {
	const gap = 0.5
	for _, line := range lines {
		l := line.Box
		if overlap(l.Left, l.Right, box.Left, box.Right) <= 0 || overlap(l.Top, l.Bottom, box.Top, box.Bottom) <= 0 {
			continue
		}
		middle, height := (l.Top+l.Bottom)/2, l.Bottom-l.Top
		// Only a thin overlap is trimmed. A drawing that reaches well into
		// the line, such as a table header set against the sentence above,
		// keeps its edge.
		switch {
		case middle < box.Top && l.Bottom-box.Top <= height*0.4:
			box.Top = min(l.Bottom+gap, box.Bottom)
		case middle > box.Bottom && box.Bottom-l.Top <= height*0.4:
			box.Bottom = max(l.Top-gap, box.Top)
		}
	}
	return box
}

func inked(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	r, g, b = r>>8, g>>8, b>>8
	lum := (299*r + 587*g + 114*b) / 1000
	spread := max(r, g, b) - min(r, g, b)
	return lum < 200 || (spread > 60 && lum < 240)
}

func mergeNearby(boxes []Box, gap float64) []Box {
	for merged := true; merged; {
		merged = false
		for i := 0; i < len(boxes) && !merged; i++ {
			for j := i + 1; j < len(boxes); j++ {
				a, b := boxes[i], boxes[j]
				if a.Left-gap <= b.Right && b.Left-gap <= a.Right && a.Top-gap <= b.Bottom && b.Top-gap <= a.Bottom {
					boxes[i] = union(a, b)
					boxes = append(boxes[:j], boxes[j+1:]...)
					merged = true
					break
				}
			}
		}
	}
	return boxes
}

func coveredByVisual(box Box, visuals []Visual) bool {
	area := (box.Right - box.Left) * (box.Bottom - box.Top)
	for _, v := range visuals {
		shared := overlap(box.Left, box.Right, v.Box.Left, v.Box.Right) * overlap(box.Top, box.Bottom, v.Box.Top, v.Box.Bottom)
		if area > 0 && shared/area > .5 {
			return true
		}
	}
	return false
}

// InRegion reports whether most of a line lies inside a box.
func InRegion(line Box, region Box) bool {
	return inVisual(line, []Visual{{Box: region}})
}

// AnnotatedJPEG outlines each region so a model can match region ids in the
// text listing to the picture.
func AnnotatedJPEG(img image.Image, page Page, regions []Visual) ([]byte, error) {
	b := img.Bounds()
	canvas := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(canvas, canvas.Bounds(), img, b.Min, draw.Src)
	sx, sy := float64(b.Dx())/page.Width, float64(b.Dy())/page.Height
	red := color.RGBA{220, 30, 30, 255}
	for _, r := range regions {
		x0, y0, x1, y1 := int(r.Box.Left*sx), int(r.Box.Top*sy), int(r.Box.Right*sx), int(r.Box.Bottom*sy)
		for t := 0; t < 3; t++ {
			for x := x0; x <= x1; x++ {
				canvas.Set(x, y0+t, red)
				canvas.Set(x, y1-t, red)
			}
			for y := y0; y <= y1; y++ {
				canvas.Set(x0+t, y, red)
				canvas.Set(x1-t, y, red)
			}
		}
	}
	var out bytes.Buffer
	err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 82})
	return out.Bytes(), err
}

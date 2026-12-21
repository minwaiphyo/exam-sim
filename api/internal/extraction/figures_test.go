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

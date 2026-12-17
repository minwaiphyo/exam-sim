package extraction

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Runner hands adapters a bounded, cancellable command interface.
type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type Commands struct{}

func (Commands) Run(ctx context.Context, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "OMP_THREAD_LIMIT=2")
	var stdout bytes.Buffer
	cmd.Stdout = &cappedOutput{buffer: &stdout, remaining: 32 << 20}
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w", program, err)
	}
	return stdout.Bytes(), nil
}

type cappedOutput struct {
	buffer    *bytes.Buffer
	remaining int
}

func (w *cappedOutput) Write(data []byte) (int, error) {
	if len(data) > w.remaining {
		return 0, errors.New("extraction output exceeded its size limit")
	}
	w.remaining -= len(data)
	return w.buffer.Write(data)
}

type nativeWord struct {
	Text string  `xml:",chardata"`
	XMin float64 `xml:"xMin,attr"`
	YMin float64 `xml:"yMin,attr"`
	XMax float64 `xml:"xMax,attr"`
	YMax float64 `xml:"yMax,attr"`
}

type nativePage struct {
	Width  float64 `xml:"width,attr"`
	Height float64 `xml:"height,attr"`
	Flows  []struct {
		Blocks []struct {
			Lines []struct {
				Words []nativeWord `xml:"word"`
			} `xml:"line"`
		} `xml:"block"`
	} `xml:"flow"`
}

func ReadNative(ctx context.Context, runner Runner, path string, expected int) ([]Page, error) {
	data, err := runner.Run(ctx, "pdftotext", "-bbox-layout", "-cropbox", "-enc", "UTF-8", path, "-")
	if err != nil {
		return nil, err
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var pages []Page
	for {
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read native PDF geometry: %w", err)
		}
		tag, ok := tok.(xml.StartElement)
		if !ok || tag.Name.Local != "page" {
			continue
		}
		var raw nativePage
		if err := decoder.DecodeElement(&raw, &tag); err != nil {
			return nil, err
		}
		if raw.Width <= 0 || raw.Height <= 0 {
			return nil, errors.New("PDF page had an invalid size")
		}
		page := Page{Number: len(pages) + 1, Width: raw.Width, Height: raw.Height}
		for _, flow := range raw.Flows {
			for _, block := range flow.Blocks {
				for _, sourceLine := range block.Lines {
					var line Line
					for _, word := range sourceLine.Words {
						box := Box{word.XMin, word.YMin, word.XMax, word.YMax}
						line.Tokens = append(line.Tokens, Token{Reading: Reading{Text: word.Text, Source: "native"}, Box: box})
						line.Box = union(line.Box, box)
					}
					if len(line.Tokens) != 0 {
						page.Lines = append(page.Lines, line)
					}
				}
			}
		}
		page.Lines = mergeChoiceLabels(page.Lines)
		pages = append(pages, page)
	}
	if len(pages) != expected {
		return nil, fmt.Errorf("native extraction returned %d of %d pages", len(pages), expected)
	}
	return pages, nil
}

func render(ctx context.Context, runner Runner, path, prefix string, page, pixels int) (image.Image, error) {
	number := strconv.Itoa(page)
	_, err := runner.Run(ctx, "pdftoppm", "-f", number, "-l", number, "-cropbox", "-scale-to", strconv.Itoa(pixels), "-singlefile", "-png", path, prefix)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(prefix + ".png")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	return img, err
}

func readOCR(ctx context.Context, runner Runner, page Page, png string, width, height int) ([]Line, error) {
	data, err := runner.Run(ctx, "tesseract", png, "stdout", "-l", "eng", "tsv")
	if err != nil {
		return nil, err
	}
	return decodeTSV(string(data), page.Width/float64(width), page.Height/float64(height))
}

func decodeTSV(data string, sx, sy float64) ([]Line, error) {
	var lines []Line
	current := ""
	for row := range strings.SplitSeq(data, "\n") {
		cells := strings.SplitN(strings.TrimRight(row, "\r"), "\t", 12)
		if len(cells) != 12 || cells[0] != "5" || strings.TrimSpace(cells[11]) == "" {
			continue
		}
		key := strings.Join(cells[1:5], ":")
		if current != key {
			lines = append(lines, Line{})
			current = key
		}
		var v [5]float64
		for i := range v {
			n, err := strconv.ParseFloat(cells[6+i], 64)
			if err != nil {
				return nil, fmt.Errorf("invalid OCR geometry: %w", err)
			}
			v[i] = n
		}
		box := Box{v[0] * sx, v[1] * sy, (v[0] + v[2]) * sx, (v[1] + v[3]) * sy}
		confidence := v[4]
		last := &lines[len(lines)-1]
		last.Tokens = append(last.Tokens, Token{Reading: Reading{Text: cells[11], Source: "tesseract", Confidence: &confidence}, Box: box})
		last.Box = union(last.Box, box)
	}
	return lines, nil
}

func union(a, b Box) Box {
	if a == (Box{}) {
		return b
	}
	return Box{min(a.Left, b.Left), min(a.Top, b.Top), max(a.Right, b.Right), max(a.Bottom, b.Bottom)}
}

func tempImage(dir string, page int) string {
	return filepath.Join(dir, strconv.Itoa(page))
}

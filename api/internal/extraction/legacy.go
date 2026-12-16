package extraction

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ReadLegacyText reproduces the default importer's page-level OCR fallback.
func ReadLegacyText(ctx context.Context, runner Runner, path string, count int, progress func() error) ([]string, error) {
	text, err := runner.Run(ctx, "pdftotext", "-layout", "-enc", "UTF-8", path, "-")
	if err != nil {
		return nil, fmt.Errorf("extract PDF text: %w", err)
	}
	raw := strings.Split(string(text), "\f")
	pages := make([]string, count)
	temp, err := os.MkdirTemp("", "examsim-ocr-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	prefix := filepath.Join(temp, "page")
	for i := range pages {
		if i < len(raw) {
			pages[i] = strings.TrimSpace(raw[i])
		}
		if pages[i] == "" {
			number := strconv.Itoa(i + 1)
			if _, err = runner.Run(ctx, "pdftoppm", "-f", number, "-l", number, "-scale-to", "1800", "-singlefile", "-png", path, prefix); err != nil {
				return nil, err
			}
			result, ocrErr := runner.Run(ctx, "tesseract", prefix+".png", "stdout")
			if ocrErr != nil {
				return nil, ocrErr
			}
			pages[i] = string(result)
		}
		if progress != nil {
			if err = progress(); err != nil {
				return nil, err
			}
		}
	}
	return pages, nil
}

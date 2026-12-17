package main

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
)

var pdfPages = regexp.MustCompile("(?m)^Pages:[ \\t]+([0-9]+)")

func inspectPDF(ctx context.Context, path string) (int32, error) {
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		return 0, apiProblem{503, "pdf_tools_unavailable", "PDF processing tools are unavailable."}
	}
	cmd := exec.CommandContext(ctx, "pdfinfo", path)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.Output()
	matches := pdfPages.FindStringSubmatch(string(output))
	if err != nil || len(matches) < 2 {
		return 0, apiProblem{400, "invalid_pdf", "Choose a readable PDF without password protection."}
	}
	pages, err := strconv.Atoi(matches[1])
	if err != nil || pages < 1 || pages > 80 {
		return 0, apiProblem{400, "invalid_pdf_pages", "Choose a PDF with 1 to 80 pages."}
	}
	return int32(pages), nil
}

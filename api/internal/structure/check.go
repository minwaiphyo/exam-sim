package structure

// This file checks a model submission before any of it is used: every id
// must exist and almost every line must be placed.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

type lineRef struct{ page, line int }

var lineID = regexp.MustCompile(`^\s*(\d+)\s*:\s*(\d+)\s*$`)

var regionID = regexp.MustCompile(`^\s*(\d+)\s*:\s*[Rr](\d+)\s*$`)

func parseLine(id string) (lineRef, bool) {
	m := lineID.FindStringSubmatch(id)
	if m == nil {
		return lineRef{}, false
	}
	page, _ := strconv.Atoi(m[1])
	line, _ := strconv.Atoi(m[2])
	return lineRef{page, line}, true
}

func parseRegion(id string) (int, int, bool) {
	m := regionID.FindStringSubmatch(id)
	if m == nil {
		return 0, 0, false
	}
	page, _ := strconv.Atoi(m[1])
	index, _ := strconv.Atoi(m[2])
	return page, index - 1, true
}

// expand lists the lines of an inclusive range, possibly across pages.
func expand(doc *extraction.Document, from, to string) ([]lineRef, error) {
	a, okA := parseLine(from)
	b, okB := parseLine(to)
	if !okA || !okB {
		return nil, fmt.Errorf("line range %q-%q is not in page:line form", from, to)
	}
	valid := func(r lineRef) bool {
		return r.page >= 1 && r.page <= len(doc.Pages) && r.line >= 1 && r.line <= len(doc.Pages[r.page-1].Lines)
	}
	if !valid(a) || !valid(b) {
		return nil, fmt.Errorf("line range %s-%s names a line that does not exist", from, to)
	}
	if b.page < a.page || (a.page == b.page && b.line < a.line) {
		return nil, fmt.Errorf("line range %s-%s runs backwards", from, to)
	}
	var out []lineRef
	for at := a; ; {
		out = append(out, at)
		if at == b {
			return out, nil
		}
		if at.line < len(doc.Pages[at.page-1].Lines) {
			at.line++
		} else {
			at = lineRef{at.page + 1, 1}
		}
	}
}

func before(a, b lineRef) bool { return a.page < b.page || (a.page == b.page && a.line < b.line) }

// checkChunk finds problems that make a submission unusable.
func checkChunk(doc *extraction.Document, pages []int, out rawStructure) []string {
	inChunk := make(map[int]bool)
	for _, n := range pages {
		inChunk[n] = true
	}
	if next := pages[len(pages)-1] + 1; next <= len(doc.Pages) {
		inChunk[next] = true
	}
	var problems []string
	used := make(map[lineRef]bool)
	checkRange := func(from, to, where string) {
		refs, err := expand(doc, from, to)
		if err != nil {
			problems = append(problems, where+": "+err.Error())
			return
		}
		for _, r := range refs {
			if !inChunk[r.page] {
				problems = append(problems, fmt.Sprintf("%s: line %d:%d is not on the pages you were shown", where, r.page, r.line))
				return
			}
			used[r] = true
		}
	}
	checkRegion := func(id, where string) {
		page, index, ok := parseRegion(id)
		if !ok || !inChunk[page] || index < 0 || index >= len(doc.Pages[page-1].Visuals) {
			problems = append(problems, fmt.Sprintf("%s: region %q does not exist", where, id))
			return
		}
		for i, line := range doc.Pages[page-1].Lines {
			if extraction.InRegion(line.Box, doc.Pages[page-1].Visuals[index].Box) {
				used[lineRef{page, i + 1}] = true
			}
		}
	}
	checkBlocks := func(blocks []rawBlock, where string) {
		for _, b := range blocks {
			switch b.Kind {
			case "region":
				checkRegion(b.Region, where)
			case "text", "lines_as_image":
				checkRange(b.From, b.To, where)
			default:
				problems = append(problems, fmt.Sprintf("%s: unknown block kind %q", where, b.Kind))
			}
		}
	}
	for i, q := range out.Questions {
		where := fmt.Sprintf("question %q", q.Number)
		if q.Number == "" && !q.ContinuesPrevious {
			problems = append(problems, fmt.Sprintf("question at position %d has no number", i+1))
		}
		if q.ContinuesPrevious && i > 0 {
			problems = append(problems, where+": only the first item may continue an earlier page")
		}
		checkBlocks(q.Stem, where+" stem")
		checkBlocks(q.Answer, where+" answer")
		checkBlocks(q.Explanation, where+" explanation")
		for _, c := range q.Choices {
			checkRange(c.From, c.To, where+" choice "+c.Label)
			if c.Region != "" {
				checkRegion(c.Region, where+" choice "+c.Label)
			}
		}
		if len(q.Stem) == 0 && len(q.Choices) == 0 && !q.ContinuesPrevious {
			problems = append(problems, where+" has no stem")
		}
	}
	for _, c := range out.Contexts {
		checkBlocks(c.Blocks, "context "+c.Key)
	}
	for _, k := range out.AnswerKeys {
		where := fmt.Sprintf("answer key %q", k.Number)
		if strings.TrimSpace(k.Number) == "" {
			problems = append(problems, "an answer key has no question number")
		}
		checkBlocks(k.Answer, where+" answer")
		checkBlocks(k.Explanation, where+" explanation")
	}
	for _, r := range out.Ignored {
		checkRange(r.From, r.To, "ignored")
	}
	for _, r := range out.Earlier {
		checkRange(r.From, r.To, "earlier")
	}
	for _, id := range out.IgnoredRegions {
		checkRegion(id, "ignored regions")
	}
	total, missing := 0, 0
	for _, n := range pages {
		for i := range doc.Pages[n-1].Lines {
			total++
			if !used[lineRef{n, i + 1}] {
				missing++
			}
		}
	}
	if total > 0 && missing*4 > total {
		problems = append(problems, fmt.Sprintf("%d of %d lines were not assigned anywhere; assign every line or put it in ignored", missing, total))
	}
	return problems
}

package structure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

const Version = "llm-structure-v1"

// Block is one piece of a question as stored. Crops point at
// doc.Pages[Page-1].Visuals[Region].
type Block struct {
	Kind   string // text, table, figure or math
	Text   string // source text; for math crops, the text behind the picture
	Page   int
	Region int
	top    float64
}

type Choice struct {
	Label   string
	Text    string
	Correct *bool
	// Blocks holds the option's picture when it has one. When the picture
	// is printed between the option's lines, Blocks also holds the text
	// around it, in printed order.
	Blocks []Block
}

type Question struct {
	Number            string
	Topic             string
	MultiSelect       bool
	Blocks            []Block
	Choices           []Choice
	ModelAnswer       string
	Explanation       string
	ExplanationBlocks []Block
	Marks             string
	FirstPage         int
	LastPage          int
	// start is the first source line of the question's own text.
	start lineRef
}

type Issue struct {
	Page     int
	Severity string
	Reason   string
}

type Result struct {
	Questions []Question
	Issues    []Issue
	Usage     Usage
	Calls     int
	Model     string
	Retries   int
	Escalated int
}

// Pipeline sends pages to a model in batches and checks every answer before
// using it. A batch that fails its checks is retried with the problems
// listed, then sent to the fallback model.
type Pipeline struct {
	Model        Model
	Fallback     Model
	PagesPerCall int
	Parallel     int
	ImagePixels  int
	Runner       extraction.Runner
	// Log, when set, receives one line per model call.
	Log func(format string, args ...any)
}

func (p Pipeline) defaults() Pipeline {
	if p.PagesPerCall <= 0 {
		p.PagesPerCall = 6
	}
	if p.Parallel <= 0 {
		p.Parallel = 3
	}
	if p.ImagePixels <= 0 {
		p.ImagePixels = 1200
	}
	if p.Runner == nil {
		p.Runner = extraction.Commands{}
	}
	return p
}

// Run structures the document. It appends detected figures and line crops
// to doc's page visuals, which the returned blocks refer to.
func (p Pipeline) Run(ctx context.Context, pdfPath string, doc *extraction.Document, sessionID string) (Result, error) {
	p = p.defaults()
	if p.Model == nil {
		return Result{}, errors.New("no model configured")
	}
	images, err := p.renderPages(ctx, pdfPath, doc)
	if err != nil {
		return Result{}, err
	}
	embedded, err := extraction.EmbeddedImages(ctx, p.Runner, pdfPath, doc.Pages)
	if err != nil && p.Log != nil {
		// Drawings are still found from the page images.
		p.Log("embedded image positions unavailable: %v", err)
	}
	for i := range doc.Pages {
		page := &doc.Pages[i]
		page.Visuals = append(page.Visuals, embedded[page.Number]...)
		page.Visuals = append(page.Visuals, extraction.DetectFigures(images[i], *page)...)
	}
	var chunks [][]int
	for start := 1; start <= len(doc.Pages); start += p.PagesPerCall {
		var pages []int
		for n := start; n < start+p.PagesPerCall && n <= len(doc.Pages); n++ {
			pages = append(pages, n)
		}
		chunks = append(chunks, pages)
	}
	outputs := make([]rawStructure, len(chunks))
	result := Result{Model: p.Model.Name()}
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, p.Parallel)
	var wg sync.WaitGroup
	for i, pages := range chunks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out, stats, err := p.structureChunk(ctx, doc, images, pages, sessionID)
			mu.Lock()
			defer mu.Unlock()
			result.Usage.Add(stats.Usage)
			result.Calls += stats.Calls
			result.Retries += stats.Retries
			result.Escalated += stats.Escalated
			if err != nil && firstErr == nil {
				firstErr = fmt.Errorf("pages %d-%d: %w", pages[0], pages[len(pages)-1], err)
			}
			outputs[i] = out
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return result, firstErr
	}
	a := newAssembler(doc)
	for i, out := range outputs {
		a.add(out, chunks[i][0])
	}
	a.finish()
	result.Questions, result.Issues = a.questions, a.issues
	return result, nil
}

func (p Pipeline) renderPages(ctx context.Context, path string, doc *extraction.Document) ([]image.Image, error) {
	images := make([]image.Image, len(doc.Pages))
	errs := make([]error, len(doc.Pages))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range doc.Pages {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			images[i], errs[i] = extraction.RenderPage(ctx, p.Runner, path, doc.Pages[i].Number, p.ImagePixels)
		}()
	}
	wg.Wait()
	return images, errors.Join(errs...)
}

type chunkStats struct {
	Usage                     Usage
	Calls, Retries, Escalated int
}

func (p Pipeline) structureChunk(ctx context.Context, doc *extraction.Document, images []image.Image, pages []int, sessionID string) (rawStructure, chunkStats, error) {
	var stats chunkStats
	parts, err := pageParts(doc, images, pages)
	if err != nil {
		return rawStructure{}, stats, err
	}
	attempts := []Model{p.Model, p.Model}
	if p.Fallback != nil {
		attempts = append(attempts, p.Fallback)
	}
	var feedback string
	var lastErr error
	for n, model := range attempts {
		req := Request{System: systemPrompt, Tool: structureTool(), SessionID: sessionID, Parts: append([]Part{}, parts...)}
		req.Parts = append(req.Parts, Part{Text: batchInstruction(pages, len(doc.Pages))})
		if feedback != "" {
			req.Parts = append(req.Parts, Part{Text: feedback})
		}
		if n > 0 {
			stats.Retries++
			if model != p.Model {
				stats.Escalated++
			}
		}
		reply, err := model.Call(ctx, req)
		stats.Calls++
		stats.Usage.Add(reply.Usage)
		if p.Log != nil {
			p.Log("pages %d-%d attempt %d %s: in %d (cache read %d, write %d) out %d, $%.4f, err=%v",
				pages[0], pages[len(pages)-1], n+1, model.Name(), reply.Usage.InputTokens, reply.Usage.CacheReadTokens, reply.Usage.CacheWriteTokens, reply.Usage.OutputTokens, reply.Usage.CostUSD, err)
		}
		if err != nil {
			if ctx.Err() != nil {
				return rawStructure{}, stats, ctx.Err()
			}
			if errors.Is(err, ErrUnavailable) {
				return rawStructure{}, stats, err
			}
			lastErr = err
			continue
		}
		var out rawStructure
		if err := json.Unmarshal(reply.Input, &out); err != nil {
			lastErr = fmt.Errorf("unreadable structure: %w", err)
			feedback = "Your previous submission was not valid JSON for the tool schema. Submit the complete structure again."
			continue
		}
		problems := checkChunk(doc, pages, out)
		if len(problems) == 0 {
			return out, stats, nil
		}
		lastErr = fmt.Errorf("structure failed checks: %s", strings.Join(problems, "; "))
		if p.Log != nil {
			p.Log("pages %d-%d attempt %d rejected: %s", pages[0], pages[len(pages)-1], n+1, strings.Join(problems, "; "))
		}
		if len(problems) > 15 {
			problems = problems[:15]
		}
		feedback = "Your previous submission could not be used because of these problems:\n- " + strings.Join(problems, "\n- ") +
			"\nPrevious submission:\n" + string(reply.Input) + "\nSubmit a corrected, complete structure for these pages."
	}
	return rawStructure{}, stats, lastErr
}

func batchInstruction(pages []int, total int) string {
	first, last := pages[0], pages[len(pages)-1]
	text := fmt.Sprintf("Your batch is pages %d to %d of %d. Report every question whose number is printed on pages %d to %d.", first, last, total, first, last)
	if last < total {
		text += fmt.Sprintf(" Page %d is shown only so you can finish a question from your batch that continues onto it: point at its lines when they belong to such a question and leave the rest of page %d alone.", last+1, last+1)
	}
	if first > 1 {
		text += fmt.Sprintf(" The text of page %d is shown only for reference; the previous batch could also see page %d. If lines on page %d belong to a question whose number was printed on page %d or earlier, put them in \"earlier\" and do not report that question. If that question carries on past page %d, report its remaining lines as your first item with continues_previous true.", first-1, first, first, first-1, first)
	}
	return text
}

func pageParts(doc *extraction.Document, images []image.Image, pages []int) ([]Part, error) {
	var parts []Part
	first, last := pages[0], pages[len(pages)-1]
	if first > 1 {
		parts = append(parts, Part{Text: "Reference only, not part of your batch:\n" + pageListing(doc, first-1)})
	}
	shown := append([]int{}, pages...)
	if last < len(doc.Pages) {
		shown = append(shown, last+1)
	}
	for _, n := range shown {
		page := doc.Pages[n-1]
		jpg, err := extraction.AnnotatedJPEG(images[n-1], page, page.Visuals)
		if err != nil {
			return nil, err
		}
		label := fmt.Sprintf("Image of page %d:", n)
		if n > last {
			label = fmt.Sprintf("Next page, only for finishing questions from your batch. Image of page %d:", n)
		}
		parts = append(parts, Part{Text: label}, Part{Image: jpg, MediaType: "image/jpeg"}, Part{Text: pageListing(doc, n)})
	}
	parts[len(parts)-1].Cache = true
	return parts, nil
}

func pageListing(doc *extraction.Document, n int) string {
	page := doc.Pages[n-1]
	var listing strings.Builder
	fmt.Fprintf(&listing, "Page %d", n)
	if page.Classification == "scanned" {
		listing.WriteString(" (no embedded text; lines were read by OCR and may contain errors)")
	}
	listing.WriteString("\nRegions:")
	if len(page.Visuals) == 0 {
		listing.WriteString(" none")
	}
	for i, v := range page.Visuals {
		fmt.Fprintf(&listing, "\n%d:R%d %s, left %d%% top %d%% right %d%% bottom %d%%", n, i+1, v.Kind,
			pct(v.Box.Left, page.Width), pct(v.Box.Top, page.Height), pct(v.Box.Right, page.Width), pct(v.Box.Bottom, page.Height))
	}
	broken := brokenMaths(doc)
	listing.WriteString("\nLines:")
	for i, line := range page.Lines {
		fmt.Fprintf(&listing, "\n%d:%d ", n, i+1)
		for r, v := range page.Visuals {
			if extraction.InRegion(line.Box, v.Box) {
				fmt.Fprintf(&listing, "[in %d:R%d] ", n, r+1)
				break
			}
		}
		if text := strings.TrimSpace(line.Text()); garbledText(text) || (broken && hasMathsLetter(text)) {
			listing.WriteString("[text layer garbled; read this line from the image] ")
		}
		listing.WriteString(line.Text())
	}
	return listing.String()
}

func pct(v, total float64) int { return int(100*v/total + .5) }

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

type pendingContext struct {
	question int
	key      string
}

type assembler struct {
	doc *extraction.Document
	// solution marks regions printed inside a worked solution or notes.
	solution  map[[2]int]bool
	questions []Question
	issues    []Issue
	contexts  map[string][]Block
	pending   []pendingContext
	used      map[lineRef]bool
	regions   map[[2]int]bool
	// questionLines holds the lines the model placed in a question's text,
	// options or shared material. A worked solution ends at the first one.
	questionLines map[lineRef]bool
	// brokenMaths is set when some line's maths came out garbled, so every
	// line with maths letters in the paper is suspect.
	brokenMaths bool
}

func newAssembler(doc *extraction.Document) *assembler {
	return &assembler{doc: doc, contexts: map[string][]Block{}, used: map[lineRef]bool{}, regions: map[[2]int]bool{}, questionLines: map[lineRef]bool{}, brokenMaths: brokenMaths(doc)}
}

func (a *assembler) issue(page int, severity, format string, args ...any) {
	a.issues = append(a.issues, Issue{Page: max(page, 1), Severity: severity, Reason: fmt.Sprintf(format, args...)})
}

func (a *assembler) lineText(r lineRef) string {
	return strings.TrimSpace(a.doc.Pages[r.page-1].Lines[r.line-1].Text())
}

// blocks resolves raw blocks; lines_as_image becomes one crop per page.
func (a *assembler) blocks(raw []rawBlock) ([]Block, int, int) {
	var out []Block
	first, last := 0, 0
	// Regions listed with the text: a run of lines is split where one of
	// them is printed, so the picture keeps its place in the reading order.
	pictures := map[int][]float64{}
	for _, b := range raw {
		if page, index, ok := parseRegion(b.Region); ok && b.Kind == "region" {
			pictures[page] = append(pictures[page], a.doc.Pages[page-1].Visuals[index].Box.Top)
		}
	}
	splitAt := func(prev, next lineRef) bool {
		if prev.page != next.page {
			return false
		}
		lines := a.doc.Pages[prev.page-1].Lines
		for _, top := range pictures[prev.page] {
			if top > lines[prev.line-1].Box.Top && top < lines[next.line-1].Box.Top {
				return true
			}
		}
		return false
	}
	seenPage := func(n int) {
		if first == 0 || n < first {
			first = n
		}
		last = max(last, n)
	}
	for _, b := range raw {
		switch b.Kind {
		case "region":
			page, index, _ := parseRegion(b.Region)
			a.markRegion(page, index)
			out = append(out, Block{Kind: a.doc.Pages[page-1].Visuals[index].Kind, Page: page, Region: index, top: a.doc.Pages[page-1].Visuals[index].Box.Top})
			seenPage(page)
		case "text":
			refs, _ := expand(a.doc, b.From, b.To)
			var kept []lineRef
			for _, r := range refs {
				a.used[r] = true
				if !bulletOnly(a.lineText(r)) {
					kept = append(kept, r)
				}
			}
			for len(kept) > 0 {
				end := 1
				for end < len(kept) && !splitAt(kept[end-1], kept[end]) {
					end++
				}
				part := kept[:end]
				kept = kept[end:]
				// Lines whose text layer is wrong are shown as printed.
				for len(part) > 0 {
					bad := a.garbled(part[0])
					n := 1
					for n < len(part) && a.garbled(part[n]) == bad {
						n++
					}
					run := part[:n]
					part = part[n:]
					if bad {
						out = append(out, a.cropLines(run, false)...)
						continue
					}
					out = append(out, Block{Kind: "text", Text: a.paragraphs(run), Page: run[0].page, Region: -1, top: a.doc.Pages[run[0].page-1].Lines[run[0].line-1].Box.Top})
				}
			}
			seenPage(refs[0].page)
			seenPage(refs[len(refs)-1].page)
		case "lines_as_image":
			refs, _ := expand(a.doc, b.From, b.To)
			for _, r := range refs {
				a.used[r] = true
			}
			for _, crop := range a.cropLines(refs, false) {
				out = append(out, crop)
				seenPage(crop.Page)
			}
		}
	}
	if len(pictures) > 0 {
		// Text and pictures on one page follow their printed order.
		sort.SliceStable(out, func(x, y int) bool {
			if out[x].Page != out[y].Page {
				return out[x].Page < out[y].Page
			}
			return out[x].top < out[y].top
		})
	}
	return out, first, last
}

var listStart = regexp.MustCompile(`^(?:[•▪◦·*\-–—]\s|\(?\d{1,2}[.)]|\(?[a-zA-Z][.)]\s|\(?[ivxIVX]{1,4}[.)]\s|[✓✔☑√])`)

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

// cropLines makes one picture per page of the given lines, as printed.
// Without the label, an option's crop starts after its "A." prefix.
func (a *assembler) cropLines(refs []lineRef, withoutLabel bool) []Block {
	var out []Block
	for start := 0; start < len(refs); {
		end := start
		for end+1 < len(refs) && refs[end+1].page == refs[start].page {
			end++
		}
		page := &a.doc.Pages[refs[start].page-1]
		var box extraction.Box
		var text []string
		for i, r := range refs[start : end+1] {
			line := page.Lines[r.line-1]
			text = append(text, a.lineText(r))
			lineBox := line.Box
			if withoutLabel && i == 0 && start == 0 && len(line.Tokens) > 1 && choicePrefix.MatchString(line.Tokens[0].Text) {
				lineBox.Left = line.Tokens[1].Box.Left
			}
			if box == (extraction.Box{}) {
				box = lineBox
			} else {
				box = extraction.Box{Left: min(box.Left, lineBox.Left), Top: min(box.Top, lineBox.Top), Right: max(box.Right, lineBox.Right), Bottom: max(box.Bottom, lineBox.Bottom)}
			}
		}
		pad := 3.0
		box = extraction.Box{Left: max(0, box.Left-pad), Top: max(0, box.Top-pad), Right: min(page.Width, box.Right+pad), Bottom: min(page.Height, box.Bottom+pad)}
		inside := map[int]bool{}
		for _, r := range refs[start : end+1] {
			inside[r.line-1] = true
		}
		var others []extraction.Line
		for i, l := range page.Lines {
			if !inside[i] {
				others = append(others, l)
			}
		}
		box = extraction.ClearOfText(box, others)
		page.Visuals = append(page.Visuals, extraction.Visual{Kind: "math", Box: box})
		out = append(out, Block{Kind: "math", Text: strings.Join(text, "\n"), Page: page.Number, Region: len(page.Visuals) - 1, top: box.Top})
		start = end + 1
	}
	return out
}

var punctuationScript = regexp.MustCompile(`[_^]\{[!"#$%&'()*+,./]+\}`)
var punctuationOnly = regexp.MustCompile(`^[!"#$%&'()*+,./\s]{1,8}$`)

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
			if n >= 0 && n < len(lines) && garbledText(strings.TrimSpace(lines[n].Text())) {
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
		if i != r.line-1 && shared > min(box.Bottom-box.Top, o.Bottom-o.Top)*0.5 && suspect(strings.TrimSpace(other.Text())) {
			return true
		}
	}
	return false
}

var solutionLabel = regexp.MustCompile(`^(?i:(?:notes?|solutions?|worked solution|answers?|suggested answers?|explanations?|marking (?:scheme|notes)|updates?)\s*:?)$`)

// solutionRegions finds regions printed after a "Notes:" or "Solution:"
// label and before the next question number. Showing those with another
// question could give its answer away.
func (a *assembler) solutionRegions() map[[2]int]bool {
	out := map[[2]int]bool{}
	inSolution := false
	for _, page := range a.doc.Pages {
		lines := page.Lines
		start := inSolution
		state := make([]bool, len(lines))
		for i, line := range lines {
			text := strings.TrimSpace(line.Text())
			switch {
			case solutionLabel.MatchString(text):
				inSolution = true
			case questionStart.MatchString(text) || a.questionLines[lineRef{page.Number, i + 1}]:
				inSolution = false
			}
			state[i] = inSolution
		}
		for index, v := range page.Visuals {
			// The state that applies is that of the line printed closest
			// above the region; the PDF may list a page header last.
			above, nearest := start, -1.0
			for i, line := range lines {
				if (line.Box.Top+line.Box.Bottom)/2 < v.Box.Top && !extraction.InRegion(line.Box, v.Box) && line.Box.Bottom > nearest {
					above, nearest = state[i], line.Box.Bottom
				}
			}
			if above {
				out[[2]int{page.Number, index}] = true
			}
		}
	}
	return out
}

// noteQuestionLines records the lines of question text, options or shared
// material the model pointed at.
func (a *assembler) noteQuestionLines(from, to string) {
	refs, _ := expand(a.doc, from, to)
	for _, r := range refs {
		a.questionLines[r] = true
	}
}

// withoutSolutionRegions drops worked-solution figures from student-facing
// blocks. warned keeps one warning per figure.
func (a *assembler) withoutSolutionRegions(blocks []Block, number string, warned map[[2]int]bool) []Block {
	kept := blocks[:0:0]
	for _, b := range blocks {
		key := [2]int{b.Page, b.Region}
		if b.Kind != "text" && b.Kind != "math" && a.solution[key] {
			if !warned[key] {
				warned[key] = true
				a.issue(b.Page, "warning", "A %s from a worked solution was kept out of question %s so it does not reveal an answer. Check whether the question needs it.", b.Kind, number)
			}
			continue
		}
		kept = append(kept, b)
	}
	return kept
}

func (a *assembler) markRegion(page, index int) {
	a.regions[[2]int{page, index}] = true
	for i, line := range a.doc.Pages[page-1].Lines {
		if extraction.InRegion(line.Box, a.doc.Pages[page-1].Visuals[index].Box) {
			a.used[lineRef{page, i + 1}] = true
		}
	}
}

var choicePrefix = regexp.MustCompile(`^\s*([✓✔☑√]\s*)?(?:\(([A-Za-z]|[ivxIVX]{1,4})\)|([A-Za-z]|[ivxIVX]{1,4})[.)])\s*`)
var leadingNumber = regexp.MustCompile(`^\D*?(\d+)`)

func blocksText(blocks []Block) string {
	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func (a *assembler) add(out rawStructure, firstPage int) {
	referenced := referencedLines(a.doc, out)
	for _, r := range append(append([]rawRange{}, out.Ignored...), out.Earlier...) {
		refs, _ := expand(a.doc, r.From, r.To)
		for _, ref := range refs {
			a.used[ref] = true
		}
	}
	for _, id := range out.IgnoredRegions {
		page, index, _ := parseRegion(id)
		a.markRegion(page, index)
	}
	for _, c := range out.Contexts {
		blocks, _, _ := a.blocks(c.Blocks)
		for _, b := range c.Blocks {
			if b.Kind != "region" {
				a.noteQuestionLines(b.From, b.To)
			}
		}
		key := normalKey(c.Key)
		if _, exists := a.contexts[key]; !exists {
			a.contexts[key] = blocks
		}
	}
	for _, raw := range out.Questions {
		stem, first, last := a.blocks(raw.Stem)
		stem = a.fillGap(stem, raw, referenced)
		for _, b := range raw.Stem {
			if b.Kind != "region" {
				a.noteQuestionLines(b.From, b.To)
			}
		}
		for _, c := range raw.Choices {
			a.noteQuestionLines(c.From, c.To)
		}
		answer, aFirst, aLast := a.blocks(raw.Answer)
		explanation, eFirst, eLast := a.blocks(raw.Explanation)
		var choices []Choice
		for _, c := range raw.Choices {
			refs, _ := expand(a.doc, c.From, c.To)
			var text []string
			for _, r := range refs {
				a.used[r] = true
				text = append(text, a.lineText(r))
			}
			joined := strings.Join(text, " ")
			choice := Choice{Label: strings.ToUpper(strings.Trim(strings.SplitN(strings.TrimSpace(c.Label), " ", 2)[0], " .()"))}
			ticked := false
			if m := choicePrefix.FindStringSubmatch(joined); m != nil {
				ticked = m[1] != ""
				choice.Label = strings.ToUpper(m[2] + m[3])
				joined = joined[len(m[0]):]
			}
			choice.Text = strings.TrimSpace(joined)
			if c.Region == "" && slices.ContainsFunc(refs, a.garbled) {
				choice.Blocks = a.cropLines(refs, true)
				choice.Text = ""
			}
			if page, index, ok := parseRegion(c.Region); ok {
				a.markRegion(page, index)
				picture := Block{Kind: a.doc.Pages[page-1].Visuals[index].Kind, Page: page, Region: index}
				choice.Blocks = []Block{picture}
				top := a.doc.Pages[page-1].Visuals[index].Box.Top
				for i := 1; i < len(refs); i++ {
					prev, next := refs[i-1], refs[i]
					lines := a.doc.Pages[page-1].Lines
					if prev.page == page && next.page == page && lines[prev.line-1].Box.Top < top && top < lines[next.line-1].Box.Top {
						var before, after []string
						for _, r := range refs[:i] {
							before = append(before, a.lineText(r))
						}
						for _, r := range refs[i:] {
							after = append(after, a.lineText(r))
						}
						head := strings.Join(before, " ")
						if m := choicePrefix.FindStringSubmatch(head); m != nil {
							head = head[len(m[0]):]
						}
						choice.Blocks = []Block{{Kind: "text", Text: strings.TrimSpace(head), Region: -1}, picture, {Kind: "text", Text: strings.Join(after, " "), Region: -1}}
						break
					}
				}
			}
			if ticked {
				yes := true
				choice.Correct = &yes
			} else if c.Correct != "unknown" {
				value := c.Correct == "yes"
				choice.Correct = &value
			}
			choices = append(choices, choice)
			first, last = spanPages(first, last, refs[0].page, refs[len(refs)-1].page)
		}
		first, last = spanPages(first, last, aFirst, aLast)
		first, last = spanPages(first, last, eFirst, eLast)
		if first == 0 {
			first, last = firstPage, firstPage
		}
		if dup := a.recentDuplicate(strings.TrimSpace(raw.Number), first); !raw.ContinuesPrevious && dup >= 0 {
			// Both batches reported a question near their boundary: keep
			// the first copy and add only what it lacks.
			q := &a.questions[dup]
			for _, b := range stem {
				if !containsBlock(q.Blocks, b) {
					q.Blocks = append(q.Blocks, b)
				}
			}
			for _, c := range choices {
				if !slices.ContainsFunc(q.Choices, func(x Choice) bool { return x.Label == c.Label }) {
					q.Choices = append(q.Choices, c)
				}
			}
			if q.Marks == "" {
				q.Marks = cleanMarks(raw.Marks)
			}
			if q.Explanation == "" {
				q.Explanation, q.ExplanationBlocks = blocksText(explanation), explanation
			}
			q.LastPage = max(q.LastPage, last)
			continue
		}
		if raw.ContinuesPrevious {
			if len(a.questions) == 0 {
				a.issue(first, "warning", "Page %d starts with content that continues an earlier question, but no earlier question was found.", first)
				continue
			}
			q := &a.questions[len(a.questions)-1]
			for _, b := range stem {
				if !containsBlock(q.Blocks, b) {
					q.Blocks = append(q.Blocks, b)
				}
			}
			for _, c := range choices {
				if !slices.ContainsFunc(q.Choices, func(x Choice) bool { return x.Label == c.Label }) {
					q.Choices = append(q.Choices, c)
				}
			}
			q.ModelAnswer = cleanAnswer(q.ModelAnswer + "\n" + blocksText(answer))
			q.ExplanationBlocks = append(q.ExplanationBlocks, explanation...)
			q.Explanation = strings.TrimSpace(q.Explanation + "\n" + blocksText(explanation))
			q.LastPage = max(q.LastPage, last)
			if raw.Marks != "" && q.Marks == "" {
				q.Marks = raw.Marks
			}
			continue
		}
		q := Question{
			Number: strings.TrimSpace(raw.Number), Topic: strings.TrimSpace(raw.Topic), MultiSelect: raw.MultiSelect,
			Blocks: stem, Choices: choices, ModelAnswer: cleanAnswer(blocksText(answer)), ExplanationBlocks: explanation,
			Explanation: blocksText(explanation), Marks: cleanMarks(raw.Marks), FirstPage: first, LastPage: last,
			start: a.firstContentRef(raw),
		}
		if answerText := strings.TrimSpace(raw.InlineAnswer); answerText != "" && len(choices) == 0 {
			if !blankAnswer(q.Blocks, answerText) {
				a.issue(first, "warning", "Question %s: the answer %q could not be found in the question text. Check the answer and prompt.", q.Number, answerText)
			} else if q.ModelAnswer == "" {
				q.ModelAnswer = cleanAnswer(answerText)
			}
		}
		if concern := strings.TrimSpace(raw.Concerns); concern != "" {
			a.issue(first, "warning", "Question %s: %s", q.Number, concern)
		}
		if key := normalKey(raw.ContextKey); key != "" {
			a.pending = append(a.pending, pendingContext{len(a.questions), key})
		}
		a.questions = append(a.questions, q)
	}
}

// referencedLines lists every line a submission points at, directly or
// through a region.
func referencedLines(doc *extraction.Document, out rawStructure) map[lineRef]bool {
	seen := map[lineRef]bool{}
	addRange := func(from, to string) {
		refs, _ := expand(doc, from, to)
		for _, r := range refs {
			seen[r] = true
		}
	}
	addBlocks := func(blocks []rawBlock) {
		for _, b := range blocks {
			if b.Kind == "region" {
				if page, index, ok := parseRegion(b.Region); ok && index < len(doc.Pages[page-1].Visuals) {
					for i, line := range doc.Pages[page-1].Lines {
						if extraction.InRegion(line.Box, doc.Pages[page-1].Visuals[index].Box) {
							seen[lineRef{page, i + 1}] = true
						}
					}
				}
				continue
			}
			addRange(b.From, b.To)
		}
	}
	for _, q := range out.Questions {
		addBlocks(q.Stem)
		addBlocks(q.Answer)
		addBlocks(q.Explanation)
		for _, c := range q.Choices {
			addRange(c.From, c.To)
		}
	}
	for _, c := range out.Contexts {
		addBlocks(c.Blocks)
	}
	for _, r := range append(append([]rawRange{}, out.Ignored...), out.Earlier...) {
		addRange(r.From, r.To)
	}
	return seen
}

func before(a, b lineRef) bool { return a.page < b.page || (a.page == b.page && a.line < b.line) }

// fillGap puts back prose lines the model skipped between the end of the
// stem and the first option, such as the sentence that asks the question.
func (a *assembler) fillGap(stem []Block, raw rawQuestion, referenced map[lineRef]bool) []Block {
	if len(raw.Choices) == 0 {
		return stem
	}
	var last lineRef
	for _, b := range raw.Stem {
		if b.Kind == "region" {
			continue
		}
		if r, ok := parseLine(b.To); ok && before(last, r) {
			last = r
		}
	}
	firstChoice, ok := parseLine(raw.Choices[0].From)
	if !ok || last.page == 0 {
		return stem
	}
	for _, c := range raw.Choices {
		if r, ok := parseLine(c.From); ok && before(r, firstChoice) {
			firstChoice = r
		}
	}
	refs, err := expand(a.doc, fmt.Sprintf("%d:%d", last.page, last.line), fmt.Sprintf("%d:%d", firstChoice.page, firstChoice.line))
	if err != nil {
		return stem
	}
	var missing []string
	for _, r := range refs {
		if !before(last, r) || !before(r, firstChoice) || referenced[r] || a.used[r] {
			continue
		}
		text := a.lineText(r)
		if text == "" || bulletOnly(text) || labelLine.MatchString(text) || choicePrefix.MatchString(text) {
			continue
		}
		a.used[r] = true
		missing = append(missing, text)
	}
	if len(missing) == 0 {
		return stem
	}
	return append(stem, Block{Kind: "text", Text: strings.Join(missing, "\n"), Page: last.page, Region: -1})
}

// recentDuplicate finds an already reported question with this number on
// the same or an adjacent page.
func (a *assembler) recentDuplicate(number string, page int) int {
	for i := len(a.questions) - 1; i >= 0; i-- {
		q := a.questions[i]
		if q.LastPage < page-1 {
			break
		}
		if q.Number == number && number != "" {
			return i
		}
	}
	return -1
}

func containsBlock(blocks []Block, b Block) bool {
	return slices.ContainsFunc(blocks, func(x Block) bool {
		return x.Kind == b.Kind && x.Page == b.Page && x.Text == b.Text && (x.Kind == "text" || x.Region == b.Region || x.Kind == "math")
	})
}

// firstContentRef is the earliest line of real question text, skipping
// separators, labels and bullets a model may have swept into the range.
func (a *assembler) firstContentRef(raw rawQuestion) lineRef {
	var first lineRef
	consider := func(from, to string) {
		refs, err := expand(a.doc, from, to)
		if err != nil {
			return
		}
		for _, r := range refs {
			text := a.lineText(r)
			if text == "" || bulletOnly(text) || labelLine.MatchString(text) || printedLabel.MatchString(text) || strings.HasPrefix(text, "[") {
				continue
			}
			if first.page == 0 || before(r, first) {
				first = r
			}
			return
		}
	}
	for _, b := range raw.Stem {
		if b.Kind != "region" {
			consider(b.From, b.To)
		}
	}
	for _, c := range raw.Choices {
		consider(c.From, c.To)
	}
	return first
}

// printedLabel reads "Question 12", "Question #: 12" or "Q12" label lines.
var printedLabel = regexp.MustCompile(`^(?i:question\s*(?:no\.?|number)?\s*#?\s*:?\s*|q\s*)(\d{1,3})\s*[.:)]?$`)

// correctNumbers checks each question's number against the nearest printed
// question label above its text, fixing numbers a model shifted onto the
// wrong question.
func (a *assembler) correctNumbers() {
	type label struct {
		at     lineRef
		number string
	}
	var labels []label
	for n, page := range a.doc.Pages {
		for i := range page.Lines {
			if m := printedLabel.FindStringSubmatch(a.lineText(lineRef{n + 1, i + 1})); m != nil {
				labels = append(labels, label{lineRef{n + 1, i + 1}, m[1]})
			}
		}
	}
	if len(labels) == 0 || consistentNumbers(a.questions, func(q Question) string { return q.Number }) {
		return
	}
	printed := make([]string, len(a.questions))
	for i, q := range a.questions {
		if q.start.page == 0 || !isDigits(q.Number) {
			return
		}
		for _, l := range labels {
			if before(q.start, l.at) {
				break
			}
			printed[i] = l.number
		}
		if printed[i] == "" {
			return
		}
	}
	index := 0
	if !consistentNumbers(a.questions, func(Question) string { index++; return printed[index-1] }) {
		return
	}
	for i := range a.questions {
		q := &a.questions[i]
		if q.Number != printed[i] {
			a.issue(q.FirstPage, "warning", "Question number %s was corrected to %s using the label printed above it. Check the numbering.", q.Number, printed[i])
			q.Number = printed[i]
		}
	}
}

var marksLine = regexp.MustCompile(`^(?i:(?:item\s+)?(?:weight|marks?|points?))\s*:?\s*\[?\(?(\d+(?:\.\d+)?)?\s*(?:marks?|pts?|points?)?\)?\]?$`)

// fillMissingMarks reads marks the model left out, or got wrong, from a printed line such as
// "Item Weight: 0.5" between the question's start and the next question. A
// long worked solution can push that line into the next batch, where no
// question claims it. It is used only when exactly one such line is found.
func (a *assembler) fillMissingMarks() {
	for i := range a.questions {
		q := &a.questions[i]
		if q.start.page == 0 {
			continue
		}
		var end lineRef
		for _, other := range a.questions {
			if other.start.page != 0 && before(q.start, other.start) && (end.page == 0 || before(other.start, end)) {
				end = other.start
			}
		}
		var found []string
		for n := q.start.page; n <= len(a.doc.Pages); n++ {
			lines := a.doc.Pages[n-1].Lines
			for l := range lines {
				at := lineRef{n, l + 1}
				if before(at, q.start) {
					continue
				}
				if end.page != 0 && !before(at, end) {
					break
				}
				m := marksLine.FindStringSubmatch(a.lineText(at))
				if m == nil {
					continue
				}
				value := m[1]
				if next := (lineRef{n, l + 2}); value == "" && l+1 < len(lines) && marksNumber.FindString(a.lineText(next)) == a.lineText(next) {
					value = a.lineText(next)
				}
				if value != "" {
					found = append(found, value)
				}
			}
			if end.page != 0 && n >= end.page {
				break
			}
		}
		switch {
		case len(found) != 1:
		case q.Marks == "":
			q.Marks = found[0]
		case cleanMarks(q.Marks) != found[0] && strings.TrimSuffix(cleanMarks(q.Marks), ".0") != strings.TrimSuffix(found[0], ".0"):
			a.issue(q.FirstPage, "warning", "Question %s: the paper prints %s marks; the model read %s. The printed value was used.", q.Number, found[0], q.Marks)
			q.Marks = found[0]
		}
	}
}

var groupLine = regexp.MustCompile(`^\[?(?i:question\s+group)\s*:[^\]]*\]?$`)
var tickLine = regexp.MustCompile(`^\s*[✓✔☑√]`)

// studentBlocks drops lines a student must not see from the question's text:
// lines with a tick, copies of its own answer options, marks and question
// labels, group titles, and lines repeated word for word. The model
// sometimes points at these when a question is reported by two batches.
func studentBlocks(q Question) []Block {
	options := map[string]bool{}
	for _, c := range q.Choices {
		options[c.Label+" "+c.Text] = true
	}
	seen := map[string]bool{}
	var out []Block
	for _, b := range q.Blocks {
		if b.Kind != "text" {
			out = append(out, b)
			continue
		}
		var kept []string
		for _, line := range strings.Split(b.Text, "\n") {
			line = strings.TrimSpace(line)
			option := ""
			if m := choicePrefix.FindStringSubmatch(line); m != nil {
				option = m[2] + m[3] + " " + strings.TrimSpace(line[len(m[0]):])
			}
			switch {
			case tickLine.MatchString(line), options[option], marksLine.MatchString(line), printedLabel.MatchString(line), groupLine.MatchString(line):
				continue
			case len(line) > 20 && seen[line]:
				continue
			}
			seen[line] = true
			kept = append(kept, line)
		}
		if len(kept) > 0 {
			b.Text = strings.Join(kept, "\n")
			out = append(out, b)
		}
	}
	return out
}

// consistentNumbers reports whether numbers run upward without repeats or
// gaps. Sub-parts sharing a leading number are allowed.
func consistentNumbers(questions []Question, number func(Question) string) bool {
	prev := -1
	seen := map[string]bool{}
	for _, q := range questions {
		n := number(q)
		if seen[n] {
			return false
		}
		seen[n] = true
		m := leadingNumber.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		value, _ := strconv.Atoi(m[1])
		if prev >= 0 && value != prev && value != prev+1 {
			return false
		}
		prev = value
	}
	return true
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

var answerNoise = regexp.MustCompile(`\s+`)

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
	out := answerNoise.ReplaceAllString(strings.Join(kept, " "), " ")
	if len(out) > 40 {
		// A worked answer keeps its lines.
		return strings.Join(kept, "\n")
	}
	return strings.TrimSpace(strings.TrimRight(strings.TrimSpace(out), " ._"))
}

func spanPages(first, last, a, b int) (int, int) {
	if a == 0 {
		return first, last
	}
	if first == 0 || a < first {
		first = a
	}
	return first, max(last, b)
}

func normalKey(key string) string {
	return strings.ToLower(strings.Join(strings.Fields(key), " "))
}

var marksNumber = regexp.MustCompile(`\d+(?:\.\d+)?`)

func cleanMarks(raw string) string {
	return marksNumber.FindString(raw)
}

// blankAnswer replaces the last occurrence of answer in the stem's text
// blocks with a blank, so students do not see it.
func blankAnswer(blocks []Block, answer string) bool {
	for i := len(blocks) - 1; i >= 0; i-- {
		if blocks[i].Kind != "text" {
			continue
		}
		at := strings.LastIndex(blocks[i].Text, answer)
		if at < 0 {
			continue
		}
		blocks[i].Text = blocks[i].Text[:at] + "____" + blocks[i].Text[at+len(answer):]
		return true
	}
	return false
}

func (a *assembler) finish() {
	a.correctNumbers()
	a.fillMissingMarks()
	for _, p := range a.pending {
		blocks, ok := a.contexts[p.key]
		q := &a.questions[p.question]
		if !ok {
			a.issue(q.FirstPage, "warning", "Question %s refers to shared material that was not found. Check that it shows everything a student needs.", q.Number)
			continue
		}
		q.Blocks = append(append([]Block{}, blocks...), q.Blocks...)
	}
	// Worked-solution figures are known only once every batch has said
	// where its questions are.
	a.solution = a.solutionRegions()
	warned := map[[2]int]bool{}
	for i := range a.questions {
		q := &a.questions[i]
		q.Blocks = a.withoutSolutionRegions(q.Blocks, q.Number, warned)
	}
	for i := 1; i < len(a.questions); i++ {
		q, before := &a.questions[i], a.questions[i-1]
		if hasCrop(q.Blocks) || q.Topic != before.Topic || !refersToFigure.MatchString(blocksText(q.Blocks)) {
			continue
		}
		var inherited []Block
		for _, b := range before.Blocks {
			if b.Kind == "table" || b.Kind == "figure" {
				inherited = append(inherited, b)
			}
		}
		if len(inherited) > 0 {
			q.Blocks = append(inherited, q.Blocks...)
			a.issue(q.FirstPage, "warning", "Question %s refers to a figure or table shown with question %s, so it was added. Check it is the right one.", q.Number, before.Number)
		}
	}
	for i := range a.questions {
		a.questions[i].Blocks = studentBlocks(a.questions[i])
	}
	numbers := map[string]bool{}
	for _, q := range a.questions {
		numbers[q.Number] = true
	}
	prev, prevNumber := -1, ""
	seen := map[string]bool{}
	for i := range a.questions {
		q := &a.questions[i]
		if seen[q.Number] {
			a.issue(q.FirstPage, "critical", "Question %s appears more than once. Check the question boundaries on this page.", q.Number)
		}
		seen[q.Number] = true
		if m := leadingNumber.FindStringSubmatch(q.Number); m != nil {
			n, _ := strconv.Atoi(m[1])
			if prev >= 0 && n != prev && n != prev+1 {
				a.issue(q.FirstPage, "critical", "Question numbering jumps from %s to %s. A question may be missing.", prevNumber, q.Number)
			}
			prev, prevNumber = n, q.Number
		}
		if len(q.Choices) == 1 {
			a.issue(q.FirstPage, "warning", "Question %s has only one answer option. Check its choices.", q.Number)
		}
		correct := 0
		for j, c := range q.Choices {
			if c.Label != string(rune('A'+j)) {
				a.issue(q.FirstPage, "warning", "Question %s: the answer options are not labelled A, B, C in order.", q.Number)
				break
			}
		}
		for _, c := range q.Choices {
			if c.Correct != nil && *c.Correct {
				correct++
			}
		}
		if correct > 1 {
			q.MultiSelect = true
		}
		if q.MultiSelect && len(q.Choices) > 0 {
			a.issue(q.FirstPage, "info", "Question %s allows several correct options. ExamSim currently lets a student choose one.", q.Number)
		}

		if strings.TrimSpace(blocksText(q.Blocks)) == "" && !hasCrop(q.Blocks) {
			a.issue(q.FirstPage, "critical", "Question %s has no prompt text. Check the original page.", q.Number)
		}
	}
	for n, page := range a.doc.Pages {
		var missing []string
		looksLikeQuestion := false
		for i := range page.Lines {
			if a.used[lineRef{n + 1, i + 1}] {
				continue
			}
			text := a.lineText(lineRef{n + 1, i + 1})
			if text == "" {
				continue
			}
			if box := page.Lines[i].Box; pageNumber.MatchString(text) && (box.Bottom < page.Height*0.1 || box.Top > page.Height*0.9) {
				continue
			}
			if m := numberLabel.FindStringSubmatch(text); m != nil && numbers[m[1]] {
				continue
			}
			if questionStart.MatchString(text) {
				looksLikeQuestion = true
			} else if labelLine.MatchString(text) {
				continue
			}
			missing = append(missing, text)
		}
		if len(missing) > 0 {
			severity := "warning"
			if looksLikeQuestion {
				severity = "critical"
			}
			sample := missing[0]
			if len(sample) > 80 {
				sample = sample[:80] + "…"
			}
			a.issue(n+1, severity, "%d line(s) on this page were not placed in any question, for example %q. Check nothing is missing.", len(missing), sample)
		}
		for index, v := range page.Visuals {
			if v.Kind != "math" && !a.regions[[2]int{n + 1, index}] {
				a.issue(n+1, "warning", "A %s on this page was not attached to any question. Check whether a question needs it.", v.Kind)
			}
		}
	}
	sort.SliceStable(a.issues, func(i, j int) bool { return a.issues[i].Page < a.issues[j].Page })
}

// refersToFigure spots a question that points back at a figure or table.
var refersToFigure = regexp.MustCompile(`(?i)\b(?:this|that|the (?:above|same|previous|given)|above)\s+(?:\w+\s+)?(?:tree|table|figure|diagram|graph|grid|circuit|chart|map|image|network|plot)\b`)

// numberLabel reads the number from a "Question #: 12" style label.
var pageNumber = regexp.MustCompile(`^(?i:(?:page\s*)?\d{1,3}(?:\s*(?:of|/)\s*\d{1,3})?|-\s*\d{1,3}\s*-)$`)
var numberLabel = regexp.MustCompile(`^(?i:question\s*#?\s*:?\s*|q\s*)(\d{1,3})\s*$`)

// labelLine matches bookkeeping lines whose content is captured elsewhere.
var labelLine = regexp.MustCompile(`^(?i:(?:item\s+)?(?:weight|marks?|points?|score)\s*:?\s*\[?\(?\d+(?:\.\d+)?\s*(?:marks?|pts?|points?)?\)?\]?|[A-Za-z][A-Za-z ]{0,20}:|[_\-–—=.\s]+)$`)

var questionStart = regexp.MustCompile(`^(?i:question\s*#?\s*:?\s*\d{1,3}\b|q?\d{1,3}\s*[.):]\s+\S)`)

func bulletOnly(line string) bool {
	return strings.Trim(line, "•·▪◦‣-–— \t") == "" && line != ""
}

func hasCrop(blocks []Block) bool {
	for _, b := range blocks {
		if b.Kind != "text" {
			return true
		}
	}
	return false
}

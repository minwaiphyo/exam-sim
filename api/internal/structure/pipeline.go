package structure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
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
	broken := brokenMaths(doc)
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
			out, stats, err := p.structureChunk(ctx, doc, images, pages, broken, sessionID)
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

func (p Pipeline) structureChunk(ctx context.Context, doc *extraction.Document, images []image.Image, pages []int, brokenMaths bool, sessionID string) (rawStructure, chunkStats, error) {
	var stats chunkStats
	parts, err := pageParts(doc, images, pages, brokenMaths)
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
		out, err := decodeStructure(reply.Input)
		if err != nil {
			lastErr = fmt.Errorf("unreadable structure: %w", err)
			if p.Log != nil {
				p.Log("pages %d-%d attempt %d rejected: %v", pages[0], pages[len(pages)-1], n+1, lastErr)
			}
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

func pageParts(doc *extraction.Document, images []image.Image, pages []int, brokenMaths bool) ([]Part, error) {
	var parts []Part
	first, last := pages[0], pages[len(pages)-1]
	if first > 1 {
		parts = append(parts, Part{Text: "Reference only, not part of your batch:\n" + pageListing(doc, first-1, brokenMaths)})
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
		parts = append(parts, Part{Text: label}, Part{Image: jpg, MediaType: "image/jpeg"}, Part{Text: pageListing(doc, n, brokenMaths)})
	}
	parts[len(parts)-1].Cache = true
	return parts, nil
}

// pageListing is the text the model reads for one page: its regions and its
// numbered lines. When the paper's maths is broken, lines with maths letters
// are marked so the model reads them from the image.
func pageListing(doc *extraction.Document, n int, brokenMaths bool) string {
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
	listing.WriteString("\nLines:")
	for i, line := range page.Lines {
		fmt.Fprintf(&listing, "\n%d:%d ", n, i+1)
		for r, v := range page.Visuals {
			if extraction.InRegion(line.Box, v.Box) {
				fmt.Fprintf(&listing, "[in %d:R%d] ", n, r+1)
				break
			}
		}
		text := line.Text()
		if garbledText(text) || (brokenMaths && hasMathsLetter(text)) {
			listing.WriteString("[text layer garbled; read this line from the image] ")
		}
		listing.WriteString(text)
	}
	return listing.String()
}

func pct(v, total float64) int { return int(100*v/total + .5) }

// decodeStructure reads a submission. The provider does not enforce the
// tool's format, and a model sometimes sends a list as a JSON string
// ("questions": "[{...}]"); such a field is read as the list it holds.
func decodeStructure(input []byte) (rawStructure, error) {
	var out rawStructure
	err := json.Unmarshal(input, &out)
	if err == nil {
		return out, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil {
		return out, err
	}
	for key, value := range fields {
		var inner string
		if json.Unmarshal(value, &inner) == nil && json.Valid([]byte(inner)) {
			fields[key] = json.RawMessage(inner)
		}
	}
	fixed, _ := json.Marshal(fields)
	if json.Unmarshal(fixed, &out) != nil {
		return rawStructure{}, err
	}
	return out, nil
}

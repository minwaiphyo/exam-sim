package structure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

func line(top float64, words ...string) extraction.Line {
	l := extraction.Line{Box: extraction.Box{Left: 50, Top: top, Right: 500, Bottom: top + 10}}
	for _, w := range words {
		l.Tokens = append(l.Tokens, extraction.Token{Reading: extraction.Reading{Text: w, Source: "native"}})
	}
	return l
}

func page(n int, lines ...extraction.Line) extraction.Page {
	return extraction.Page{Number: n, Width: 600, Height: 800, Classification: "native", Lines: lines}
}

// Two pages: question 1 spills onto page 2, followed by question 2 whose
// figure sits under a "Notes:" label of question 1's solution.
func sampleDoc() *extraction.Document {
	return &extraction.Document{Version: "test", Pages: []extraction.Page{
		page(1,
			line(10, "Question", "#:", "1"),
			line(30, "Which", "gas", "do", "plants", "absorb?"),
			line(50, "Pick", "the", "best", "answer."),
			line(70, "A.", "Oxygen"),
			line(90, "✓B.", "Carbon", "dioxide"),
		),
		page(2,
			line(10, "C.", "Nitrogen"),
			line(30, "Notes:"),
			line(400, "Item", "Weight:", "2.0"),
			line(420, "Question", "#:", "2"),
			line(440, "The", "entropy", "is", "rounded?", "0.88"),
			line(460, "•"),
		),
	}}
}

func TestAssemblerBuildsQuestionsFromPointers(t *testing.T) {
	doc := sampleDoc()
	doc.Pages[1].Visuals = []extraction.Visual{{Kind: "figure", Box: extraction.Box{Left: 50, Top: 100, Right: 400, Bottom: 300}}}
	out := rawStructure{
		Questions: []rawQuestion{
			{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:2"}}, Marks: "2.0",
				Choices:     []rawChoice{{Label: "A", From: "1:4", To: "1:4", Correct: "unknown"}, {Label: "B. Carbon", From: "1:5", To: "1:5", Correct: "unknown"}, {Label: "C", From: "2:1", To: "2:1", Correct: "unknown"}},
				Explanation: []rawBlock{{Kind: "region", Region: "2:R1"}}},
			{Number: "2", Stem: []rawBlock{{Kind: "region", Region: "2:R1"}, {Kind: "text", From: "2:5", To: "2:6"}}, InlineAnswer: "0.88"},
		},
		Ignored: []rawRange{{From: "1:1", To: "1:1"}, {From: "2:2", To: "2:4"}},
	}
	if problems := checkChunk(doc, []int{1, 2}, out); len(problems) != 0 {
		t.Fatalf("unexpected problems: %v", problems)
	}
	a := newAssembler(doc)
	a.add(out, 1)
	a.finish()
	if len(a.questions) != 2 {
		t.Fatalf("got %d questions", len(a.questions))
	}
	q1 := a.questions[0]
	if got := blocksText(q1.Blocks); got != "Which gas do plants absorb?\nPick the best answer." {
		t.Fatalf("skipped question line was not restored: %q", got)
	}
	if len(q1.Choices) != 3 || q1.Choices[1].Label != "B" || q1.Choices[1].Text != "Carbon dioxide" {
		t.Fatalf("choices: %+v", q1.Choices)
	}
	if q1.Choices[1].Correct == nil || !*q1.Choices[1].Correct || q1.Choices[0].Correct != nil {
		t.Fatalf("tick mark was not read as the correct answer: %+v", q1.Choices)
	}
	if q1.LastPage != 2 || q1.Marks != "2.0" {
		t.Fatalf("pages %d-%d marks %q", q1.FirstPage, q1.LastPage, q1.Marks)
	}
	q2 := a.questions[1]
	if hasCrop(q2.Blocks) {
		t.Fatal("a figure from question 1's notes leaked into question 2")
	}
	if got := blocksText(q2.Blocks); got != "The entropy is rounded? ____" || q2.ModelAnswer != "0.88" {
		t.Fatalf("inline answer not blanked: %q / %q", got, q2.ModelAnswer)
	}
	var reasons []string
	for _, issue := range a.issues {
		reasons = append(reasons, issue.Severity+": "+issue.Reason)
	}
	joined := strings.Join(reasons, "\n")
	if !strings.Contains(joined, "worked solution") || strings.Contains(joined, "critical") {
		t.Fatalf("issues:\n%s", joined)
	}
}

func TestCheckChunkRejectsUnusableSubmissions(t *testing.T) {
	doc := sampleDoc()
	out := rawStructure{Questions: []rawQuestion{
		{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:4", To: "1:2"}}},
		{Number: "", Stem: []rawBlock{{Kind: "region", Region: "1:R3"}}},
		{Number: "3", Stem: []rawBlock{{Kind: "text", From: "1:9", To: "1:9"}}},
	}}
	problems := strings.Join(checkChunk(doc, []int{1}, out), "\n")
	for _, want := range []string{"runs backwards", "has no number", "does not exist", "not assigned"} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in:\n%s", want, problems)
		}
	}
}

func TestQuestionsAcrossBatchesAreMergedOnce(t *testing.T) {
	doc := sampleDoc()
	a := newAssembler(doc)
	a.add(rawStructure{Questions: []rawQuestion{{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}},
		Choices: []rawChoice{{Label: "A", From: "1:4", To: "1:4", Correct: "unknown"}, {Label: "B", From: "1:5", To: "1:5", Correct: "unknown"}}}}}, 1)
	// The next batch reports the same question again and continues it.
	a.add(rawStructure{Questions: []rawQuestion{{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}},
		Choices: []rawChoice{{Label: "C", From: "2:1", To: "2:1", Correct: "unknown"}}, Marks: "Item Weight: 2.0"}}}, 2)
	// A continuation repeating options already seen adds nothing twice.
	a.add(rawStructure{Questions: []rawQuestion{{ContinuesPrevious: true,
		Choices: []rawChoice{{Label: "C", From: "2:1", To: "2:1", Correct: "unknown"}}}}}, 2)
	a.finish()
	if len(a.questions) != 1 || len(a.questions[0].Choices) != 3 || a.questions[0].Marks != "2.0" || len(a.questions[0].Blocks) != 1 {
		t.Fatalf("merge failed: %+v", a.questions)
	}
}

func TestLinesAsImageBecomeCrops(t *testing.T) {
	doc := sampleDoc()
	a := newAssembler(doc)
	a.add(rawStructure{Questions: []rawQuestion{{Number: "1", Stem: []rawBlock{{Kind: "lines_as_image", From: "1:2", To: "1:3"}}}}}, 1)
	b := a.questions[0].Blocks
	if len(b) != 1 || b[0].Kind != "math" || b[0].Page != 1 {
		t.Fatalf("blocks: %+v", b)
	}
	crop := doc.Pages[0].Visuals[b[0].Region].Box
	if crop.Top >= 30 || crop.Bottom <= 60 {
		t.Fatalf("crop %+v does not cover both lines", crop)
	}
	if !strings.Contains(b[0].Text, "absorb?") {
		t.Fatal("crop lost its source text")
	}
}

// fakeRunner writes a blank page for pdftoppm.
type fakeRunner struct{}

func (fakeRunner) Run(_ context.Context, program string, args ...string) ([]byte, error) {
	if program != "pdftoppm" {
		return nil, errors.New("unexpected " + program)
	}
	img := image.NewRGBA(image.Rect(0, 0, 60, 80))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Set(1, 1, color.Black)
	file, err := os.Create(args[len(args)-1] + ".png")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return nil, png.Encode(file, img)
}

type scriptedModel struct {
	name    string
	mu      sync.Mutex
	replies []string
	calls   []Request
}

func (m *scriptedModel) Name() string { return m.name }

func (m *scriptedModel) Call(_ context.Context, req Request) (Reply, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, req)
	if len(m.replies) == 0 {
		return Reply{}, errors.New("no reply scripted")
	}
	reply := m.replies[0]
	m.replies = m.replies[1:]
	return Reply{Input: json.RawMessage(reply), Usage: Usage{InputTokens: 10, OutputTokens: 5}}, nil
}

func TestPipelineRetriesWithFeedbackThenEscalates(t *testing.T) {
	good := `{"questions":[{"continues_previous":false,"number":"1","topic":"","context_key":"","multi_select":false,
		"stem":[{"kind":"text","from":"1:2","to":"1:3","region":""}],
		"choices":[{"label":"A","from":"1:4","to":"1:4","correct":"unknown"},{"label":"B","from":"1:5","to":"2:1","correct":"unknown"}],
		"inline_answer":"","answer":[],"explanation":[],"marks":"","concerns":""}],
		"contexts":[],"ignored":[{"from":"1:1","to":"1:1"},{"from":"2:2","to":"2:6"}],"earlier":[],"ignored_regions":[]}`
	bad := `{"questions":[{"continues_previous":false,"number":"1","topic":"","context_key":"","multi_select":false,
		"stem":[{"kind":"text","from":"1:99","to":"1:99","region":""}],"choices":[],"inline_answer":"","answer":[],"explanation":[],"marks":"","concerns":""}],
		"contexts":[],"ignored":[],"earlier":[],"ignored_regions":[]}`
	cheap := &scriptedModel{name: "cheap", replies: []string{bad, bad}}
	strong := &scriptedModel{name: "strong", replies: []string{good}}
	doc := sampleDoc()
	result, err := Pipeline{Model: cheap, Fallback: strong, PagesPerCall: 2, Runner: fakeRunner{}}.Run(context.Background(), "paper.pdf", doc, "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.Calls != 3 || result.Retries != 2 || result.Escalated != 1 || len(result.Questions) != 1 {
		t.Fatalf("result: %+v", result)
	}
	retry := cheap.calls[1].Parts[len(cheap.calls[1].Parts)-1].Text
	if !strings.Contains(retry, "does not exist") || cheap.calls[1].SessionID != "session-1" {
		t.Fatalf("retry did not explain the problem: %q", retry)
	}
	var images int
	for _, part := range cheap.calls[0].Parts {
		if part.Image != nil {
			images++
		}
	}
	if images != 2 {
		t.Fatalf("sent %d page images", images)
	}
	if got := len(result.Questions[0].Choices); got != 2 || result.Questions[0].Choices[1].Text != "Carbon dioxide C. Nitrogen" {
		t.Fatalf("choices: %+v", result.Questions[0].Choices)
	}
}

func TestPipelineFailsWhenNoModelSucceeds(t *testing.T) {
	cheap := &scriptedModel{name: "cheap"}
	_, err := Pipeline{Model: cheap, PagesPerCall: 2, Runner: fakeRunner{}}.Run(context.Background(), "paper.pdf", sampleDoc(), "")
	if err == nil {
		t.Fatal("expected an error so the importer can fall back")
	}
}

func TestEstimateCost(t *testing.T) {
	got := EstimateCost("claude-haiku-5-5", Usage{InputTokens: 1_000_000 / 10, OutputTokens: 10_000})
	if got < .0149 || got > .0151 {
		t.Fatalf("cost %f", got)
	}
}

func TestNumbersFollowThePrintedLabelAboveEachQuestion(t *testing.T) {
	doc := &extraction.Document{Pages: []extraction.Page{
		page(1, line(5, "Question", "#:", "41"), line(8, "Children", "of", "(0,", "0)?"),
			line(10, "Question", "#:", "42"), line(30, "Children", "of", "(0,", "1)?"), line(50, "Question", "#:", "43")),
		page(2, line(10, "Children", "of", "(0,", "2)?")),
	}}
	a := newAssembler(doc)
	// The model numbered later questions with the label printed below them,
	// leaving a gap after 41.
	a.add(rawStructure{Questions: []rawQuestion{
		{Number: "41", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:2"}}},
		{Number: "43", Stem: []rawBlock{{Kind: "text", From: "1:4", To: "1:4"}}},
		{Number: "44", Stem: []rawBlock{{Kind: "text", From: "2:1", To: "2:1"}}},
	}, Ignored: []rawRange{{From: "1:1", To: "1:1"}, {From: "1:3", To: "1:3"}, {From: "1:5", To: "1:5"}}}, 1)
	a.finish()
	if a.questions[1].Number != "42" || a.questions[2].Number != "43" {
		t.Fatalf("numbers %q %q", a.questions[1].Number, a.questions[2].Number)
	}
	for _, issue := range a.issues {
		if issue.Severity == "critical" {
			t.Fatalf("unexpected critical issue: %s", issue.Reason)
		}
	}
}

func TestCorrectNumberingIsLeftAlone(t *testing.T) {
	doc := &extraction.Document{Pages: []extraction.Page{
		page(1, line(10, "Question", "#:", "1"), line(30, "First?"), line(50, "____"), line(70, "Question", "#:", "2"), line(90, "Second?")),
	}}
	a := newAssembler(doc)
	// The second stem sweeps in the separator above its label.
	a.add(rawStructure{Questions: []rawQuestion{
		{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:2"}}},
		{Number: "2", Stem: []rawBlock{{Kind: "text", From: "1:3", To: "1:5"}}},
	}, Ignored: []rawRange{{From: "1:1", To: "1:1"}}}, 1)
	a.finish()
	if a.questions[1].Number != "2" {
		t.Fatalf("number changed to %q", a.questions[1].Number)
	}
}

func TestRepeatedQuestionsFromTheNextPageAreMerged(t *testing.T) {
	doc := sampleDoc()
	a := newAssembler(doc)
	a.add(rawStructure{Questions: []rawQuestion{
		{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}}},
		{Number: "2", Stem: []rawBlock{{Kind: "text", From: "2:5", To: "2:5"}}},
	}}, 1)
	a.add(rawStructure{Questions: []rawQuestion{
		{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}}},
		{Number: "2", Stem: []rawBlock{{Kind: "text", From: "2:5", To: "2:5"}}},
	}}, 2)
	a.finish()
	if len(a.questions) != 2 {
		t.Fatalf("got %d questions", len(a.questions))
	}
}

func TestCleanAnswer(t *testing.T) {
	for in, want := range map[string]string{"6\n.": "6", "0.86 .": "0.86", "0.88": "0.88", "2 leaf nodes": "2 leaf nodes"} {
		if got := cleanAnswer(in); got != want {
			t.Errorf("cleanAnswer(%q) = %q, want %q", in, got, want)
		}
	}
}

type refusingModel struct{ calls int }

func (m *refusingModel) Name() string { return "limited" }

func (m *refusingModel) Call(context.Context, Request) (Reply, error) {
	m.calls++
	return Reply{}, ErrUnavailable
}

func TestUsageLimitStopsWithoutRetrying(t *testing.T) {
	limited := &refusingModel{}
	_, err := Pipeline{Model: limited, Fallback: limited, PagesPerCall: 2, Runner: fakeRunner{}}.Run(context.Background(), "paper.pdf", sampleDoc(), "")
	if !errors.Is(err, ErrUnavailable) || limited.calls != 1 {
		t.Fatalf("err %v after %d calls", err, limited.calls)
	}
}

// Question 1's marks line sits on the next page after its notes, where the
// model did not claim it; the assembler reads it from the page.
func TestMissingMarksReadFromPrintedWeight(t *testing.T) {
	doc := sampleDoc()
	out := rawStructure{
		Questions: []rawQuestion{
			{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}},
				Choices: []rawChoice{{Label: "A", From: "1:4", To: "1:4", Correct: "unknown"}, {Label: "B", From: "1:5", To: "1:5", Correct: "unknown"}, {Label: "C", From: "2:1", To: "2:1", Correct: "unknown"}}},
			{Number: "2", Stem: []rawBlock{{Kind: "text", From: "2:5", To: "2:5"}}, Marks: "1"},
		},
		Ignored: []rawRange{{From: "1:1", To: "1:1"}, {From: "2:2", To: "2:4"}, {From: "2:6", To: "2:6"}},
	}
	a := newAssembler(doc)
	a.add(out, 1)
	a.finish()
	if got := a.questions[0].Marks; got != "2.0" {
		t.Fatalf("question 1 marks = %q, want 2.0", got)
	}
	if got := a.questions[1].Marks; got != "1" {
		t.Fatalf("question 2 marks changed to %q", got)
	}
}

func TestStudentBlocksDropAnswerLeaks(t *testing.T) {
	q := Question{
		Blocks: []Block{
			{Kind: "text", Text: "Players alternate turns removing sticks from the piles.\nWhat is the value of state (1, 2)?", Region: -1},
			{Kind: "text", Text: "[Question Group: Game Tree &Minimax]\nWhat is the value of state (1, 2)?\n✓A. -1\nB. 0\nItem Weight: 0.5\nQuestion #: 50", Region: -1},
		},
		Choices: []Choice{{Label: "A", Text: "-1"}, {Label: "B", Text: "0"}},
	}
	got := blocksText(studentBlocks(q))
	if got != "Players alternate turns removing sticks from the piles.\nWhat is the value of state (1, 2)?" {
		t.Fatalf("student text = %q", got)
	}
	kept := Question{Blocks: []Block{{Kind: "text", Text: "Which statements are true?\nI. Heaps are trees\nII. Stacks are FIFO", Region: -1}},
		Choices: []Choice{{Label: "A", Text: "I only"}}}
	if got := blocksText(studentBlocks(kept)); got != "Which statements are true?\nI. Heaps are trees\nII. Stacks are FIFO" {
		t.Fatalf("ordinary statements were dropped: %q", got)
	}
}

func TestParagraphsJoinWrappedLines(t *testing.T) {
	at := func(top, right float64, words ...string) extraction.Line {
		l := line(top, words...)
		l.Box = extraction.Box{Left: 50, Top: top, Right: right, Bottom: top + 12}
		return l
	}
	doc := &extraction.Document{Pages: []extraction.Page{page(1,
		at(10, 560, "Some", "of", "these"),
		at(24, 560, "lights", "are", "on.", "You", "may:"),
		at(38, 300, "1.Move", "left."),
		at(52, 560, "2.Stay", "in", "the", "room"),
		at(66, 200, "and", "wait."),
		at(100, 560, "A", "new", "paragraph."),
	)}}
	a := newAssembler(doc)
	refs := []lineRef{{1, 1}, {1, 2}, {1, 3}, {1, 4}, {1, 5}, {1, 6}}
	want := "Some of these lights are on. You may:\n1.Move left.\n2.Stay in the room and wait.\nA new paragraph."
	if got := a.paragraphs(refs); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestParagraphsJoinPiecesOfOneRow(t *testing.T) {
	at := func(left, right float64, words ...string) extraction.Line {
		l := line(100, words...)
		l.Box = extraction.Box{Left: left, Top: 100, Right: right, Bottom: 112}
		return l
	}
	doc := &extraction.Document{Pages: []extraction.Page{page(1,
		at(50, 300, "into", "the", "blanks:", "["),
		at(310, 316, "1"),
		at(316, 318, ","),
		at(328, 334, "2"),
		at(334, 340, "]"),
	)}}
	a := newAssembler(doc)
	got := a.paragraphs([]lineRef{{1, 1}, {1, 2}, {1, 3}, {1, 4}, {1, 5}})
	if got != "into the blanks: [ 1, 2]" {
		t.Fatalf("got %q", got)
	}
}

// The model lists two text lines and then two pictures, but each picture is
// printed after one of the lines.
func TestStemKeepsPicturesInPrintedOrder(t *testing.T) {
	doc := &extraction.Document{Pages: []extraction.Page{page(1,
		line(10, "Given", "the", "point"),
		line(100, "and", "the", "boundary"),
		line(200, "What", "is", "the", "distance?"),
	)}}
	doc.Pages[0].Visuals = []extraction.Visual{
		{Kind: "figure", Box: extraction.Box{Left: 50, Top: 30, Right: 200, Bottom: 80}},
		{Kind: "figure", Box: extraction.Box{Left: 50, Top: 120, Right: 200, Bottom: 180}},
	}
	a := newAssembler(doc)
	blocks, _, _ := a.blocks([]rawBlock{
		{Kind: "text", From: "1:1", To: "1:3"},
		{Kind: "region", Region: "1:R1"},
		{Kind: "region", Region: "1:R2"},
	})
	var order []string
	for _, b := range blocks {
		if b.Kind == "text" {
			order = append(order, b.Text)
		} else {
			order = append(order, fmt.Sprintf("R%d", b.Region+1))
		}
	}
	if got := strings.Join(order, " | "); got != "Given the point | R1 | and the boundary | R2 | What is the distance?" {
		t.Fatalf("order: %s", got)
	}
}

func TestChoicePictureKeepsItsPlaceInTheText(t *testing.T) {
	doc := &extraction.Document{Pages: []extraction.Page{page(1,
		line(10, "Which", "is", "true?"),
		line(40, "C.", "The", "SVM", "allows", "for", "the"),
		line(80, "parameters", "to", "be", "combined."),
	)}}
	doc.Pages[0].Visuals = []extraction.Visual{{Kind: "figure", Box: extraction.Box{Left: 60, Top: 55, Right: 70, Bottom: 70}}}
	a := newAssembler(doc)
	a.add(rawStructure{Questions: []rawQuestion{{Number: "7", Stem: []rawBlock{{Kind: "text", From: "1:1", To: "1:1"}},
		Choices: []rawChoice{{Label: "C", From: "1:2", To: "1:3", Region: "1:R1", Correct: "unknown"}}}}}, 1)
	c := a.questions[0].Choices[0]
	if c.Text != "The SVM allows for the parameters to be combined." || len(c.Blocks) != 3 ||
		c.Blocks[0].Text != "The SVM allows for the" || c.Blocks[1].Kind != "figure" || c.Blocks[2].Text != "parameters to be combined." {
		t.Fatalf("choice: %+v", c)
	}
}

func TestGarbledTextFindsBrokenEquationFonts(t *testing.T) {
	for text, want := range map[string]bool{
		"the model is ℎ_{\"} (𝑥) = w_{#}𝑥_{#} + 𝑤_{$}𝑥_{$}.": true,
		"𝑥^{(#)} = [1,1]^{+} , 𝛼_{#} = 1.0":                  true,
		"where � are training points":                        true,
		"𝑥^{(1)} = [1,1]^{T}":                                false,
		"time spent on a website (𝑥₁)":                       false,
		"MD(a,b) =|x_{a}−x_{b}|":                             false,
		"Fill in [ 1 , 2 ]^{T}":                              false,
	} {
		if got := garbledText(text); got != want {
			t.Errorf("garbledText(%q) = %v, want %v", text, got, want)
		}
	}
}

// A "Solution" heading starts a worked solution; it ends at the next line
// the model placed in a question, whatever its numbering looks like.
func TestSolutionEndsAtNextQuestionText(t *testing.T) {
	doc := &extraction.Document{Pages: []extraction.Page{page(1,
		line(10, "4A.", "Which", "is", "true?"),
		line(30, "A.", "Yes"),
		line(50, "Solution"),
		line(200, "5B.", "You", "are", "given", "the", "following", "data", "set"),
	)}}
	doc.Pages[0].Visuals = []extraction.Visual{
		{Kind: "figure", Box: extraction.Box{Left: 50, Top: 70, Right: 300, Bottom: 180}},
		{Kind: "table", Box: extraction.Box{Left: 50, Top: 220, Right: 300, Bottom: 300}},
	}
	a := newAssembler(doc)
	a.add(rawStructure{Questions: []rawQuestion{
		{Number: "4A", Stem: []rawBlock{{Kind: "text", From: "1:1", To: "1:1"}},
			Choices: []rawChoice{{Label: "A", From: "1:2", To: "1:2", Correct: "unknown"}}, Explanation: []rawBlock{{Kind: "region", Region: "1:R1"}}},
		{Number: "5B", Stem: []rawBlock{{Kind: "text", From: "1:4", To: "1:4"}, {Kind: "region", Region: "1:R2"}, {Kind: "region", Region: "1:R1"}}},
	}, Ignored: []rawRange{{From: "1:3", To: "1:3"}}}, 1)
	a.finish()
	var kept []int
	for _, b := range a.questions[1].Blocks {
		if b.Kind != "text" {
			kept = append(kept, b.Region)
		}
	}
	if len(kept) != 1 || kept[0] != 1 {
		t.Fatalf("5B kept regions %v; want only the data table", kept)
	}
}

// The PDF lists the page header after the solution, and the table touches
// the sentence above it; the sentence still decides.
func TestSolutionStateUsesLinePrintedAbove(t *testing.T) {
	doc := &extraction.Document{Pages: []extraction.Page{
		page(1, line(10, "6A.", "Which?"), line(30, "Solution"), line(50, "6A.", "B", "because")),
		page(2,
			line(60, "Consider", "the", "following", "dataset:"),
			line(200, "7A.", "Which", "points?"),
			line(10, "CS2109S", "Final", "Assessment"),
		),
	}}
	doc.Pages[1].Visuals = []extraction.Visual{{Kind: "table", Box: extraction.Box{Left: 50, Top: 69, Right: 300, Bottom: 150}}}
	a := newAssembler(doc)
	a.add(rawStructure{
		Questions: []rawQuestion{{Number: "6A", Stem: []rawBlock{{Kind: "text", From: "1:1", To: "1:1"}}, Explanation: []rawBlock{{Kind: "text", From: "1:3", To: "1:3"}}},
			{Number: "7A", ContextKey: "Perceptron", Stem: []rawBlock{{Kind: "text", From: "2:2", To: "2:2"}}}},
		Contexts: []rawContext{{Key: "Perceptron", Blocks: []rawBlock{{Kind: "text", From: "2:1", To: "2:1"}, {Kind: "region", Region: "2:R1"}}}},
		Ignored:  []rawRange{{From: "1:2", To: "1:2"}, {From: "2:3", To: "2:3"}},
	}, 1)
	a.finish()
	if !hasCrop(a.questions[1].Blocks) {
		t.Fatalf("7A lost its data table: %+v", a.questions[1].Blocks)
	}
}

func TestPrintedMarksOverrideTheModel(t *testing.T) {
	doc := sampleDoc()
	out := rawStructure{
		Questions: []rawQuestion{
			{Number: "1", Stem: []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}}, Marks: "4",
				Choices: []rawChoice{{Label: "A", From: "1:4", To: "1:4", Correct: "unknown"}, {Label: "B", From: "1:5", To: "1:5", Correct: "unknown"}, {Label: "C", From: "2:1", To: "2:1", Correct: "unknown"}}},
			{Number: "2", Stem: []rawBlock{{Kind: "text", From: "2:5", To: "2:5"}}, Marks: "1"},
		},
		Ignored: []rawRange{{From: "1:1", To: "1:1"}, {From: "2:2", To: "2:4"}, {From: "2:6", To: "2:6"}},
	}
	a := newAssembler(doc)
	a.add(out, 1)
	a.finish()
	if got := a.questions[0].Marks; got != "2.0" {
		t.Fatalf("marks = %q, want the printed 2.0", got)
	}
}

func TestStudentBlocksDropLowercaseWrappedOptionCopies(t *testing.T) {
	q := Question{
		Blocks: []Block{{Kind: "text", Text: "Which models fit? Select all that apply.\na. A single neuron.\nc. Two layers with identity in the first\nlayer and sigmoid in the second.\nd. None of the above.", Region: -1}},
		Choices: []Choice{{Label: "A", Text: "A single neuron."}, {Label: "C", Text: "Two layers with identity in the first layer and sigmoid in the second."},
			{Label: "D", Text: "None of the above."}},
	}
	if got := blocksText(studentBlocks(q)); got != "Which models fit? Select all that apply." {
		t.Fatalf("student text = %q", got)
	}
}

func TestAnswerKeyOnALaterBatchMarksTheQuestion(t *testing.T) {
	doc := &extraction.Document{Version: "test", Pages: []extraction.Page{
		page(1, line(10, "2B.", "Which", "fixes", "help?"), line(30, "a.", "More", "data"), line(50, "b.", "Less", "data"), line(70, "c.", "Regularise")),
		page(2, line(10, "Answers"), line(30, "2B.", "a,", "c"), line(50, "More", "data", "reduces", "variance.")),
	}}
	a := newAssembler(doc)
	a.add(rawStructure{Questions: []rawQuestion{{Number: "2B", Stem: []rawBlock{{Kind: "text", From: "1:1", To: "1:1"}},
		Choices: []rawChoice{{Label: "a", From: "1:2", To: "1:2", Correct: "unknown"}, {Label: "b", From: "1:3", To: "1:3", Correct: "unknown"}, {Label: "c", From: "1:4", To: "1:4", Correct: "unknown"}}}}}, 1)
	out := rawStructure{AnswerKeys: []rawAnswerKey{{Number: "2B", Correct: "a, c", Answer: []rawBlock{{Kind: "text", From: "2:2", To: "2:2"}},
		Explanation: []rawBlock{{Kind: "text", From: "2:3", To: "2:3"}}}}, Ignored: []rawRange{{From: "2:1", To: "2:1"}}}
	if problems := checkChunk(doc, []int{2}, out); len(problems) != 0 {
		t.Fatalf("answer key rejected: %v", problems)
	}
	a.add(out, 2)
	q := a.questions[0]
	var correct []string
	for _, c := range q.Choices {
		if c.Correct != nil && *c.Correct {
			correct = append(correct, c.Label)
		}
	}
	if strings.Join(correct, ",") != "A,C" || q.Explanation != "More data reduces variance." {
		t.Fatalf("correct = %v, explanation = %q", correct, q.Explanation)
	}
}

func TestRepeatedQuestionKeepsTheLaterCopysAnswer(t *testing.T) {
	doc := sampleDoc()
	a := newAssembler(doc)
	stem := []rawBlock{{Kind: "text", From: "1:2", To: "1:3"}}
	a.add(rawStructure{Questions: []rawQuestion{{Number: "1", Stem: stem, Choices: []rawChoice{{Label: "A", From: "1:4", To: "1:4", Correct: "unknown"}}}}}, 1)
	a.add(rawStructure{Questions: []rawQuestion{{Number: "1", Stem: stem, Choices: []rawChoice{{Label: "A", From: "1:4", To: "1:4", Correct: "yes"}}}}}, 2)
	if c := a.questions[0].Choices[0].Correct; c == nil || !*c {
		t.Fatalf("the later copy's answer was lost")
	}
}

func TestUnknownContextKeyFallsBackToTheSection(t *testing.T) {
	a := newAssembler(sampleDoc())
	a.contexts["sensor data"] = []Block{{Kind: "text", Text: "Readings: 20.2, 55.7", Region: -1}}
	a.questions = []Question{{Number: "10A", Topic: "Part 10"}, {Number: "10C", Topic: "Part 10"}}
	a.pending = []pendingContext{{0, "sensor data"}, {1, "part 10 scenario"}}
	a.attachContexts()
	if got := blocksText(a.questions[1].Blocks); got != "Readings: 20.2, 55.7" {
		t.Fatalf("10C blocks = %q", got)
	}
}

func TestDecodeStructureReadsListsSentAsStrings(t *testing.T) {
	out, err := decodeStructure([]byte(`{"questions": "[{\"number\": \"1\"}]", "ignored": []}`))
	if err != nil || len(out.Questions) != 1 || out.Questions[0].Number != "1" {
		t.Fatalf("out = %+v, err = %v", out, err)
	}
	if _, err := decodeStructure([]byte(`{"questions": "not json"}`)); err == nil {
		t.Fatal("expected an error for a field that is not a list")
	}
}

func TestPageNumbersAreLeftOutOfText(t *testing.T) {
	doc := &extraction.Document{Version: "test", Pages: []extraction.Page{
		page(1, line(700, "Which", "model", "fits"), line(780, "17")),
		page(2, line(20, "all", "six", "points?")),
	}}
	a := newAssembler(doc)
	stem, _, _ := a.blocks([]rawBlock{{Kind: "text", From: "1:1", To: "2:1"}})
	if got := blocksText(stem); strings.Contains(got, "17") {
		t.Fatalf("stem = %q", got)
	}
}

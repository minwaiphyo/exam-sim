package structure

// This file turns checked submissions into questions. The model only gives
// line and region ids; the assembler copies the PDF text and pictures they
// name.

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

type pendingContext struct {
	question int
	key      string
}

type assembler struct {
	doc *extraction.Document
	// texts holds each line's text, by page and line, computed once.
	texts     [][]string
	questions []Question
	issues    []Issue
	// contexts holds shared material by key; pending lists the questions
	// that use it, attached once every batch is in.
	contexts map[string][]Block
	pending  []pendingContext
	// used marks lines placed anywhere and regions marks regions attached
	// anywhere; what is left over is flagged for review.
	used    map[lineRef]bool
	regions map[[2]int]bool
	// questionLines holds the lines the model placed in a question's text,
	// options or shared material. A worked solution ends at the first one.
	questionLines map[lineRef]bool
	// solution marks regions printed inside a worked solution or notes.
	solution map[[2]int]bool
	// brokenMaths is set when some line's maths came out garbled, so every
	// line with maths letters in the paper is suspect.
	brokenMaths bool
}

func newAssembler(doc *extraction.Document) *assembler {
	a := &assembler{doc: doc, contexts: map[string][]Block{}, used: map[lineRef]bool{}, regions: map[[2]int]bool{}, questionLines: map[lineRef]bool{}}
	for _, page := range doc.Pages {
		texts := make([]string, len(page.Lines))
		for i, line := range page.Lines {
			texts[i] = strings.TrimSpace(line.Text())
		}
		a.texts = append(a.texts, texts)
	}
	a.brokenMaths = brokenMaths(doc)
	return a
}

func (a *assembler) issue(page int, severity, format string, args ...any) {
	a.issues = append(a.issues, Issue{Page: max(page, 1), Severity: severity, Reason: fmt.Sprintf(format, args...)})
}

func (a *assembler) lineText(r lineRef) string {
	return a.texts[r.page-1][r.line-1]
}

// pageNumberLine reports a page number printed at the top or foot of a page,
// which a range crossing a page break can sweep in.
func (a *assembler) pageNumberLine(r lineRef) bool {
	page := a.doc.Pages[r.page-1]
	box := page.Lines[r.line-1].Box
	return pageNumber.MatchString(a.lineText(r)) && (box.Bottom < page.Height*0.1 || box.Top > page.Height*0.9)
}

// add takes one batch's checked submission. Each reported question is one
// of three cases:
//   - a new question;
//   - a question the previous batch also reported, because it sits on the
//     page both batches saw: the first copy keeps it and gains what it lacks;
//   - the rest of the previous batch's last question (continues_previous).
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
		a.noteQuestionBlocks(c.Blocks)
		key := normalKey(c.Key)
		if _, exists := a.contexts[key]; !exists {
			a.contexts[key] = blocks
		}
	}
	for _, raw := range out.Questions {
		stem, first, last := a.blocks(raw.Stem)
		stem = a.fillGap(stem, raw, referenced)
		a.noteQuestionBlocks(raw.Stem)
		for _, c := range raw.Choices {
			a.noteQuestionLines(c.From, c.To)
		}
		answer, aFirst, aLast := a.blocks(raw.Answer)
		explanation, eFirst, eLast := a.blocks(raw.Explanation)
		var choices []Choice
		for _, c := range raw.Choices {
			choice, refs := a.buildChoice(c)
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
			mergeInto(q, stem, choices)
			if q.Marks == "" {
				q.Marks = cleanMarks(raw.Marks)
			}
			if q.Explanation == "" {
				q.Explanation, q.ExplanationBlocks = blocksText(explanation), explanation
			}
			if q.ModelAnswer == "" {
				q.ModelAnswer = cleanAnswer(blocksText(answer))
			}
			q.MultiSelect = q.MultiSelect || raw.MultiSelect
			q.LastPage = max(q.LastPage, last)
			continue
		}
		if raw.ContinuesPrevious {
			if len(a.questions) == 0 {
				a.issue(first, "warning", "Page %d starts with content that continues an earlier question, but no earlier question was found.", first)
				continue
			}
			q := &a.questions[len(a.questions)-1]
			mergeInto(q, stem, choices)
			q.ModelAnswer = cleanAnswer(q.ModelAnswer + "\n" + blocksText(answer))
			q.ExplanationBlocks = append(q.ExplanationBlocks, explanation...)
			q.Explanation = strings.TrimSpace(q.Explanation + "\n" + blocksText(explanation))
			q.LastPage = max(q.LastPage, last)
			if q.Marks == "" {
				q.Marks = cleanMarks(raw.Marks)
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
	for _, k := range out.AnswerKeys {
		a.addAnswerKey(k, firstPage)
	}
}

// addAnswerKey gives an earlier question the answer printed apart from it,
// as in an "Answers" section after a group of questions.
func (a *assembler) addAnswerKey(k rawAnswerKey, page int) {
	number := strings.TrimSpace(k.Number)
	answer, _, _ := a.blocks(k.Answer)
	explanation, _, _ := a.blocks(k.Explanation)
	i := slices.IndexFunc(a.questions, func(q Question) bool { return q.Number == number })
	if i < 0 {
		a.issue(page, "warning", "An answer for question %s was found, but not the question. Check nothing is missing.", number)
		return
	}
	q := &a.questions[i]
	labels := map[string]bool{}
	for _, label := range strings.FieldsFunc(strings.ToUpper(k.Correct), func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '/' }) {
		labels[label] = true
	}
	if slices.ContainsFunc(q.Choices, func(c Choice) bool { return labels[c.Label] }) {
		for j := range q.Choices {
			correct := labels[q.Choices[j].Label]
			q.Choices[j].Correct = &correct
		}
	}
	if q.ModelAnswer == "" {
		q.ModelAnswer = cleanAnswer(blocksText(answer))
	}
	q.ExplanationBlocks = append(q.ExplanationBlocks, explanation...)
	q.Explanation = strings.TrimSpace(q.Explanation + "\n" + blocksText(explanation))
	q.LastPage = max(q.LastPage, page)
}

// buildChoice copies an option's text from its lines and reads the label
// and any tick from the printed prefix. A picture printed with the option
// becomes its blocks, in printed order with the text around it.
func (a *assembler) buildChoice(c rawChoice) (Choice, []lineRef) {
	refs, _ := expand(a.doc, c.From, c.To)
	for _, r := range refs {
		a.used[r] = true
	}
	joined := a.joinLines(refs)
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
		choice.Blocks = a.choicePicture(refs, Block{Kind: a.doc.Pages[page-1].Visuals[index].Kind, Page: page, Region: index})
	}
	if ticked {
		yes := true
		choice.Correct = &yes
	} else if c.Correct != "unknown" {
		value := c.Correct == "yes"
		choice.Correct = &value
	}
	return choice, refs
}

// choicePicture places an option's picture after its text, or between the
// lines it is printed between, as in "for the [w] parameters".
func (a *assembler) choicePicture(refs []lineRef, picture Block) []Block {
	top := a.doc.Pages[picture.Page-1].Visuals[picture.Region].Box.Top
	lines := a.doc.Pages[picture.Page-1].Lines
	for i := 1; i < len(refs); i++ {
		prev, next := refs[i-1], refs[i]
		if prev.page != picture.Page || next.page != picture.Page || lines[prev.line-1].Box.Top >= top || top >= lines[next.line-1].Box.Top {
			continue
		}
		head := a.joinLines(refs[:i])
		if m := choicePrefix.FindStringSubmatch(head); m != nil {
			head = head[len(m[0]):]
		}
		return []Block{{Kind: "text", Text: strings.TrimSpace(head), Region: -1}, picture, {Kind: "text", Text: a.joinLines(refs[i:]), Region: -1}}
	}
	return []Block{picture}
}

func (a *assembler) joinLines(refs []lineRef) string {
	text := make([]string, len(refs))
	for i, r := range refs {
		text[i] = a.lineText(r)
	}
	return strings.Join(text, " ")
}

// mergeInto adds to q the blocks and options it does not have yet, for a
// question two batches both reported or that continues onto a new batch.
func mergeInto(q *Question, stem []Block, choices []Choice) {
	for _, b := range stem {
		if !containsBlock(q.Blocks, b) {
			q.Blocks = append(q.Blocks, b)
		}
	}
	for _, c := range choices {
		i := slices.IndexFunc(q.Choices, func(x Choice) bool { return x.Label == c.Label })
		switch {
		case i < 0:
			q.Choices = append(q.Choices, c)
		case q.Choices[i].Correct == nil:
			// The later copy may have seen the answer printed after it.
			q.Choices[i].Correct = c.Correct
		}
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
	for _, k := range out.AnswerKeys {
		addBlocks(k.Answer)
		addBlocks(k.Explanation)
	}
	for _, r := range append(append([]rawRange{}, out.Ignored...), out.Earlier...) {
		addRange(r.From, r.To)
	}
	return seen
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
				if !bulletOnly(a.lineText(r)) && !a.pageNumberLine(r) {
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

func (a *assembler) markRegion(page, index int) {
	a.regions[[2]int{page, index}] = true
	for i, line := range a.doc.Pages[page-1].Lines {
		if extraction.InRegion(line.Box, a.doc.Pages[page-1].Visuals[index].Box) {
			a.used[lineRef{page, i + 1}] = true
		}
	}
}

// noteQuestionBlocks records the text lines of question or shared material.
func (a *assembler) noteQuestionBlocks(blocks []rawBlock) {
	for _, b := range blocks {
		if b.Kind != "region" {
			a.noteQuestionLines(b.From, b.To)
		}
	}
}

// noteQuestionLines records the lines of question text, options or shared
// material the model pointed at.
func (a *assembler) noteQuestionLines(from, to string) {
	refs, _ := expand(a.doc, from, to)
	for _, r := range refs {
		a.questionLines[r] = true
	}
}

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

func blocksText(blocks []Block) string {
	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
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

func hasCrop(blocks []Block) bool {
	for _, b := range blocks {
		if b.Kind != "text" {
			return true
		}
	}
	return false
}

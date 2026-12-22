package structure

// This file runs once every batch is assembled. It repairs mistakes a model
// makes near batch boundaries, keeps answers and worked solutions away from
// students, and flags anything a reviewer should check.

import (
	"sort"
	"strconv"
	"strings"

	"github.com/minwaiphyo/exam-sim/api/internal/extraction"
)

// finish runs the steps that need the whole paper, once every batch is in.
func (a *assembler) finish() {
	a.correctNumbers()
	a.fillMissingMarks()
	a.attachContexts()
	a.dropSolutionFigures()
	a.inheritFigures()
	for i := range a.questions {
		a.questions[i].Blocks = studentBlocks(a.questions[i])
	}
	a.checkQuestions()
	a.checkLeftovers()
	sort.SliceStable(a.issues, func(i, j int) bool { return a.issues[i].Page < a.issues[j].Page })
}

// attachContexts puts shared material, such as a scenario or data table, at
// the top of every question that uses it.
func (a *assembler) attachContexts() {
	// Batches sometimes name the same material differently, so a key that
	// was never defined falls back to the material of the question's section.
	sectionKey := map[string]string{}
	for _, p := range a.pending {
		q := &a.questions[p.question]
		key := p.key
		if _, ok := a.contexts[key]; !ok && sectionKey[q.Topic] != "" {
			key = sectionKey[q.Topic]
			a.issue(q.FirstPage, "warning", "Question %s was given the shared material of its section, %q. Check it is the right one.", q.Number, q.Topic)
		}
		blocks, ok := a.contexts[key]
		if !ok {
			a.issue(q.FirstPage, "warning", "Question %s refers to shared material that was not found. Check that it shows everything a student needs.", q.Number)
			continue
		}
		if q.Topic != "" {
			sectionKey[q.Topic] = key
		}
		q.Blocks = append(append([]Block{}, blocks...), q.Blocks...)
	}
}

// dropSolutionFigures keeps figures printed inside a worked solution out of
// every question. They are known only once every batch has said where its
// questions are.
func (a *assembler) dropSolutionFigures() {
	a.solution = a.solutionRegions()
	warned := map[[2]int]bool{}
	for i := range a.questions {
		q := &a.questions[i]
		q.Blocks = a.withoutSolutionRegions(q.Blocks, q.Number, warned)
	}
}

// inheritFigures gives a question that points back at "this tree" or "the
// table above" the figures of the question before it, in the same topic.
func (a *assembler) inheritFigures() {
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
}

// checkQuestions flags numbering gaps and repeats, odd options and empty
// prompts, and marks a question multiple-select when several options are
// correct.
func (a *assembler) checkQuestions() {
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
		for j, c := range q.Choices {
			if c.Label != string(rune('A'+j)) {
				a.issue(q.FirstPage, "warning", "Question %s: the answer options are not labelled A, B, C in order.", q.Number)
				break
			}
		}
		correct := 0
		for _, c := range q.Choices {
			if c.Correct != nil && *c.Correct {
				correct++
			}
		}
		if correct > 1 {
			q.MultiSelect = true
		}
		if strings.TrimSpace(blocksText(q.Blocks)) == "" && !hasCrop(q.Blocks) {
			a.issue(q.FirstPage, "critical", "Question %s has no prompt text. Check the original page.", q.Number)
		}
	}
}

// checkLeftovers flags lines and figures no question uses, so a reviewer can
// check nothing was lost.
func (a *assembler) checkLeftovers() {
	numbers := map[string]bool{}
	for _, q := range a.questions {
		numbers[q.Number] = true
	}
	for n, page := range a.doc.Pages {
		var missing []string
		looksLikeQuestion := false
		for i := range page.Lines {
			if a.used[lineRef{n + 1, i + 1}] {
				continue
			}
			text := a.lineText(lineRef{n + 1, i + 1})
			if text == "" || a.pageNumberLine(lineRef{n + 1, i + 1}) {
				continue
			}
			if m := printedLabel.FindStringSubmatch(text); m != nil && numbers[m[1]] {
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
}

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

// studentBlocks drops lines a student must not see from the question's text:
// lines with a tick, copies of its own answer options, marks and question
// labels, group titles, and lines repeated word for word. The model
// sometimes points at these when a question is reported by two batches.
func studentBlocks(q Question) []Block {
	options := map[string]string{}
	for _, c := range q.Choices {
		options[c.Label] = c.Text
	}
	seen := map[string]bool{}
	var out []Block
	for _, b := range q.Blocks {
		if b.Kind != "text" {
			out = append(out, b)
			continue
		}
		var kept []string
		// copied is the rest of an option the stem repeats, so its
		// wrapped lines go with it.
		copied := ""
		for _, line := range strings.Split(b.Text, "\n") {
			line = strings.TrimSpace(line)
			if m := choicePrefix.FindStringSubmatch(line); m != nil {
				text, rest := options[strings.ToUpper(m[2]+m[3])], strings.TrimSpace(line[len(m[0]):])
				if text != "" && strings.HasPrefix(text, rest) {
					copied = strings.TrimSpace(strings.TrimPrefix(text, rest))
					continue
				}
			}
			if copied != "" && line != "" && strings.HasPrefix(copied, line) {
				copied = strings.TrimSpace(strings.TrimPrefix(copied, line))
				continue
			}
			copied = ""
			switch {
			case tickLine.MatchString(line), marksLine.MatchString(line), printedLabel.MatchString(line), groupLine.MatchString(line):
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

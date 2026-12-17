package examparse

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var Numbered = regexp.MustCompile(`^(?:([0-9]{1,4})[.)]|\(([0-9]{1,4})\)|(?i:Q(?:uestion)?)[ \t]*([0-9]{1,4})[.:)]?)[ \t]+(.+)$`)
var choice = regexp.MustCompile(`^(?:-\s+)?(?:([A-Fa-f])[.)]|\(([A-Fa-f])\))[ \t]+(.+)$`)

type Choice struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type Question struct {
	Number   string   `json:"number"`
	Prompt   string   `json:"prompt"`
	Page     int      `json:"page"`
	LastPage int      `json:"-"`
	Choices  []Choice `json:"choices"`
}

type RegionIssue struct {
	Page   int    `json:"page"`
	Reason string `json:"reason"`
}

// Parse preserves evidence of pages whose question boundaries are unknown.
func Parse(pages []string) ([]Question, []RegionIssue, error) {
	var questions []Question
	var issues []RegionIssue
	var current *Question
	sectionBoundary := false
	for page, text := range pages {
		foundOnPage := false
		continued := false
		for input := range strings.SplitSeq(text, "\n") {
			line := strings.TrimSpace(input)
			if line == "" {
				continue
			}
			if isSectionHeading(line) {
				sectionBoundary = true
				continue
			}
			number, prompt := heading(line)
			if number != "" {
				questions = append(questions, Question{Number: number, Prompt: prompt, Page: page + 1, LastPage: page + 1})
				current = &questions[len(questions)-1]
				foundOnPage = true
				sectionBoundary = false
				continue
			}
			if current == nil || sectionBoundary {
				continue
			}
			current.LastPage = page + 1
			if !foundOnPage && current.Page != page+1 {
				continued = true
			}
			if label, content := choiceLine(line); label != "" {
				duplicate := false
				for _, option := range current.Choices {
					duplicate = duplicate || option.Label == label
				}
				if !duplicate {
					current.Choices = append(current.Choices, Choice{Label: label, Text: content})
					continue
				}
				issues = append(issues, RegionIssue{Page: page + 1, Reason: "An answer label is repeated and needs review."})
			}
			if n := len(current.Choices); n != 0 {
				current.Choices[n-1].Text += "\n" + line
			} else {
				current.Prompt += "\n" + line
			}
		}
		if strings.TrimSpace(text) != "" && !foundOnPage {
			reason := "The question boundaries on this page could not be established."
			if continued {
				reason = "Confirm whether this page continues the preceding question or contains another question."
			}
			issues = append(issues, RegionIssue{Page: page + 1, Reason: reason})
		}
	}
	if len(questions) > 300 {
		return nil, nil, fmt.Errorf("no usable set of questions was identified")
	}
	for i := range questions {
		q := &questions[i]
		if len(q.Choices) == 1 {
			issues = append(issues, RegionIssue{Page: q.Page, Reason: "Only one answer option was identified. Verify the question and its choices."})
			q.Prompt += "\n" + q.Choices[0].Label + ". " + q.Choices[0].Text
			q.Choices = nil
		}
		if len(q.Choices) > 1 {
			for j, c := range q.Choices {
				if c.Label != string(rune('A'+j)) {
					issues = append(issues, RegionIssue{Page: q.Page, Reason: "The answer-option sequence has a gap or is out of order."})
					break
				}
			}
		}
	}
	if len(issues) > 1 {
		sort.SliceStable(issues, func(i, j int) bool { return issues[i].Page < issues[j].Page })
	}
	return questions, issues, nil
}

func heading(line string) (string, string) {
	if match := Numbered.FindStringSubmatch(line); match != nil {
		return match[1] + match[2] + match[3], match[4]
	}
	return "", ""
}

func choiceLine(line string) (string, string) {
	if match := choice.FindStringSubmatch(line); match != nil {
		return strings.ToUpper(match[1] + match[2]), match[3]
	}
	return "", ""
}

func isSectionHeading(line string) bool {
	lower := strings.ToLower(line)
	return strings.HasPrefix(lower, "section ") && !strings.ContainsAny(lower, "?")
}

package main

import (
	"testing"

	"github.com/minwaiphyo/exam-sim/api/internal/examparse"
)

func TestQuestionPaperParsing(t *testing.T) {
	questions, issues, err := examparse.Parse([]string{
		"Practice paper\n1. What is the capital?\nA. Paris\nB. Lyon",
		"2) Explain your choice.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(questions) != 2 || len(questions[0].Choices) != 2 ||
		questions[0].Choices[1].Label != "B" || questions[1].Page != 2 || len(questions[1].Choices) != 0 {
		t.Fatalf("unexpected extracted questions or issues: %+v, %+v", questions, issues)
	}
	questions, issues, err = examparse.Parse([]string{"", "Unnumbered question"})
	if err != nil || len(questions) != 0 || len(issues) != 1 || issues[0].Page != 2 {
		t.Fatalf("expected the unnumbered page to require review: %+v, %+v, %v", questions, issues, err)
	}
}

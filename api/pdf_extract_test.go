package main

import "testing"

func TestExtractQuestions(t *testing.T) {
	questions, err := extractQuestions([]string{
		"Practice paper\n1. What is the capital?\nA. Paris\nB. Lyon",
		"2) Explain your choice.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(questions) != 2 || len(questions[0].choices) != 2 || questions[0].choices[1].Label != "B" || questions[1].page != 2 || len(questions[1].choices) != 0 {
		t.Fatalf("unexpected extracted questions: %+v", questions)
	}
	fallback, err := extractQuestions([]string{"", "Unnumbered question"})
	if err != nil || len(fallback) != 1 || fallback[0].page != 2 {
		t.Fatalf("unexpected unnumbered result: %+v, %v", fallback, err)
	}
	if _, err := extractQuestions([]string{" ", ""}); err == nil {
		t.Fatal("blank PDFs must fail conversion")
	}
}

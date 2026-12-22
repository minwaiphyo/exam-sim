package main

import (
	"strings"
	"testing"
)

func TestMultipleSelectWording(t *testing.T) {
	for text, want := range map[string]bool{
		"Which components are correct? Select all that apply.": true,
		"Which of the following statement(s) is/are true?":     true,
		"Choose one or more options.":                          true,
		"Which data structure follows LIFO?":                   false,
		"Select one answer.":                                   false,
	} {
		if got := multipleSelectPhrase.MatchString(text); got != want {
			t.Errorf("%q: got %v, want %v", text, got, want)
		}
	}
}

func TestSelectionKeepsOtherContent(t *testing.T) {
	stored := []byte(`{"version":1,"number":"1A","context":"Scenario","choices":{"D":{"blocks":[]}}}`)
	multiple, err := withSelection(stored, true)
	if err != nil || contentSelection(multiple) != "multiple" {
		t.Fatalf("set multiple: %s %v", multiple, err)
	}
	single, err := withSelection(multiple, false)
	if err != nil || contentSelection(single) != "single" {
		t.Fatalf("set single: %s %v", single, err)
	}
	for _, kept := range []string{`"number":"1A"`, `"context":"Scenario"`, `"choices"`} {
		if !strings.Contains(string(single), kept) {
			t.Errorf("lost %s: %s", kept, single)
		}
	}
	if got := selectedChoices(" a ,b,,c "); strings.Join(got, "|") != "a|b|c" {
		t.Errorf("selectedChoices: %v", got)
	}
}

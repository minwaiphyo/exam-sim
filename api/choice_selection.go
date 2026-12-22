package main

import (
	"encoding/json"
	"regexp"
	"strings"
)

// A multiple-choice question is either single-select (one option) or
// multiple-select ("select all that apply"). The mode is kept in the
// question's content as "selection": "multiple"; anything else is single.
//
// A multiple-select answer stores the chosen option ids in option order,
// joined by choiceSeparator. Option ids are UUIDs, which never contain it.
const choiceSeparator = ","

// multipleSelectPhrase matches wording that tells students they may choose
// several options.
var multipleSelectPhrase = regexp.MustCompile(`(?i)select all|all that apply|\bone or more\b|more than one (?:answer|option)|\bis/are\b|statement\(s\)|option\(s\)|answer\(s\)`)

func contentSelection(content []byte) string {
	var stored struct {
		Selection string `json:"selection"`
	}
	if len(content) > 0 && json.Unmarshal(content, &stored) == nil && stored.Selection == "multiple" {
		return "multiple"
	}
	return "single"
}

// selectedChoices splits an answer into the option ids it chooses.
func selectedChoices(value string) []string {
	var ids []string
	for id := range strings.SplitSeq(value, choiceSeparator) {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// withSelection sets a question content's selection mode and keeps every
// other field as stored.
func withSelection(content []byte, multiple bool) ([]byte, error) {
	fields := map[string]any{}
	if len(content) > 0 {
		if err := json.Unmarshal(content, &fields); err != nil {
			return nil, err
		}
	}
	if _, ok := fields["version"]; !ok {
		fields["version"] = 1
	}
	if multiple {
		fields["selection"] = "multiple"
	} else {
		delete(fields, "selection")
	}
	return json.Marshal(fields)
}

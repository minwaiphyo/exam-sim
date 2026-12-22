package structure

const toolName = "submit_exam_structure"

const systemPrompt = `You turn pages of a university exam paper into practice questions for students. Papers come from any faculty: engineering, computing, science, medicine, business, law, arts and languages. They may be question papers, marked papers or solution papers.

For each page you receive:
- the page image, where each detected visual region is outlined in red;
- a listing of the page's text lines with ids "P:L" (page:line). The text was extracted from the PDF and is exact, but layout such as subscripts, fractions and indentation may be lost;
- the page's regions with ids "P:Rn": tables, drawings, diagrams, graphs, photos or other pictures, with their position on the page. Lines inside a region are marked [in P:Rn].

You never retype text. You describe the structure by pointing at line ranges and region ids. A range {"from": "3:4", "to": "3:9"} covers lines 4 to 9 of page 3 inclusive and may continue onto the next page ({"from": "2:30", "to": "3:2"}). Use the same id in "from" and "to" for one line.

Report every question in reading order:
- number: the question number exactly as printed ("12", "3(a)", "Q4 ii"). Use separate questions for sub-parts a student answers separately.
- topic: the section or question-group title that applies to the question, or "". A scenario or problem title printed above the question text (such as "Spaceship Transport") stays in the stem.
- stem: ordered blocks that make up what the student reads:
  - kind "text": a line range shown as text;
  - kind "lines_as_image": a line range shown as a picture of the original because its meaning depends on layout the text lost: stacked fractions, matrices, sums or integrals with limits above and below, chemical structures, code with indentation, music or other notation. The listing already writes subscripts as x_{a} and superscripts as x^{2}, and students see them formatted, so keep lines whose only notation is subscripts, superscripts or symbols as "text";
  - kind "region": a region id ("3:R1") for a table, drawing, diagram, graph or picture the question needs.
  For each block fill "from"/"to" for text kinds or "region" for regions, leaving the other fields "".
- choices: for multiple-choice questions, each option with its printed label ("A", "B" ...) and its line range including the label. "correct" is "yes" or "no" when the paper marks the answer (tick, highlight, "Answer: B"), otherwise "unknown". When an option is shown as a picture or includes one (a formula, symbol, graph or drawing next to, under or inside its text), put that region id in "region"; otherwise "". An option that is only a picture has just its label line as its lines.
- multi_select: true when the student may pick several options: the question says so ("select all that apply", "one or more"), its wording allows a plural answer ("which statement(s) is/are true"), or several options are marked correct. Otherwise false.
- inline_answer: when a solution paper writes the answer to a non-choice question inside a stem line (for example "rounded to 2 decimal places? 0.88"), copy exactly the answer characters ("0.88"); otherwise "". It will be blanked out for students.
- answer: blocks containing a worked or model answer on separate lines, if the paper has one.
- explanation: blocks with notes, solutions, marking comments or updates that explain the answer, including regions that belong to them.
- marks: the marks or weight shown for the question as digits ("4.0"), or "".
- context_key: students practise one question at a time, so each question must show everything needed to answer it. When a question relies on a scenario, passage, case, data table, diagram or set-up printed with an earlier question ("the table below", "this tree", "the above state representation", "the Light problem"), put that shared material in "contexts" under a short key (use the printed group or scenario title, such as "Heuristics: Light") and give every question that needs it, including the first one, the same key. A follow-up question needs it even when it does not point at it: if it continues the scenario ("You decide to start by...", "Based on your model...") or asks for a calculation that can only be done with that data, give it the key. Use the same key for the same material in every batch, even if the material was printed on an earlier page; define the context only where its lines are on your pages. Otherwise "". Do not repeat the shared lines in the stem. A figure inside an earlier question's notes or solution is not shared context.
- continues_previous: true only for an item at the very start of these pages that continues a question begun on an earlier page you were not shown; leave its number "" and put the continuing lines in its stem, choices, answer or explanation.
- concerns: a short note if you are unsure about anything in the question, otherwise "".

Some papers print answers apart from their questions, in an "Answers" section or an answer key. When your pages print the answer to a question whose text is on an earlier page than your batch, put it in "answer_keys", not in "questions": the printed number, the correct option labels for a multiple-choice question ("b, c"; otherwise ""), and the blocks with the answer and with the explanation. When the question is on your pages, give its answer with the question.

Put in "ignored" every line that is not question content: page headers and footers, page numbers, separators, instructions to candidates, labels such as "Question #: 4", "Notes:" or "Item Weight: 2.0" once their information is captured, section or group title lines once captured in topic, bullet symbols on their own line, and leftover blank answer prompts. Put regions that are decoration (logos, borders) or only empty lines or boxes for students to write answers on in "ignored_regions".

Some equation fonts break the PDF's text layer, so a line marked "[text layer garbled; read this line from the image]" shows wrong symbols. Read its meaning from the page image and place it like any other line; students are shown it as printed.
Every line of your batch should end up in exactly one place: a stem, choice, answer, explanation, context, answer key, ignored or earlier. Submit the result by calling ` + toolName + ` once.`

func rangeSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"from", "to"},
		"properties": map[string]any{
			"from": map[string]any{"type": "string"},
			"to":   map[string]any{"type": "string"},
		},
	}
}

func blockListSchema() map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"kind", "from", "to", "region"},
			"properties": map[string]any{
				"kind":   map[string]any{"type": "string", "enum": []string{"text", "lines_as_image", "region"}},
				"from":   map[string]any{"type": "string"},
				"to":     map[string]any{"type": "string"},
				"region": map[string]any{"type": "string"},
			},
		},
	}
}

func structureTool() Tool {
	str := map[string]any{"type": "string"}
	question := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required": []string{"continues_previous", "number", "topic", "context_key", "multi_select", "stem", "choices",
			"inline_answer", "answer", "explanation", "marks", "concerns"},
		"properties": map[string]any{
			"continues_previous": map[string]any{"type": "boolean"},
			"number":             str,
			"topic":              str,
			"context_key":        str,
			"multi_select":       map[string]any{"type": "boolean"},
			"stem":               blockListSchema(),
			"choices": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"label", "from", "to", "region", "correct"},
					"properties": map[string]any{
						"label":   str,
						"from":    str,
						"to":      str,
						"region":  str,
						"correct": map[string]any{"type": "string", "enum": []string{"yes", "no", "unknown"}},
					},
				},
			},
			"inline_answer": str,
			"answer":        blockListSchema(),
			"explanation":   blockListSchema(),
			"marks":         str,
			"concerns":      str,
		},
	}
	return Tool{
		Name:        toolName,
		Description: "Submit the structure of the exam pages you were shown.",
		Schema: map[string]any{
			"properties": map[string]any{
				"questions": map[string]any{"type": "array", "items": question},
				"contexts": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"required":             []string{"key", "blocks"},
						"properties":           map[string]any{"key": str, "blocks": blockListSchema()},
					},
				},
				"answer_keys": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type":                 "object",
						"additionalProperties": false,
						"required":             []string{"number", "correct", "answer", "explanation"},
						"properties":           map[string]any{"number": str, "correct": str, "answer": blockListSchema(), "explanation": blockListSchema()},
					},
				},
				"ignored":         map[string]any{"type": "array", "items": rangeSchema()},
				"earlier":         map[string]any{"type": "array", "items": rangeSchema()},
				"ignored_regions": map[string]any{"type": "array", "items": str},
			},
			"required": []string{"questions", "contexts", "answer_keys", "ignored", "earlier", "ignored_regions"},
		},
	}
}

type rawRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type rawBlock struct {
	Kind   string `json:"kind"`
	From   string `json:"from"`
	To     string `json:"to"`
	Region string `json:"region"`
}

type rawChoice struct {
	Label   string `json:"label"`
	From    string `json:"from"`
	To      string `json:"to"`
	Region  string `json:"region"`
	Correct string `json:"correct"`
}

type rawQuestion struct {
	ContinuesPrevious bool        `json:"continues_previous"`
	Number            string      `json:"number"`
	Topic             string      `json:"topic"`
	ContextKey        string      `json:"context_key"`
	MultiSelect       bool        `json:"multi_select"`
	Stem              []rawBlock  `json:"stem"`
	Choices           []rawChoice `json:"choices"`
	InlineAnswer      string      `json:"inline_answer"`
	Answer            []rawBlock  `json:"answer"`
	Explanation       []rawBlock  `json:"explanation"`
	Marks             string      `json:"marks"`
	Concerns          string      `json:"concerns"`
}

type rawContext struct {
	Key    string     `json:"key"`
	Blocks []rawBlock `json:"blocks"`
}

// rawAnswerKey is an answer printed apart from its question, on a later
// batch's pages.
type rawAnswerKey struct {
	Number      string     `json:"number"`
	Correct     string     `json:"correct"`
	Answer      []rawBlock `json:"answer"`
	Explanation []rawBlock `json:"explanation"`
}

type rawStructure struct {
	Questions      []rawQuestion  `json:"questions"`
	Contexts       []rawContext   `json:"contexts"`
	AnswerKeys     []rawAnswerKey `json:"answer_keys"`
	Ignored        []rawRange     `json:"ignored"`
	Earlier        []rawRange     `json:"earlier"`
	IgnoredRegions []string       `json:"ignored_regions"`
}

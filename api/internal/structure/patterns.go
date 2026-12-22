package structure

// This file holds the patterns the code recognises on a page. When a new
// paper format is not handled, this is usually the place to look.

import "regexp"

// Question numbers and labels.
var (
	// questionStart matches a line that begins a question: "Question 4",
	// "Question #: 4" or "4. Which...".
	questionStart = regexp.MustCompile(`^(?i:question\s*#?\s*:?\s*\d{1,3}\b|q?\d{1,3}\s*[.):]\s+\S)`)
	// printedLabel reads a label line on its own: "Question 12",
	// "Question #: 12" or "Q12".
	printedLabel = regexp.MustCompile(`^(?i:question\s*(?:no\.?|number)?\s*#?\s*:?\s*|q\s*)(\d{1,3})\s*[.:)]?$`)
	// leadingNumber takes the number from "12", "3(a)" or "Q4 ii".
	leadingNumber = regexp.MustCompile(`^\D*?(\d+)`)
	// groupLine matches a group title such as "[Question Group: Search]".
	groupLine = regexp.MustCompile(`^\[?(?i:question\s+group)\s*:[^\]]*\]?$`)
)

// Marks, page furniture and bookkeeping.
var (
	// marksLine matches a marks line on its own, "Item Weight: 0.5" or
	// "Marks: 2", with the number possibly on the next line.
	marksLine   = regexp.MustCompile(`^(?i:(?:item\s+)?(?:weight|marks?|points?))\s*:?\s*\[?\(?(\d+(?:\.\d+)?)?\s*(?:marks?|pts?|points?)?\)?\]?$`)
	marksNumber = regexp.MustCompile(`\d+(?:\.\d+)?`)
	// labelLine matches bookkeeping lines whose content is captured
	// elsewhere: a marks line, a short "Label:" or a separator.
	labelLine = regexp.MustCompile(`^(?i:(?:item\s+)?(?:weight|marks?|points?|score)\s*:?\s*\[?\(?\d+(?:\.\d+)?\s*(?:marks?|pts?|points?)?\)?\]?|[A-Za-z][A-Za-z ]{0,20}:|[_\-–—=.\s]+)$`)
	// pageNumber matches "7", "Page 7", "7 of 40" or "- 7 -".
	pageNumber = regexp.MustCompile(`^(?i:(?:page\s*)?\d{1,3}(?:\s*(?:of|/)\s*\d{1,3})?|-\s*\d{1,3}\s*-)$`)
	// solutionLabel matches a heading that starts a worked solution.
	solutionLabel = regexp.MustCompile(`^(?i:(?:notes?|solutions?|worked solution|answers?|suggested answers?|explanations?|marking (?:scheme|notes)|updates?)\s*:?)$`)
)

// Answer options and lists.
var (
	// choicePrefix reads an option label, with the tick a solution paper
	// prints before the correct one: "A.", "(b)", "iii)" or "✓C.".
	choicePrefix = regexp.MustCompile(`^\s*([✓✔☑√]\s*)?(?:\(([A-Za-z]|[ivxIVX]{1,4})\)|([A-Za-z]|[ivxIVX]{1,4})[.)])\s*`)
	tickLine     = regexp.MustCompile(`^\s*[✓✔☑√]`)
	// listStart matches a line that starts a list item, which keeps its own
	// line when wrapped lines are joined into paragraphs.
	listStart = regexp.MustCompile(`^(?:[•▪◦·*\-–—]\s|\(?\d{1,2}[.)]|\(?[a-zA-Z][.)]\s|\(?[ivxIVX]{1,4}[.)]\s|[✓✔☑√])`)
)

// refersToFigure spots a question that points back at a figure or table.
var refersToFigure = regexp.MustCompile(`(?i)\b(?:this|that|the (?:above|same|previous|given)|above)\s+(?:\w+\s+)?(?:tree|table|figure|diagram|graph|grid|circuit|chart|map|image|network|plot)\b`)

// Garbled equation fonts: a subscript made only of punctuation, as in 𝑥_{#},
// and a short line of only punctuation, such as the limits of a sum.
var (
	punctuationScript = regexp.MustCompile(`[_^]\{[!"#$%&'()*+,./]+\}`)
	punctuationOnly   = regexp.MustCompile(`^[!"#$%&'()*+,./\s]{1,8}$`)
)

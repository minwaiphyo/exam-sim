package extraction

// Box is in visible-page points from the top-left of the displayed crop box.
type Box struct {
	Left, Top, Right, Bottom float64
}

type Reading struct {
	Text       string
	Source     string
	Confidence *float64
}

type Token struct {
	Reading
	Box      Box
	Original *Reading
}

type Line struct {
	Tokens []Token
	Box    Box
}

type Page struct {
	Number         int
	Width, Height  float64
	Classification string
	Lines          []Line
	Visuals        []Visual
	Issues         []Issue
}

type Visual struct {
	Kind string
	Box  Box
}

type Issue struct {
	Severity           string
	Reason             string
	Box                Box
	Original, Selected string
	Source             string
}

type Document struct {
	Version string
	Pages   []Page
}

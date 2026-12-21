// Package structure turns extracted PDF pages into exam questions with a
// language model. The model only points at numbered source lines and
// regions; the words shown to students always come from the PDF itself.
package structure

import (
	"context"
	"encoding/json"
	"errors"
)

// ErrUnavailable means the provider refused the account (bad key, no
// access or usage limit reached). Retrying the same call will not help.
var ErrUnavailable = errors.New("the model provider is unavailable for this account")

// Part is one piece of a request: text or an image.
type Part struct {
	Text      string
	Image     []byte
	MediaType string
	// Cache marks the end of a reusable prefix (used by a retry).
	Cache bool
}

// Tool describes the single function the model must call with its answer.
type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
}

type Request struct {
	System    string
	Parts     []Part
	Tool      Tool
	SessionID string
}

type Usage struct {
	InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
	CostUSD                                                      float64
}

func (u *Usage) Add(other Usage) {
	u.InputTokens += other.InputTokens
	u.OutputTokens += other.OutputTokens
	u.CacheReadTokens += other.CacheReadTokens
	u.CacheWriteTokens += other.CacheWriteTokens
	u.CostUSD += other.CostUSD
}

type Reply struct {
	Input json.RawMessage
	Usage Usage
}

// Model is the provider boundary. Swapping providers means writing another
// implementation of this interface; nothing else in the pipeline changes.
type Model interface {
	Name() string
	Call(ctx context.Context, req Request) (Reply, error)
}

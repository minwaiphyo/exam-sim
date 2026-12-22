package structure

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// MessagesConfig configures any provider that speaks the Anthropic Messages
// format: Anthropic itself or a gateway such as Command Code.
type MessagesConfig struct {
	APIKey  string
	BaseURL string
	Model   string
	// SessionHeader, when set, carries Request.SessionID (Command Code bills
	// and groups requests by it).
	SessionHeader string
	Headers       map[string]string
	Effort        string
	Timeout       time.Duration
}

type messagesModel struct {
	client anthropic.Client
	cfg    MessagesConfig
}

func NewMessagesModel(cfg MessagesConfig) Model {
	opts := []option.RequestOption{option.WithAPIKey(cfg.APIKey), option.WithMaxRetries(2)}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	for key, value := range cfg.Headers {
		opts = append(opts, option.WithHeader(key, value))
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 4 * time.Minute
	}
	return &messagesModel{client: anthropic.NewClient(opts...), cfg: cfg}
}

func (m *messagesModel) Name() string { return m.cfg.Model }

func (m *messagesModel) Call(ctx context.Context, req Request) (Reply, error) {
	blocks := make([]anthropic.ContentBlockParamUnion, 0, len(req.Parts))
	for _, part := range req.Parts {
		var block anthropic.ContentBlockParamUnion
		if part.Image != nil {
			block = anthropic.NewImageBlockBase64(part.MediaType, base64.StdEncoding.EncodeToString(part.Image))
			if part.Cache {
				block.OfImage.CacheControl = anthropic.NewCacheControlEphemeralParam()
			}
		} else {
			block = anthropic.NewTextBlock(part.Text)
			if part.Cache {
				block.OfText.CacheControl = anthropic.NewCacheControlEphemeralParam()
			}
		}
		blocks = append(blocks, block)
	}
	properties, _ := req.Tool.Schema["properties"].(map[string]any)
	required, _ := req.Tool.Schema["required"].([]string)
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(m.cfg.Model),
		MaxTokens: 16000,
		System:    []anthropic.TextBlockParam{{Text: req.System, CacheControl: anthropic.NewCacheControlEphemeralParam()}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(blocks...)},
		Tools: []anthropic.ToolUnionParam{{OfTool: &anthropic.ToolParam{
			Name:        req.Tool.Name,
			Description: anthropic.String(req.Tool.Description),
			Strict:      anthropic.Bool(true),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties:  properties,
				Required:    required,
				ExtraFields: map[string]any{"additionalProperties": false},
			},
		}}},
		ToolChoice: anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{}},
	}
	if m.cfg.Effort != "" {
		params.OutputConfig = anthropic.OutputConfigParam{Effort: anthropic.OutputConfigEffort(m.cfg.Effort)}
	}
	callOpts := []option.RequestOption{option.WithRequestTimeout(m.cfg.Timeout)}
	if m.cfg.SessionHeader != "" && req.SessionID != "" {
		callOpts = append(callOpts, option.WithHeader(m.cfg.SessionHeader, req.SessionID))
	}
	resp, err := m.client.Messages.New(ctx, params, callOpts...)
	// Command Code holds back credit for requests still running and refuses
	// new ones while that hold is too large, asking the caller to wait.
	for _, wait := range []time.Duration{10 * time.Second, 30 * time.Second} {
		var apiErr *anthropic.Error
		if !errors.As(err, &apiErr) || !strings.Contains(apiErr.RawJSON(), "other requests are still running") {
			break
		}
		select {
		case <-ctx.Done():
			return Reply{}, ctx.Err()
		case <-time.After(wait):
		}
		resp, err = m.client.Messages.New(ctx, params, callOpts...)
	}
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			outOfCredit := apiErr.StatusCode == 402 || strings.Contains(apiErr.RawJSON(), "insufficient credits")
			if apiErr.StatusCode == 401 || apiErr.StatusCode == 403 || apiErr.StatusCode == 429 || outOfCredit {
				return Reply{}, fmt.Errorf("%w: status %d", ErrUnavailable, apiErr.StatusCode)
			}
			detail := apiErr.RawJSON()
			if len(detail) > 300 {
				detail = detail[:300]
			}
			return Reply{}, fmt.Errorf("model request failed with status %d: %s", apiErr.StatusCode, detail)
		}
		return Reply{}, err
	}
	usage := Usage{
		InputTokens:      resp.Usage.InputTokens,
		OutputTokens:     resp.Usage.OutputTokens,
		CacheReadTokens:  resp.Usage.CacheReadInputTokens,
		CacheWriteTokens: resp.Usage.CacheCreationInputTokens,
	}
	usage.CostUSD = EstimateCost(m.cfg.Model, usage)
	switch resp.StopReason {
	case anthropic.StopReasonRefusal:
		return Reply{Usage: usage}, errors.New("the model declined to process this paper")
	case anthropic.StopReasonMaxTokens:
		return Reply{Usage: usage}, errors.New("the model reply was cut off at its token limit")
	}
	for _, block := range resp.Content {
		if tool, ok := block.AsAny().(anthropic.ToolUseBlock); ok && tool.Name == req.Tool.Name {
			return Reply{Input: tool.Input, Usage: usage}, nil
		}
	}
	return Reply{Usage: usage}, errors.New("the model did not submit a structure")
}

// Published per-million-token prices, used for cost logging only.
var prices = map[string][2]float64{
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-sonnet-5-5": {2, 10},
	"claude-opus-5-5":   {4, 20},
}

// EstimateCost prices a call. Unknown models return 0. Cache reads are
// estimated at a tenth of the input price and cache writes at 1.25 times.
func EstimateCost(model string, u Usage) float64 {
	price, ok := prices[model]
	if !ok {
		return 0
	}
	in := price[0]
	if model == "claude-haiku-5-5" && u.InputTokens+u.CacheReadTokens+u.CacheWriteTokens > 100_000 {
		in, price[1] = 0.50, 2.50
	}
	return (float64(u.InputTokens)*in + float64(u.CacheReadTokens)*in*.1 + float64(u.CacheWriteTokens)*in*1.25 + float64(u.OutputTokens)*price[1]) / 1e6
}

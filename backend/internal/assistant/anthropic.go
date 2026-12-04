package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultAnthropicModel is used when the user picks none.
const DefaultAnthropicModel = "claude-opus-5-5"

// Current models that take output_config.effort and the server-side refusal
// fallback. Other (older or unknown) models get a plain request.
var anthropicModern = map[string]bool{
	"claude-opus-5-5": true, "claude-opus-5": true, "claude-sonnet-5-5": true,
	"claude-fable-5-2": true, "claude-fable-5-1": true,
}

type anthropicSession struct {
	client anthropic.Client
	params anthropic.BetaMessageNewParams
	msgs   []anthropic.BetaMessageParam
}

func (r *Runner) anthropicClient(c Conn) (anthropic.Client, error) {
	if !strings.HasPrefix(c.key(), "sk-ant-") {
		return anthropic.Client{}, badf("add your Anthropic API key (it starts with sk-ant-) in the chat settings")
	}
	opts := []option.RequestOption{option.WithAPIKey(c.key()), option.WithMaxRetries(2)}
	if strings.TrimSpace(c.BaseURL) != "" {
		base, err := c.baseURL()
		if err != nil {
			return anthropic.Client{}, err
		}
		opts = append(opts, option.WithBaseURL(base))
	}
	return anthropic.NewClient(append(opts, r.AnthropicOptions...)...), nil
}

func (r *Runner) newAnthropic(c Conn, turns []Turn) (session, error) {
	client, err := r.anthropicClient(c)
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(c.Model)
	if model == "" {
		model = DefaultAnthropicModel
	}

	var defs []anthropic.BetaToolUnionParam
	for _, t := range tools() {
		schema := anthropic.BetaToolInputSchemaParam{Properties: t.Schema["properties"]}
		if req, ok := t.Schema["required"].([]string); ok {
			schema.Required = req
		}
		tool := anthropic.BetaToolParam{Name: t.Name, Description: anthropic.String(t.Description), InputSchema: schema}
		defs = append(defs, anthropic.BetaToolUnionParam{OfTool: &tool})
	}

	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt}},
		Tools:     defs,
	}
	if anthropicModern[model] {
		params.OutputConfig = anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortMedium}
		// If Claude declines, Anthropic retries on a fallback model.
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}

	var msgs []anthropic.BetaMessageParam
	for _, t := range turns {
		block := anthropic.NewBetaTextBlock(t.Text)
		if t.Role == "assistant" {
			msgs = append(msgs, anthropic.BetaMessageParam{OfAssistant: &anthropic.BetaAssistantMessageParam{Content: []anthropic.BetaContentBlockParamUnion{block}}})
		} else {
			msgs = append(msgs, anthropic.NewBetaUserMessage(block))
		}
	}
	return &anthropicSession{client: client, params: params, msgs: msgs}, nil
}

func (s *anthropicSession) step(ctx context.Context) (reply, error) {
	s.params.Messages = s.msgs
	resp, err := s.client.Beta.Messages.New(ctx, s.params)
	if err != nil {
		return reply{}, explainAnthropic(err)
	}
	// Keep the whole response (thinking blocks included) for the next call.
	s.msgs = append(s.msgs, resp.ToParam())

	var rep reply
	for _, block := range resp.Content {
		switch b := block.AsAny().(type) {
		case anthropic.BetaTextBlock:
			rep.Texts = append(rep.Texts, b.Text)
		case anthropic.BetaToolUseBlock:
			rep.Calls = append(rep.Calls, toolCall{ID: b.ID, Name: b.Name, Input: json.RawMessage(b.JSON.Input.Raw())})
		}
	}
	switch resp.StopReason {
	case anthropic.BetaStopReasonRefusal:
		rep.Stop, rep.Calls = "refusal", nil
	case anthropic.BetaStopReasonMaxTokens:
		rep.Stop, rep.Calls = "max_tokens", nil
	}
	return rep, nil
}

func (s *anthropicSession) addResults(results []toolResult) {
	blocks := make([]anthropic.BetaContentBlockParamUnion, 0, len(results))
	for _, r := range results {
		blocks = append(blocks, anthropic.NewBetaToolResultBlock(r.ID, r.Text, r.Failed))
	}
	// All results of one turn go back in a single user message.
	s.msgs = append(s.msgs, anthropic.NewBetaUserMessage(blocks...))
}

func (r *Runner) anthropicModels(ctx context.Context, c Conn) ([]string, error) {
	client, err := r.anthropicClient(c)
	if err != nil {
		return nil, err
	}
	page, err := client.Models.List(ctx, anthropic.ModelListParams{Limit: anthropic.Int(100)})
	if err != nil {
		return nil, explainAnthropic(err)
	}
	var ids []string
	for _, m := range page.Data {
		ids = append(ids, m.ID)
	}
	// The default first, the rest as the API listed them (newest first).
	sort.SliceStable(ids, func(i, j int) bool { return ids[i] == DefaultAnthropicModel && ids[j] != DefaultAnthropicModel })
	return ids, nil
}

func explainAnthropic(err error) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		return explainStatus("Anthropic", apiErr.StatusCode, apiErr.Error())
	}
	return unreachable("the Anthropic API", err)
}

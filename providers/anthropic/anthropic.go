// Package anthropic is a promptr.Provider backed by the Anthropic Messages API,
// built on net/http alone — no vendor SDK, in keeping with promptr's zero-SDK
// core. Import it only if you want this backend; the core never does.
//
//	c := anthropic.New(os.Getenv("ANTHROPIC_API_KEY"), "claude-opus-4-8")
//	ticket, err := ExtractTicket(ctx, c, "my server is down")
package anthropic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/zkrebbekx/promptr"
	"github.com/zkrebbekx/promptr/internal/wire"
	"github.com/zkrebbekx/promptr/internal/xerr"
)

const (
	defaultBaseURL   = "https://api.anthropic.com"
	defaultVersion   = "2023-06-01"
	defaultMaxTokens = 1024
	provider         = "anthropic"

	blockText    = "text"
	blockToolUse = "tool_use"
	keyType      = "type"
)

// Client implements promptr.Provider. The zero value is not usable; build one
// with New and adjust exported fields as needed before first use.
type Client struct {
	APIKey    string
	Model     string
	MaxTokens int
	BaseURL   string       // defaults to the public API
	Version   string       // anthropic-version header
	HTTP      *http.Client // defaults to a client with a 60s timeout
}

// New returns a Client with sensible defaults for the given key and model.
func New(apiKey, model string) *Client {
	return &Client{
		APIKey:    apiKey,
		Model:     model,
		MaxTokens: defaultMaxTokens,
		BaseURL:   defaultBaseURL,
		Version:   defaultVersion,
		HTTP:      &http.Client{Timeout: 60 * time.Second},
	}
}

type reqBody struct {
	Model     string          `json:"model"`
	MaxTokens int             `json:"max_tokens"`
	System    string          `json:"system,omitempty"`
	Stream    bool            `json:"stream,omitempty"`
	Tools     []anthropicTool `json:"tools,omitempty"`
	Messages  []apiMsg        `json:"messages"`
}

// anthropicTool is one entry in the request's `tools` array. input_schema is a
// JSON Schema object; we pass a permissive object schema carrying the
// human-readable parameter description, and let the coerce kernel parse whatever
// arguments come back.
type anthropicTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema"`
}

func toAnthropicTools(defs []promptr.ToolDef) []anthropicTool {
	out := make([]anthropicTool, len(defs))
	for i, d := range defs {
		out[i] = anthropicTool{
			Name:        d.Name,
			Description: d.Description,
			InputSchema: map[string]any{keyType: "object", "description": d.Params},
		}
	}
	return out
}

// apiMsg.Content is `any`: a plain string for the text-only fast path, or an
// array of content blocks for multimodal turns.
type apiMsg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// splitSystem merges promptr "system" turns into the API's top-level system
// field and returns the remaining user/assistant turns as content blocks.
func splitSystem(messages []promptr.Message) (string, []apiMsg) {
	var systems []string
	out := make([]apiMsg, 0, len(messages))
	for _, m := range messages {
		switch {
		case m.Role == "system":
			systems = append(systems, m.Content)
		case len(m.ToolCalls) > 0:
			// The assistant turn that requested tools must be echoed back as
			// tool_use content blocks.
			out = append(out, apiMsg{Role: "assistant", Content: toolUseBlocks(m.ToolCalls)})
		case m.ToolCallID != "":
			// A tool result is sent as a user turn carrying a tool_result block.
			out = append(out, apiMsg{Role: "user", Content: []map[string]any{{
				keyType:       "tool_result",
				"tool_use_id": m.ToolCallID,
				"content":     m.Content,
			}}})
		case len(m.Parts) == 0:
			out = append(out, apiMsg{Role: m.Role, Content: m.Content})
		default:
			out = append(out, apiMsg{Role: m.Role, Content: contentParts(m.Parts)})
		}
	}
	return strings.Join(systems, "\n\n"), out
}

// toolUseBlocks maps requested tool calls to Anthropic tool_use content blocks.
// The raw JSON arguments are embedded as the block's `input` object.
func toolUseBlocks(calls []promptr.ToolCall) []map[string]any {
	out := make([]map[string]any, len(calls))
	for i, c := range calls {
		var input any = map[string]any{}
		if strings.TrimSpace(c.Arguments) != "" {
			input = json.RawMessage(c.Arguments)
		}
		out[i] = map[string]any{keyType: blockToolUse, "id": c.ID, "name": c.Name, "input": input}
	}
	return out
}

// contentParts maps promptr parts to Anthropic content blocks.
func contentParts(parts []promptr.Part) []map[string]any {
	out := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		// Text, and each kind that the Messages API cannot carry, go as text.
		if p.Kind == promptr.PartImage {
			out = append(out, map[string]any{keyType: "image", "source": imageSource(p)})
		} else {
			out = append(out, map[string]any{keyType: blockText, "text": p.Text})
		}
	}
	return out
}

// imageSource builds a base64 source for inline bytes or a url source.
func imageSource(p promptr.Part) map[string]any {
	if len(p.Data) > 0 {
		mime := p.MIME
		if mime == "" {
			mime = "image/png"
		}
		return map[string]any{
			keyType:      "base64",
			"media_type": mime,
			"data":       base64.StdEncoding.EncodeToString(p.Data),
		}
	}
	return map[string]any{keyType: "url", "url": p.URL}
}

type respBody struct {
	Content []respBlock `json:"content"`
	Error   *apiError   `json:"error"`
}

// respBlock is one content block of a reply: text, or a tool_use call.
type respBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	ID    string          `json:"id"`    // tool_use block id
	Name  string          `json:"name"`  // tool_use block name
	Input json.RawMessage `json:"input"` // tool_use block arguments
}

type apiError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// Complete sends the conversation to the Messages API and returns the
// concatenated text of the reply. promptr's "system" messages are merged into
// the API's top-level system field; user/assistant turns are sent as-is.
func (c *Client) Complete(ctx context.Context, messages []promptr.Message) (string, error) {
	blocks, err := c.call(ctx, c.newBody(messages, nil))
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, block := range blocks {
		if block.Type == blockText {
			sb.WriteString(block.Text)
		}
	}
	return sb.String(), nil
}

// CompleteTools sends the conversation plus the available tools and returns
// either the model's final text or the tool_use calls it requested. It
// implements promptr.ToolProvider; the runtime's agent loop drives dispatch.
func (c *Client) CompleteTools(ctx context.Context, messages []promptr.Message, tools []promptr.ToolDef) (promptr.Reply, error) {
	blocks, err := c.call(ctx, c.newBody(messages, tools))
	if err != nil {
		return promptr.Reply{}, err
	}
	var sb strings.Builder
	var calls []promptr.ToolCall
	for _, block := range blocks {
		switch block.Type {
		case blockText:
			sb.WriteString(block.Text)
		case blockToolUse:
			calls = append(calls, promptr.ToolCall{ID: block.ID, Name: block.Name, Arguments: string(block.Input)})
		}
	}
	if len(calls) > 0 {
		return promptr.Reply{Calls: calls}, nil
	}
	return promptr.Reply{Text: sb.String()}, nil
}

// streamEvent is one decoded SSE `data:` payload from the Messages stream. Stream
// reads only text deltas; StreamTools additionally reads content_block_start (a
// tool_use block's id/name) and input_json_delta (the block's argument
// fragments), keyed by Index.
type streamEvent struct {
	Type         string      `json:"type"`
	Index        int         `json:"index"`
	ContentBlock streamBlock `json:"content_block"`
	Delta        streamDelta `json:"delta"`
}

type streamBlock struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

type streamDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	PartialJSON string `json:"partial_json"`
}

// Stream sends the conversation with stream:true and yields each text delta as
// it arrives, parsing the server-sent events. It implements
// promptr.StreamProvider.
func (c *Client) Stream(ctx context.Context, messages []promptr.Message) (<-chan string, error) {
	body, err := c.openStream(ctx, c.newBody(messages, nil))
	if err != nil {
		return nil, err
	}
	return wire.TextStream(ctx, body, func(data []byte) (string, bool) {
		var ev streamEvent
		if json.Unmarshal(data, &ev) != nil {
			return "", true
		}
		return ev.Delta.Text, ev.Type != "message_stop"
	}), nil
}

// StreamTools sends the conversation plus the available tools with stream:true
// and returns a ToolStream: text_delta events flow on the channel as they
// arrive, while tool_use blocks are accumulated by index (id/name from
// content_block_start, arguments from input_json_delta fragments) and surfaced
// through Reply once the stream ends. It implements promptr.StreamToolProvider.
// The text channel must be fully drained before Reply is called (cancel ctx to
// abandon early).
func (c *Client) StreamTools(ctx context.Context, messages []promptr.Message, tools []promptr.ToolDef) (promptr.ToolStream, error) {
	body, err := c.openStream(ctx, c.newBody(messages, tools))
	if err != nil {
		return promptr.ToolStream{}, err
	}
	return wire.ToolStream(ctx, body, handleEvent), nil
}

// request returns the request that sends body to /v1/messages.
func (c *Client) request(body *reqBody) (*wire.Request, error) {
	if c.APIKey == "" {
		return nil, xerr.New(promptr.ErrNoAPIKey, "anthropic: empty API key")
	}
	header := http.Header{}
	header.Set("X-Api-Key", c.APIKey)
	header.Set("Anthropic-Version", c.version())
	if body.Stream {
		header.Set("Accept", "text/event-stream")
	}
	return &wire.Request{Provider: provider, Client: c.httpClient(), URL: c.baseURL() + "/v1/messages", Header: header, Body: body}, nil
}

// call sends body and returns the content blocks of the reply.
func (c *Client) call(ctx context.Context, body *reqBody) ([]respBlock, error) {
	req, err := c.request(body)
	if err != nil {
		return nil, err
	}
	var out respBody
	st, err := req.Call(ctx, wire.MaxBody, &out)
	if err != nil {
		return nil, err
	}
	if st.Code != http.StatusOK {
		msg := ""
		if out.Error != nil {
			msg = out.Error.Message
		}
		return nil, req.Error(st, msg)
	}
	return out.Content, nil
}

// openStream sends body with stream:true and returns the event stream.
func (c *Client) openStream(ctx context.Context, body *reqBody) (io.ReadCloser, error) {
	body.Stream = true
	req, err := c.request(body)
	if err != nil {
		return nil, err
	}
	return req.Stream(ctx)
}

// newBody returns the request body for messages and tools.
func (c *Client) newBody(messages []promptr.Message, tools []promptr.ToolDef) *reqBody {
	body := &reqBody{Model: c.Model, MaxTokens: c.maxTokens(), Tools: toAnthropicTools(tools)}
	body.System, body.Messages = splitSystem(messages)
	return body
}

// handleEvent records one stream event in t. It returns false at
// message_stop, or when the context is done.
func handleEvent(t *wire.Turn, data []byte) bool {
	var ev streamEvent
	if json.Unmarshal(data, &ev) != nil {
		return true
	}
	switch ev.Type {
	case "message_stop":
		return false
	case "content_block_start":
		if ev.ContentBlock.Type == blockToolUse {
			t.Call(ev.Index, ev.ContentBlock.ID, ev.ContentBlock.Name)
		}
	case "content_block_delta":
		switch ev.Delta.Type {
		case "text_delta":
			return t.Text(ev.Delta.Text)
		case "input_json_delta":
			t.Args(ev.Index, ev.Delta.PartialJSON)
		}
	}
	return true
}

func (c *Client) maxTokens() int {
	if c.MaxTokens <= 0 {
		return defaultMaxTokens
	}
	return c.MaxTokens
}

func (c *Client) baseURL() string {
	if c.BaseURL == "" {
		return defaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Client) version() string {
	if c.Version == "" {
		return defaultVersion
	}
	return c.Version
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		return http.DefaultClient
	}
	return c.HTTP
}

// static assertions: Client satisfies all four runtime contracts.
var (
	_ promptr.Provider           = (*Client)(nil)
	_ promptr.StreamProvider     = (*Client)(nil)
	_ promptr.ToolProvider       = (*Client)(nil)
	_ promptr.StreamToolProvider = (*Client)(nil)
)

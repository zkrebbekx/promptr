// Package openai is a promptr.Provider for any OpenAI Chat Completions-compatible
// API, built on net/http alone — no vendor SDK. Because the endpoint shape is a
// de-facto standard, one adapter covers OpenAI, Azure OpenAI, Groq, Together,
// OpenRouter, and most local servers (llama.cpp, vLLM, LM Studio): point BaseURL
// at the server and go.
//
//	c := openai.New(os.Getenv("OPENAI_API_KEY"), "gpt-4o")
//	c.BaseURL = "https://api.groq.com/openai" // or any compatible host
package openai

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
	defaultBaseURL = "https://api.openai.com"
	provider       = "openai"
	keyType        = "type"
	typeFunction   = "function"
)

// Client implements promptr.Provider against a Chat Completions endpoint. Build
// one with New; adjust exported fields before first use.
type Client struct {
	APIKey  string
	Model   string
	BaseURL string       // defaults to the public OpenAI API
	HTTP    *http.Client // defaults to a client with a 60s timeout
}

// New returns a Client with sensible defaults for the given key and model.
func New(apiKey, model string) *Client {
	return &Client{
		APIKey:  apiKey,
		Model:   model,
		BaseURL: defaultBaseURL,
		HTTP:    &http.Client{Timeout: 60 * time.Second},
	}
}

type reqBody struct {
	Model    string    `json:"model"`
	Messages []apiMsg  `json:"messages"`
	Stream   bool      `json:"stream,omitempty"`
	Tools    []apiTool `json:"tools,omitempty"`
}

// apiMsg.Content is `any` because the Chat Completions API accepts either a
// plain string (text-only) or an array of typed content parts (multimodal). For
// tool turns it also carries tool_calls (assistant) or tool_call_id (tool role).
type apiMsg struct {
	Role       string        `json:"role"`
	Content    any           `json:"content"`
	ToolCalls  []apiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

// apiTool is one entry in the request's `tools` array (a callable function).
type apiTool struct {
	Type     string          `json:"type"` // always "function"
	Function apiToolFunction `json:"function"`
}

type apiToolFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters"`
}

// apiToolCall is a function call the model requested (response) or that we echo
// back (request) on the assistant turn.
type apiToolCall struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"` // "function"
	Function apiFunctionCall `json:"function"`
}

type apiFunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// buildMessages maps promptr messages to the API shape: a content array for
// multimodal Parts, tool_calls for an assistant tool-call turn, or tool_call_id
// for a tool result; otherwise a plain string content.
func buildMessages(messages []promptr.Message) []apiMsg {
	out := make([]apiMsg, 0, len(messages))
	for _, m := range messages {
		switch {
		case len(m.ToolCalls) > 0:
			out = append(out, apiMsg{Role: m.Role, ToolCalls: toAPIToolCalls(m.ToolCalls)})
		case m.ToolCallID != "":
			out = append(out, apiMsg{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID})
		case len(m.Parts) == 0:
			out = append(out, apiMsg{Role: m.Role, Content: m.Content})
		default:
			out = append(out, apiMsg{Role: m.Role, Content: contentParts(m.Parts)})
		}
	}
	return out
}

// toAPITools maps promptr tool definitions to the request's tools array. The
// parameter schema is passed as a permissive object schema carrying our
// human-readable description; the tolerant coerce kernel parses whatever
// arguments the model returns.
func toAPITools(defs []promptr.ToolDef) []apiTool {
	out := make([]apiTool, len(defs))
	for i, d := range defs {
		fn := apiToolFunction{
			Name:        d.Name,
			Description: d.Description,
			Parameters:  map[string]any{keyType: "object", "description": d.Params},
		}
		out[i] = apiTool{Type: typeFunction, Function: fn}
	}
	return out
}

func toAPIToolCalls(calls []promptr.ToolCall) []apiToolCall {
	out := make([]apiToolCall, len(calls))
	for i, c := range calls {
		tc := apiToolCall{ID: c.ID, Type: typeFunction}
		tc.Function.Name = c.Name
		tc.Function.Arguments = c.Arguments
		out[i] = tc
	}
	return out
}

func contentParts(parts []promptr.Part) []map[string]any {
	out := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		// Text, and each kind that this endpoint cannot carry, go as text.
		if p.Kind == promptr.PartImage {
			out = append(out, map[string]any{
				keyType:     "image_url",
				"image_url": map[string]any{"url": imageURL(p)},
			})
		} else {
			out = append(out, map[string]any{keyType: "text", "text": p.Text})
		}
	}
	return out
}

// imageURL returns a data: URL for inline image bytes, or the Part's URL.
func imageURL(p promptr.Part) string {
	if len(p.Data) > 0 {
		mime := p.MIME
		if mime == "" {
			mime = "image/png"
		}
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(p.Data)
	}
	return p.URL
}

type respBody struct {
	Choices []respChoice `json:"choices"`
	Error   *apiError    `json:"error"`
}

type respChoice struct {
	Message respMessage `json:"message"`
}

type respMessage struct {
	Content   string        `json:"content"`
	ToolCalls []apiToolCall `json:"tool_calls"`
}

type apiError struct {
	Message string `json:"message"`
}

// Complete sends the conversation to /v1/chat/completions and returns the text
// of the first choice. OpenAI takes system/user/assistant roles directly, so
// promptr's messages map across unchanged.
func (c *Client) Complete(ctx context.Context, messages []promptr.Message) (string, error) {
	msg, err := c.call(ctx, &reqBody{Model: c.Model, Messages: buildMessages(messages)})
	if err != nil {
		return "", err
	}
	return msg.Content, nil
}

// CompleteTools sends the conversation plus the available tools and returns
// either the model's final text or the tool calls it wants run. It implements
// promptr.ToolProvider; the agent loop in the runtime drives the dispatch.
func (c *Client) CompleteTools(ctx context.Context, messages []promptr.Message, tools []promptr.ToolDef) (promptr.Reply, error) {
	msg, err := c.call(ctx, &reqBody{Model: c.Model, Messages: buildMessages(messages), Tools: toAPITools(tools)})
	if err != nil {
		return promptr.Reply{}, err
	}
	if len(msg.ToolCalls) > 0 {
		calls := make([]promptr.ToolCall, len(msg.ToolCalls))
		for i, tc := range msg.ToolCalls {
			calls[i] = promptr.ToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments}
		}
		return promptr.Reply{Calls: calls}, nil
	}
	return promptr.Reply{Text: msg.Content}, nil
}

// streamChunk is one server-sent delta in a streaming completion. tool_calls
// arrive incrementally too: each carries an index, the id/name on its first
// fragment, and a slice of the arguments JSON string to be concatenated by index.
type streamChunk struct {
	Choices []streamChoice `json:"choices"`
}

type streamChoice struct {
	Delta streamDelta `json:"delta"`
}

type streamDelta struct {
	Content   string            `json:"content"`
	ToolCalls []streamToolDelta `json:"tool_calls"`
}

type streamToolDelta struct {
	Index    int             `json:"index"`
	ID       string          `json:"id"`
	Function apiFunctionCall `json:"function"`
}

// delta decodes one event. It returns false for an event that is not a
// chunk with a choice.
func delta(data []byte) (streamDelta, bool) {
	var ch streamChunk
	if json.Unmarshal(data, &ch) != nil || len(ch.Choices) == 0 {
		return streamDelta{}, false
	}
	return ch.Choices[0].Delta, true
}

// Stream sends the conversation with stream:true and yields each token delta as
// it arrives, parsing the server-sent `data:` events. It implements
// promptr.StreamProvider. The channel closes when the model emits [DONE] or the
// response ends.
func (c *Client) Stream(ctx context.Context, messages []promptr.Message) (<-chan string, error) {
	body, err := c.openStream(ctx, &reqBody{Model: c.Model, Messages: buildMessages(messages)})
	if err != nil {
		return nil, err
	}
	return wire.TextStream(ctx, body, func(data []byte) (string, bool) {
		d, _ := delta(data)
		return d.Content, true
	}), nil
}

// StreamTools sends the conversation plus the available tools with stream:true
// and returns a ToolStream: text deltas flow on the channel as they arrive, while
// streamed tool_calls are accumulated by index and surfaced through Reply once
// the stream ends. It implements promptr.StreamToolProvider, letting the runtime
// stream the final answer of a tool-using agent loop. The text channel must be
// fully drained before Reply is called (cancel ctx to abandon early).
func (c *Client) StreamTools(ctx context.Context, messages []promptr.Message, tools []promptr.ToolDef) (promptr.ToolStream, error) {
	body, err := c.openStream(ctx, &reqBody{Model: c.Model, Messages: buildMessages(messages), Tools: toAPITools(tools)})
	if err != nil {
		return promptr.ToolStream{}, err
	}
	return wire.ToolStream(ctx, body, func(t *wire.Turn, data []byte) bool {
		d, ok := delta(data)
		if !ok {
			return true
		}
		if !t.Text(d.Content) {
			return false
		}
		for _, tc := range d.ToolCalls {
			t.Call(tc.Index, tc.ID, tc.Function.Name)
			t.Args(tc.Index, tc.Function.Arguments)
		}
		return true
	}), nil
}

// request returns the request that sends body to /v1/chat/completions.
func (c *Client) request(body *reqBody) (*wire.Request, error) {
	if c.APIKey == "" {
		return nil, xerr.New(promptr.ErrNoAPIKey, "openai: empty API key")
	}
	header := http.Header{}
	header.Set("Authorization", "Bearer "+c.APIKey)
	if body.Stream {
		header.Set("Accept", "text/event-stream")
	}
	return &wire.Request{Provider: provider, Client: c.httpClient(), URL: c.baseURL() + "/v1/chat/completions", Header: header, Body: body}, nil
}

// call sends body and returns the message of the first choice.
func (c *Client) call(ctx context.Context, body *reqBody) (respMessage, error) {
	req, err := c.request(body)
	if err != nil {
		return respMessage{}, err
	}
	var out respBody
	st, err := req.Call(ctx, wire.MaxBody, &out)
	if err != nil {
		return respMessage{}, err
	}
	if st.Code != http.StatusOK {
		msg := ""
		if out.Error != nil {
			msg = out.Error.Message
		}
		return respMessage{}, req.Error(st, msg)
	}
	if len(out.Choices) == 0 {
		return respMessage{}, xerr.New(promptr.ErrEmptyResponse, "openai: response had no choices")
	}
	return out.Choices[0].Message, nil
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

func (c *Client) baseURL() string {
	if c.BaseURL == "" {
		return defaultBaseURL
	}
	return trimSlash(c.BaseURL)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		return http.DefaultClient
	}
	return c.HTTP
}

func trimSlash(s string) string {
	return strings.TrimRight(s, "/")
}

// static assertions: Client satisfies all four runtime contracts.
var (
	_ promptr.Provider           = (*Client)(nil)
	_ promptr.StreamProvider     = (*Client)(nil)
	_ promptr.ToolProvider       = (*Client)(nil)
	_ promptr.StreamToolProvider = (*Client)(nil)
)

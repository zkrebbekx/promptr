// Package ollama is a promptr.Provider for a local Ollama server, built on
// net/http alone — no vendor SDK. It targets the /api/chat endpoint with
// streaming disabled, so a whole reply comes back in one response.
//
//	c := ollama.New("llama3.2") // talks to http://localhost:11434 by default
package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zkrebbekx/promptr"
	"github.com/zkrebbekx/promptr/internal/wire"
)

const (
	defaultBaseURL = "http://localhost:11434"
	provider       = "ollama"
	// maxBody is larger than for the hosted providers, because a local model
	// can give a long reply.
	maxBody = 4 << 20
)

// Client implements promptr.Provider against an Ollama server.
type Client struct {
	Model   string
	BaseURL string       // defaults to http://localhost:11434
	HTTP    *http.Client // defaults to a client with a 120s timeout (local models can be slow)
}

// New returns a Client for the given local model, using the default server URL.
func New(model string) *Client {
	return &Client{
		Model:   model,
		BaseURL: defaultBaseURL,
		HTTP:    &http.Client{Timeout: 120 * time.Second},
	}
}

// apiToolCall is Ollama's OpenAI-compatible tool-call shape; Arguments is a JSON
// object (not a string), kept raw so it round-trips through promptr unchanged.
type apiToolCall struct {
	Function apiFunctionCall `json:"function"`
}

type apiFunctionCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type apiMsg struct {
	Role      string        `json:"role"`
	Content   string        `json:"content,omitempty"`
	ToolCalls []apiToolCall `json:"tool_calls,omitempty"`
	ToolName  string        `json:"tool_name,omitempty"` // names the tool a role:"tool" result answers
}

// apiTool mirrors Ollama's OpenAI-compatible tools[] entry. The parameter schema
// is a permissive object carrying our description; coerce parses the arguments.
type apiTool struct {
	Type     string      `json:"type"`
	Function apiFunction `json:"function"`
}

type apiFunction struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters,omitempty"`
}

type reqBody struct {
	Model    string    `json:"model"`
	Messages []apiMsg  `json:"messages"`
	Stream   bool      `json:"stream"`
	Tools    []apiTool `json:"tools,omitempty"`
}

type respBody struct {
	Message respMessage `json:"message"`
	Error   string      `json:"error"`
}

type respMessage struct {
	Content   string        `json:"content"`
	ToolCalls []apiToolCall `json:"tool_calls"`
}

// Complete sends the conversation to /api/chat (stream=false) and returns the
// assistant message content. Ollama accepts system/user/assistant roles as-is.
func (c *Client) Complete(ctx context.Context, messages []promptr.Message) (string, error) {
	msg, err := c.call(ctx, &reqBody{Model: c.Model, Messages: buildMessages(messages)})
	if err != nil {
		return "", err
	}
	return msg.Content, nil
}

// buildMessages maps promptr messages to Ollama's chat messages. System/user/
// assistant text map across as-is; an assistant tool-call turn becomes tool_calls
// (arguments embedded as a raw JSON object), and a role:"tool" result carries the
// answering tool's name (recovered from the matching call) so Ollama can pair it.
func buildMessages(messages []promptr.Message) []apiMsg {
	idToName := toolNameByID(messages)
	out := make([]apiMsg, 0, len(messages))
	for _, m := range messages {
		switch {
		case len(m.ToolCalls) > 0:
			am := apiMsg{Role: m.Role, Content: m.Content}
			am.ToolCalls = make([]apiToolCall, len(m.ToolCalls))
			for i, tc := range m.ToolCalls {
				am.ToolCalls[i].Function.Name = tc.Name
				if tc.Arguments != "" {
					am.ToolCalls[i].Function.Arguments = json.RawMessage(tc.Arguments)
				}
			}
			out = append(out, am)
		case m.ToolCallID != "":
			out = append(out, apiMsg{Role: "tool", Content: m.Content, ToolName: idToName[m.ToolCallID]})
		default:
			out = append(out, apiMsg{Role: m.Role, Content: m.Content})
		}
	}
	return out
}

// toolNameByID maps each tool-call ID in the conversation to its function name,
// so a later role:"tool" result can name the tool it answers.
func toolNameByID(messages []promptr.Message) map[string]string {
	m := map[string]string{}
	for _, msg := range messages {
		for _, tc := range msg.ToolCalls {
			m[tc.ID] = tc.Name
		}
	}
	return m
}

// CompleteTools sends the conversation plus the available tools and returns
// either the model's final text or the tool calls it wants run. It
// implements promptr.ToolProvider; the runtime's agent loop drives the dispatch.
func (c *Client) CompleteTools(ctx context.Context, messages []promptr.Message, tools []promptr.ToolDef) (promptr.Reply, error) {
	body := reqBody{Model: c.Model, Messages: buildMessages(messages)}
	for _, d := range tools {
		body.Tools = append(body.Tools, apiTool{Type: "function", Function: apiFunction{
			Name:        d.Name,
			Description: d.Description,
			Parameters:  map[string]any{"type": "object", "description": d.Params},
		}})
	}
	msg, err := c.call(ctx, &body)
	if err != nil {
		return promptr.Reply{}, err
	}
	if len(msg.ToolCalls) > 0 {
		calls := make([]promptr.ToolCall, len(msg.ToolCalls))
		for i, tc := range msg.ToolCalls {
			calls[i] = promptr.ToolCall{
				ID:        tc.Function.Name + "-" + strconv.Itoa(i),
				Name:      tc.Function.Name,
				Arguments: string(tc.Function.Arguments),
			}
		}
		return promptr.Reply{Calls: calls}, nil
	}
	return promptr.Reply{Text: msg.Content}, nil
}

// call sends body to /api/chat and returns the assistant message. Ollama can
// report an error in the body of a 200 OK response, so an error field gives an
// error for each status.
func (c *Client) call(ctx context.Context, body *reqBody) (respMessage, error) {
	req := &wire.Request{Provider: provider, Client: c.httpClient(), URL: c.baseURL() + "/api/chat", Body: body}
	var out respBody
	st, err := req.Call(ctx, maxBody, &out)
	if err != nil {
		return respMessage{}, err
	}
	if st.Code != http.StatusOK || out.Error != "" {
		return respMessage{}, req.Error(st, out.Error)
	}
	return out.Message, nil
}

func (c *Client) baseURL() string {
	if c.BaseURL == "" {
		return defaultBaseURL
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		return http.DefaultClient
	}
	return c.HTTP
}

// static assertions: Client satisfies the runtime contracts.
var (
	_ promptr.Provider     = (*Client)(nil)
	_ promptr.ToolProvider = (*Client)(nil)
)

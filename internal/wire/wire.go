// Package wire holds the HTTP, server-sent event and tool-call code that the
// providers share.
package wire

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"

	"github.com/zkrebbekx/promptr"
)

// MaxBody is the largest response body, and the largest event line, that a
// provider reads.
const MaxBody = 1 << 20

// Request is one POST of a JSON body to a model API.
type Request struct {
	// Provider is the provider name, for example "openai". It starts the
	// text of each error.
	Provider string
	Client   *http.Client
	URL      string
	// Header holds the headers to add. Content-Type is always JSON.
	Header http.Header
	Body   any
}

// Status is the status of a response.
type Status struct {
	// Code is the HTTP status code, for example 429.
	Code int
	// Line is the HTTP status line, for example "429 Too Many Requests".
	Line string
}

// Error returns a *promptr.APIError with message for the status.
func (r *Request) Error(st Status, message string) error {
	return &promptr.APIError{Provider: r.Provider, StatusCode: st.Code, Status: st.Line, Message: message}
}

// Call sends the request and decodes at most limit bytes of the response body
// into out. It decodes the body for every status, because an error response
// carries its message as JSON. The caller checks the returned status.
func (r *Request) Call(ctx context.Context, limit int64, out any) (Status, error) {
	resp, err := r.send(ctx)
	if err != nil {
		return Status{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	st := Status{Code: resp.StatusCode, Line: resp.Status}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return st, err
	}
	if jerr := json.Unmarshal(raw, out); jerr != nil {
		return st, fmt.Errorf("%s: decode response (%s): %w", r.Provider, resp.Status, jerr)
	}
	return st, nil
}

// Stream sends the request and returns the body of the event stream. The
// caller closes the body. For a status other than 200 OK, Stream reads the
// body as the error message, closes it and returns a *promptr.APIError.
func (r *Request) Stream(ctx context.Context) (io.ReadCloser, error) {
	resp, err := r.send(ctx)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp.Body, nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, MaxBody))
	_ = resp.Body.Close()
	return nil, r.Error(Status{Code: resp.StatusCode, Line: resp.Status}, strings.TrimSpace(string(raw)))
}

func (r *Request) send(ctx context.Context) (*http.Response, error) {
	buf, err := json.Marshal(r.Body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.URL, bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	maps.Copy(req.Header, r.Header)
	req.Header.Set("Content-Type", "application/json")
	return r.Client.Do(req)
}

// Events calls fn with the payload of each server-sent `data:` line in r. It
// stops at the end of r, at a `[DONE]` payload, or when fn returns false.
func Events(r io.Reader, fn func(data []byte) bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), MaxBody)
	for sc.Scan() {
		data, ok := bytes.CutPrefix(bytes.TrimSpace(sc.Bytes()), []byte("data:"))
		if !ok {
			continue
		}
		data = bytes.TrimSpace(data)
		if string(data) == "[DONE]" || !fn(data) {
			return
		}
	}
}

// Send sends v on ch. It returns false, and does not send, when ctx is done
// first.
func Send[T any](ctx context.Context, ch chan<- T, v T) bool {
	select {
	case ch <- v:
		return true
	case <-ctx.Done():
		return false
	}
}

// TextStream reads the events of body in a new goroutine and sends each text
// that parse returns on the returned channel. parse returns "" for an event
// without text, and more=false to stop. The goroutine closes body and the
// channel when it stops.
func TextStream(ctx context.Context, body io.ReadCloser, parse func(data []byte) (text string, more bool)) <-chan string {
	out := make(chan string)
	go func() {
		defer close(out)
		defer func() { _ = body.Close() }()
		Events(body, func(data []byte) bool {
			text, more := parse(data)
			if text != "" && !Send(ctx, out, text) {
				return false
			}
			return more
		})
	}()
	return out
}

// Turn collects the text and the tool calls of one streamed model turn.
type Turn struct {
	// send sends a text delta. It returns false when the context is done.
	send  func(string) bool
	text  strings.Builder
	order []int
	calls map[int]*call
}

type call struct {
	id, name string
	args     strings.Builder
}

// Text adds s to the text of the turn and sends it on the delta channel. It
// returns false when the context is done.
func (t *Turn) Text(s string) bool {
	if s == "" {
		return true
	}
	t.text.WriteString(s)
	return t.send(s)
}

// Call records the tool call at index i, with its id and name when they are
// not "". The first record of an index sets the position of the call.
func (t *Turn) Call(i int, id, name string) {
	c, ok := t.calls[i]
	if !ok {
		c = &call{}
		t.calls[i] = c
		t.order = append(t.order, i)
	}
	if id != "" {
		c.id = id
	}
	if name != "" {
		c.name = name
	}
}

// Args adds a fragment to the arguments of the tool call at index i. It does
// nothing when Call did not record index i.
func (t *Turn) Args(i int, fragment string) {
	if c, ok := t.calls[i]; ok {
		c.args.WriteString(fragment)
	}
}

// reply returns the tool calls of the turn, or its text when it has no call.
func (t *Turn) reply() promptr.Reply {
	if len(t.order) == 0 {
		return promptr.Reply{Text: t.text.String()}
	}
	calls := make([]promptr.ToolCall, 0, len(t.order))
	for _, i := range t.order {
		c := t.calls[i]
		calls = append(calls, promptr.ToolCall{ID: c.id, Name: c.name, Arguments: c.args.String()})
	}
	return promptr.Reply{Calls: calls}
}

// ToolStream reads the events of body in a new goroutine and gives each one to
// handle, which records text and tool calls in the Turn. handle returns false
// to stop. The goroutine closes body and the delta channel when it stops. The
// Reply of the result waits for the goroutine to stop.
func ToolStream(ctx context.Context, body io.ReadCloser, handle func(t *Turn, data []byte) bool) promptr.ToolStream {
	deltas := make(chan string)
	t := &Turn{send: func(s string) bool { return Send(ctx, deltas, s) }, calls: map[int]*call{}}
	done := make(chan struct{})
	go func() {
		defer close(deltas)
		defer close(done)
		defer func() { _ = body.Close() }()
		Events(body, func(data []byte) bool { return handle(t, data) })
	}()
	reply := func() (promptr.Reply, error) {
		<-done
		return t.reply(), nil
	}
	return promptr.ToolStream{Deltas: deltas, Reply: reply}
}

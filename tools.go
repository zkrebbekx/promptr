package promptr

import (
	"context"
	"fmt"
	"sync"

	"github.com/zkrebbekx/promptr/internal/xerr"
)

// ToolDef describes a tool offered to the model: its name, a one-line
// description, and a human-readable schema of its argument object (built the
// same way output schemas are, so the model sees one consistent style). A
// ToolProvider marshals these into whatever its backend's tool/function-calling
// API expects.
type ToolDef struct {
	Name        string
	Description string
	Params      string // schema description of the JSON argument object
}

// ToolCall is the model's request to invoke a tool: an opaque ID the provider
// uses to correlate the result, the tool Name, and the raw JSON Arguments. The
// agent loop decodes Arguments tolerantly via the coerce kernel.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string
}

// Reply is one turn from a ToolProvider: either a final answer in Text, or one
// or more tool Calls the model wants run before it can answer. When Calls is
// non-empty the loop dispatches them and asks again; otherwise Text is final.
type Reply struct {
	Text  string
	Calls []ToolCall
}

// ToolProvider is an optional capability a Provider may implement to support
// tool/function-calling. CompleteTools sends the conversation along with the
// available tool definitions and returns either the model's final text or the
// tool calls it wants executed. A Provider that does not implement this cannot
// run tool functions — RunTools returns a clear error.
type ToolProvider interface {
	CompleteTools(ctx context.Context, messages []Message, tools []ToolDef) (Reply, error)
}

// Tool binds a ToolDef to its Go implementation. Invoke receives the model's raw
// JSON arguments and returns the result as JSON to feed back into the
// conversation. Generated code builds these by wrapping a typed handler (decode
// args → call handler → marshal result); you can also construct them by hand.
type Tool struct {
	Def    ToolDef
	Invoke func(ctx context.Context, argsJSON string) (resultJSON string, err error)
}

// RunTools runs prompt against a tool-capable provider, executing the Go tools
// the model asks for and feeding their results back, until the model returns a
// final answer that coerces into T. The loop is bounded by Options.MaxSteps
// (default 8).
//
// An unknown tool name or a handler error is fed back to the model as a tool
// result so it can recover, rather than aborting the run. If the model's final
// answer will not coerce into T, the parse error is fed back for one repair
// re-ask (within the step budget), mirroring Extract.
//
// This is what a generated tool-using function calls. The provider must
// implement ToolProvider; otherwise RunTools returns an error.
func RunTools[T any](ctx context.Context, p Provider, prompt string, tools []Tool, opts Options) (T, error) {
	var zero T
	tp, ok := p.(ToolProvider)
	if !ok {
		return zero, xerr.New(ErrUnsupported, "promptr: provider %T does not support tool calls", p)
	}

	l := newToolLoop(prompt, tools, &opts)
	steps := opts.maxSteps()
	var lastErr error
	for range steps {
		reply, err := tp.CompleteTools(ctx, l.msgs, l.defs)
		if err != nil {
			return zero, err
		}
		if len(reply.Calls) > 0 {
			l.runCalls(ctx, reply.Calls)
			continue
		}
		v, ferr := finalizeTurn[T](l, reply.Text, &opts)
		if ferr == nil {
			return v, nil
		}
		lastErr = ferr
	}
	return zero, notConverged(lastErr, steps)
}

// toolLoop is the state of one run of the tool-calling agent loop.
type toolLoop struct {
	defs     []ToolDef
	byName   map[string]Tool
	msgs     []Message
	parallel bool
}

// newToolLoop returns the state for a run that starts with the system and
// user turns for prompt.
func newToolLoop(prompt string, tools []Tool, opts *Options) *toolLoop {
	l := &toolLoop{
		defs:     make([]ToolDef, len(tools)),
		byName:   make(map[string]Tool, len(tools)),
		msgs:     make([]Message, 0, 8),
		parallel: opts.ParallelTools,
	}
	for i, t := range tools {
		l.defs[i] = t.Def
		l.byName[t.Def.Name] = t
	}
	if opts.System != "" {
		l.msgs = append(l.msgs, Message{Role: roleSystem, Content: opts.System})
	}
	l.msgs = append(l.msgs, opts.userMessage(prompt))
	return l
}

// finalizeTurn coerces the final text of a turn into T. When the text does
// not coerce, it adds the text and the repair prompt to the conversation and
// returns the parse error.
func finalizeTurn[T any](l *toolLoop, text string, opts *Options) (T, error) {
	v, repair, err := finalize[T](text, *opts)
	if err != nil {
		l.msgs = append(l.msgs,
			Message{Role: roleAssistant, Content: text},
			Message{Role: roleUser, Content: repair},
		)
	}
	return v, err
}

// notConverged returns the error for a loop that used all of its steps: the
// last parse error, or ErrNoConvergence when there was none.
func notConverged(lastErr error, steps int) error {
	if lastErr != nil {
		return lastErr
	}
	return xerr.New(ErrNoConvergence, "promptr: tool loop did not converge within %d steps", steps)
}

// runCalls echoes the assistant's tool-call turn, runs the calls, and adds
// each result as a tool turn, so the model can use the results on the next
// turn. The results keep the request order, also when the calls run
// concurrently.
func (l *toolLoop) runCalls(ctx context.Context, calls []ToolCall) {
	l.msgs = append(l.msgs, Message{Role: roleAssistant, ToolCalls: calls})
	var results []string
	if l.parallel && len(calls) > 1 {
		results = runParallel(ctx, l.byName, calls)
	} else {
		results = make([]string, len(calls))
		for i, call := range calls {
			results[i] = dispatch(ctx, l.byName, call)
		}
	}
	for i, call := range calls {
		l.msgs = append(l.msgs, Message{Role: roleTool, ToolCallID: call.ID, Content: results[i]})
	}
}

// runParallel runs each tool call of one model turn in its own goroutine and
// returns the results in request order. The calls of one turn are
// independent. Each goroutine writes only its own slot, so no result is shared
// between them.
func runParallel(ctx context.Context, byName map[string]Tool, calls []ToolCall) []string {
	results := make([]string, len(calls))
	var wg sync.WaitGroup
	for i, call := range calls {
		wg.Go(func() { results[i] = dispatch(ctx, byName, call) })
	}
	wg.Wait()
	return results
}

// dispatch runs one tool call, returning the result JSON, or an error message as
// a string that is fed back to the model so it can recover (an unknown tool or a
// handler failure does not abort the whole run).
func dispatch(ctx context.Context, byName map[string]Tool, call ToolCall) string {
	t, ok := byName[call.Name]
	if !ok {
		return fmt.Sprintf("error: unknown tool %q", call.Name)
	}
	out, err := t.Invoke(ctx, call.Arguments)
	if err != nil {
		return "error: " + err.Error()
	}
	return out
}

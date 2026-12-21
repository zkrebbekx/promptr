package promptr

import "errors"

// The errors below are the kinds of failure that promptr and its providers
// return. Test for them with errors.Is. The text of a returned error gives the
// details, for example the client name or the provider.
var (
	// ErrNoProvider means that a Registry has no Provider for a client name.
	ErrNoProvider = errors.New("promptr: no provider registered for client")
	// ErrNoProviders means that Fallback or RoundRobin received no providers.
	ErrNoProviders = errors.New("promptr: no providers")
	// ErrUnsupported means that a provider does not implement the call, for
	// example RunTools with a provider that is not a ToolProvider.
	ErrUnsupported = errors.New("promptr: provider does not support the call")
	// ErrNoConvergence means that the tool loop used all of its steps
	// without a final answer.
	ErrNoConvergence = errors.New("promptr: tool loop did not converge")
	// ErrNoAPIKey means that a provider client has an empty API key.
	ErrNoAPIKey = errors.New("promptr: empty API key")
	// ErrEmptyResponse means that a provider replied with HTTP 200 but with
	// no choice or candidate to read.
	ErrEmptyResponse = errors.New("promptr: response has no content")
)

// APIError is the error that a provider returns when the model API replies
// with a status other than 200 OK. Use errors.As to read the status code, for
// example to retry on 429 or 5xx.
type APIError struct {
	// Provider is the provider name, for example "openai".
	Provider string
	// StatusCode is the HTTP status code, for example 429.
	StatusCode int
	// Status is the HTTP status line, for example "429 Too Many Requests".
	Status string
	// Message is the error message from the response body, or "" when the
	// body has none.
	Message string
}

// Error returns "provider: status", followed by ": message" when the response
// gave a message.
func (e *APIError) Error() string {
	if e.Message == "" {
		return e.Provider + ": " + e.Status
	}
	return e.Provider + ": " + e.Status + ": " + e.Message
}

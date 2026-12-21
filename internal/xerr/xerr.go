// Package xerr makes an error that has a formatted message and that matches a
// sentinel error with errors.Is.
package xerr

import "fmt"

type kindError struct {
	kind error
	msg  string
}

// New returns an error with the message fmt.Sprintf(format, args...). The
// error matches kind with errors.Is, but kind's text is not in the message.
func New(kind error, format string, args ...any) error {
	return &kindError{kind: kind, msg: fmt.Sprintf(format, args...)}
}

func (e *kindError) Error() string { return e.msg }

func (e *kindError) Unwrap() error { return e.kind }

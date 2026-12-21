package promptr_test

import "errors"

// The errors that the test providers return.
var (
	errBoom = errors.New("boom")
	errDown = errors.New("down")
)

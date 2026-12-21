package promptr

import (
	"errors"

	. "github.com/smartystreets/goconvey/convey"
)

// The errors that the test providers, tools and validators return.
var (
	errKaboom       = errors.New("kaboom")
	errNameTooShort = errors.New("name too short")
	errNope         = errors.New("nope")
	errTooYoung     = errors.New("too young")
	errX            = errors.New("x")
)

// as asserts that v holds a T and returns it. A failed assertion fails the
// Convey block instead of panicking the test binary.
func as[T any](v any) T {
	t, ok := v.(T)
	So(ok, ShouldBeTrue)
	return t
}

package anthropic

import . "github.com/smartystreets/goconvey/convey"

// as asserts that v holds a T and returns it. A failed assertion fails the
// Convey block instead of panicking the test binary.
func as[T any](v any) T {
	t, ok := v.(T)
	So(ok, ShouldBeTrue)
	return t
}

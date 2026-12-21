package promptr_test

import (
	"context"
	"errors"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	"github.com/zkrebbekx/promptr"
)

func TestAPIError(t *testing.T) {
	Convey("Given an APIError", t, func() {
		e := &promptr.APIError{Provider: "openai", StatusCode: 429, Status: "429 Too Many Requests"}

		Convey("When it has no message, Error gives the provider and status", func() {
			So(e.Error(), ShouldEqual, "openai: 429 Too Many Requests")
		})

		Convey("When it has a message, Error adds the message", func() {
			e.Message = "slow down"
			So(e.Error(), ShouldEqual, "openai: 429 Too Many Requests: slow down")
		})
	})
}

func TestErrorKinds(t *testing.T) {
	ctx := context.Background()

	Convey("Given a Registry without the client", t, func() {
		reg := promptr.Registry{}

		Convey("When the missing client completes, the error is ErrNoProvider", func() {
			_, err := reg.Get("missing").Complete(ctx, nil)
			So(errors.Is(err, promptr.ErrNoProvider), ShouldBeTrue)
			So(err.Error(), ShouldEqual, `promptr: no provider registered for client "missing"`)
		})
	})

	Convey("Given Fallback and RoundRobin with no providers", t, func() {
		Convey("When they complete, the errors are ErrNoProviders", func() {
			_, ferr := promptr.Fallback().Complete(ctx, nil)
			_, rerr := promptr.RoundRobin().Complete(ctx, nil)
			So(errors.Is(ferr, promptr.ErrNoProviders), ShouldBeTrue)
			So(errors.Is(rerr, promptr.ErrNoProviders), ShouldBeTrue)
			So(ferr.Error(), ShouldEqual, "promptr: Fallback has no providers")
		})
	})

	Convey("Given a provider without tool support", t, func() {
		Convey("When RunTools runs, the error is ErrUnsupported", func() {
			_, err := promptr.RunTools[string](ctx, promptr.Fallback(), "x", nil, promptr.Options{})
			So(errors.Is(err, promptr.ErrUnsupported), ShouldBeTrue)
		})
	})
}

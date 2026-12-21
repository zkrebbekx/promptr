package wire_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	"github.com/zkrebbekx/promptr"
	"github.com/zkrebbekx/promptr/internal/wire"
)

// server returns a test server that replies with status and body, and
// records the last request.
func server(status int, body string, got *http.Request) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
}

func TestCall(t *testing.T) {
	Convey("Given a server that replies with JSON", t, func() {
		var got http.Request
		srv := server(http.StatusTeapot, `{"a":1}`, &got)
		defer srv.Close()
		header := http.Header{}
		header.Set("X-Key", "k")
		req := &wire.Request{Provider: "p", Client: srv.Client(), URL: srv.URL, Header: header, Body: map[string]int{"b": 2}}

		Convey("When Call runs, it sends JSON with the headers and decodes the reply", func() {
			var out struct{ A int }
			st, err := req.Call(t.Context(), wire.MaxBody, &out)
			So(err, ShouldBeNil)
			So(out.A, ShouldEqual, 1)
			So(st.Code, ShouldEqual, http.StatusTeapot)
			So(got.Header.Get("X-Key"), ShouldEqual, "k")
			So(got.Header.Get("Content-Type"), ShouldEqual, "application/json")

			Convey("Then Error makes an APIError from the status", func() {
				var apiErr *promptr.APIError
				So(errors.As(req.Error(st, "m"), &apiErr), ShouldBeTrue)
				So(apiErr.Provider, ShouldEqual, "p")
				So(apiErr.StatusCode, ShouldEqual, http.StatusTeapot)
				So(apiErr.Message, ShouldEqual, "m")
			})
		})
	})

	Convey("Given a server that replies with text that is not JSON", t, func() {
		var got http.Request
		srv := server(http.StatusBadGateway, "<html>", &got)
		defer srv.Close()
		req := &wire.Request{Provider: "p", Client: srv.Client(), URL: srv.URL, Body: 1}

		Convey("When Call runs, the error names the provider and the status", func() {
			var out struct{}
			_, err := req.Call(t.Context(), wire.MaxBody, &out)
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldStartWith, "p: decode response (502 Bad Gateway)")
		})
	})

	Convey("Given a body that does not encode as JSON", t, func() {
		req := &wire.Request{Provider: "p", Client: http.DefaultClient, URL: "http://127.0.0.1:0", Body: func() {}}

		Convey("When Call runs, it returns the encode error before a request", func() {
			_, err := req.Call(t.Context(), wire.MaxBody, new(any))
			So(err, ShouldNotBeNil)
		})
	})
}

func TestStream(t *testing.T) {
	Convey("Given a server that fails a stream request", t, func() {
		var got http.Request
		srv := server(http.StatusTooManyRequests, " slow down \n", &got)
		defer srv.Close()
		req := &wire.Request{Provider: "p", Client: srv.Client(), URL: srv.URL, Body: 1}

		Convey("When Stream runs, the error is an APIError with the trimmed body", func() {
			body, err := req.Stream(t.Context())
			So(body, ShouldBeNil)
			var apiErr *promptr.APIError
			So(errors.As(err, &apiErr), ShouldBeTrue)
			So(apiErr.Message, ShouldEqual, "slow down")
		})
	})

	Convey("Given a server that streams events", t, func() {
		var got http.Request
		srv := server(http.StatusOK, "data: a\n\ndata: b\n", &got)
		defer srv.Close()
		req := &wire.Request{Provider: "p", Client: srv.Client(), URL: srv.URL, Body: 1}

		Convey("When Stream runs, it returns the open body", func() {
			body, err := req.Stream(t.Context())
			So(err, ShouldBeNil)
			raw, rerr := io.ReadAll(body)
			So(rerr, ShouldBeNil)
			So(body.Close(), ShouldBeNil)
			So(string(raw), ShouldEqual, "data: a\n\ndata: b\n")
		})
	})
}

func TestEvents(t *testing.T) {
	Convey("Given an event stream with comments, payloads and a [DONE]", t, func() {
		src := "event: x\ndata: one\n: note\ndata:  two \ndata: [DONE]\ndata: three\n"

		Convey("When Events reads it, it gives each payload up to [DONE]", func() {
			var got []string
			wire.Events(strings.NewReader(src), func(d []byte) bool {
				got = append(got, string(d))
				return true
			})
			So(got, ShouldResemble, []string{"one", "two"})
		})

		Convey("When the callback returns false, Events stops", func() {
			var got []string
			wire.Events(strings.NewReader(src), func(d []byte) bool {
				got = append(got, string(d))
				return false
			})
			So(got, ShouldResemble, []string{"one"})
		})
	})
}

func TestSend(t *testing.T) {
	Convey("Given a cancelled context and a channel that nobody reads", t, func() {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		ch := make(chan int)

		Convey("When Send runs, it returns false", func() {
			So(wire.Send(ctx, ch, 1), ShouldBeFalse)
		})
	})
}

func TestTextStream(t *testing.T) {
	Convey("Given an event stream of texts", t, func() {
		body := io.NopCloser(strings.NewReader("data: a\ndata: \ndata: b\ndata: stop\ndata: c\n"))

		Convey("When TextStream reads it, it sends each text up to the stop", func() {
			ch := wire.TextStream(t.Context(), body, func(d []byte) (string, bool) {
				s := string(d)
				return s, s != "stop"
			})
			var got []string
			for s := range ch {
				got = append(got, s)
			}
			So(got, ShouldResemble, []string{"a", "b", "stop"})
		})
	})
}

func TestToolStream(t *testing.T) {
	handle := func(turn *wire.Turn, d []byte) bool {
		kind, rest, _ := strings.Cut(string(d), " ")
		switch kind {
		case "text":
			return turn.Text(rest)
		case "call":
			id, name, _ := strings.Cut(rest, " ")
			turn.Call(len(id)-1, id, name)
		case "args":
			turn.Args(0, rest)
			turn.Args(9, "lost")
		}
		return true
	}

	Convey("Given a turn that streams text only", t, func() {
		body := io.NopCloser(strings.NewReader("data: text he\ndata: text llo\n"))

		Convey("When the deltas are drained, Reply gives the full text", func() {
			ts := wire.ToolStream(t.Context(), body, handle)
			var got []string
			for s := range ts.Deltas {
				got = append(got, s)
			}
			reply, err := ts.Reply()
			So(err, ShouldBeNil)
			So(got, ShouldResemble, []string{"he", "llo"})
			So(reply, ShouldResemble, promptr.Reply{Text: "hello"})
		})
	})

	Convey("Given a turn that streams a tool call in fragments", t, func() {
		body := io.NopCloser(strings.NewReader("data: call a f\ndata: args {\"x\"\ndata: args :1}\ndata: call a \n"))

		Convey("When the deltas are drained, Reply gives the call with its joined arguments", func() {
			ts := wire.ToolStream(t.Context(), body, handle)
			for range ts.Deltas {
			}
			reply, err := ts.Reply()
			So(err, ShouldBeNil)
			So(reply.Calls, ShouldResemble, []promptr.ToolCall{{ID: "a", Name: "f", Arguments: `{"x":1}`}})
		})
	})

	Convey("Given a cancelled context", t, func() {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		body := io.NopCloser(strings.NewReader("data: text a\ndata: text b\n"))

		Convey("When nobody reads the deltas, the stream stops", func() {
			ts := wire.ToolStream(ctx, body, handle)
			reply, err := ts.Reply()
			So(err, ShouldBeNil)
			So(reply.Text, ShouldEqual, "a")
		})
	})
}

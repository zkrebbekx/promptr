package xerr_test

import (
	"errors"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	"github.com/zkrebbekx/promptr/internal/xerr"
)

var errKind = errors.New("kind")

func TestNew(t *testing.T) {
	Convey("Given an error made with New", t, func() {
		err := xerr.New(errKind, "client %q failed", "a")

		Convey("When it is printed, the text is the formatted message only", func() {
			So(err.Error(), ShouldEqual, `client "a" failed`)
		})

		Convey("When it is tested with errors.Is, it matches the kind", func() {
			So(errors.Is(err, errKind), ShouldBeTrue)
		})
	})
}

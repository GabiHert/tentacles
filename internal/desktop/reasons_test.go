package desktop

import (
	"errors"
	"testing"

	"tentacles/internal/remote"
)

// What the tentacles command there says is written for people, so it is what
// they read. Anything else that a failed command printed may be noise.
func TestTheReasonOfTheOtherMacIsShown(t *testing.T) {
	// An empty message here stands for the general one.
	for _, c := range []struct{ detail, want string }{
		{"tentacles: no installed extension runs containers; tentacles extend orbstack adds one", "No installed extension runs containers; tentacles extend orbstack adds one"},
		{"tentacles: p-1 is not running", "p-1 is not running"},
		{"tentacles:", ""},
		{"zsh: segmentation fault", ""},
		{"", ""},
	} {
		if got := asError(&remote.Error{Detail: c.detail}); got.Message != c.want || got.Code != "failed" {
			t.Errorf("%q: %+v", c.detail, got)
		}
	}
	if got := asError(errors.New("other")); got.Message != "other" {
		t.Error(got)
	}
}

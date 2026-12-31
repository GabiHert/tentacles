package wired

import (
	"net"
	"testing"
	"time"
)

// These only look at this Mac: no name of another one is asked for.
func TestWithoutAWiredWay(t *testing.T) {
	start := time.Now()
	if got := Find(t.Context(), "192.0.2.1"); got != nil {
		t.Fatal(got)
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatal("an address that is not a .local name took", d)
	}
	if Up("lo0") || Up("nothing0") {
		t.Fatal("neither has a cable")
	}
	for _, i := range links() {
		if i.Flags&net.FlagLoopback != 0 || !Up(i.Name) {
			t.Fatal(i)
		}
	}
}

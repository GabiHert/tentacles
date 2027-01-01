package wired

import (
	"net"
	"slices"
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

func TestASilentInterfaceIsNotWaitedFor(t *testing.T) {
	on := []net.Interface{{Name: "silent"}, {Name: "en91"}, {Name: "en90"}}
	silent := make(chan struct{})
	defer close(silent)
	got := gather(on, func(i net.Interface) []string {
		if i.Name == "silent" {
			<-silent
		}
		return []string{"fe80::1%" + i.Name}
	})
	if !slices.Equal(got, []string{"fe80::1%en90", "fe80::1%en91"}) {
		t.Fatal(got)
	}
	if got := gather(on[1:], func(net.Interface) []string { return nil }); got != nil {
		t.Fatal(got)
	}
	// The first to answer may not have the Mac.
	got = gather(on[1:], func(i net.Interface) []string {
		if i.Name == "en91" {
			return nil
		}
		time.Sleep(2 * others)
		return []string{i.Name}
	})
	if !slices.Equal(got, []string{"en90"}) {
		t.Fatal(got)
	}
}

// What a USB cable makes here, if anything: Ethernet, and never Wi-Fi or a
// virtual machine's.
func TestUSBInterfaces(t *testing.T) {
	wifi, linked := physical("IEEE80211"), links()
	for _, name := range usb() {
		if slices.Contains(wifi, name) {
			t.Error(name, "is Wi-Fi")
		}
		if i, err := net.InterfaceByName(name); err == nil && addressed(*i) && Up(name) && !slices.ContainsFunc(linked, func(i net.Interface) bool { return i.Name == name }) {
			t.Error(name, "has a link and is not looked at")
		}
	}
	t.Log(usb(), linked)
}

func TestAddressed(t *testing.T) {
	lo, err := net.InterfaceByName("lo0")
	if err != nil || !addressed(*lo) || addressed(net.Interface{Index: 1 << 20, Name: "nothing0"}) {
		t.Fatal(err)
	}
}

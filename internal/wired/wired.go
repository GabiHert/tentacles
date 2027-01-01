// Package wired finds another Mac on the wired interfaces of this one: a USB-C
// or Thunderbolt cable between the two, or Ethernet. It only looks, and
// changes no network setting.
package wired

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"tentacles/internal/sensors"
)

const (
	// lookup is how long the other Mac has to answer on one interface, and
	// dial how long its SSH port has. A cable answers in a few milliseconds.
	lookup = 400 * time.Millisecond
	dial   = 300 * time.Millisecond
	// others is how much longer the other interfaces have after the first one
	// answered: most of them, such as a phone, lead to no Mac.
	others = 50 * time.Millisecond
)

// Find returns the addresses of a .local name that answer over SSH on a wired
// interface of this Mac, as fe80::1%bridge0. Such an address exists on every
// interface with a link, needs no setup, and can only leave through the
// interface it names. Without a wired link it returns at once.
func Find(ctx context.Context, name string) []string {
	if !strings.HasSuffix(strings.ToLower(name), ".local") {
		return nil
	}
	return gather(links(), func(i net.Interface) (found []string) {
		for _, a := range resolve(i.Index, name, lookup) {
			if addr := a.WithZone(i.Name).String(); answers(ctx, addr) {
				found = append(found, addr)
			}
		}
		return found
	})
}

// gather asks all interfaces at once, and does not wait for the silent ones
// once another has answered.
func gather(on []net.Interface, ask func(net.Interface) []string) (found []string) {
	answers := make(chan []string, len(on))
	for _, i := range on {
		go func() { answers <- ask(i) }()
	}
	var late <-chan time.Time
	for range on {
		select {
		case a := <-answers:
			if found = append(found, a...); len(a) > 0 && late == nil {
				late = time.After(others)
			}
		case <-late:
			slices.Sort(found)
			return found
		}
	}
	slices.Sort(found)
	return found
}

// links are the wired interfaces that have a link now.
func links() []net.Interface {
	all, err := net.Interfaces()
	if err != nil {
		return nil
	}
	const up = net.FlagUp | net.FlagRunning
	all = slices.DeleteFunc(all, func(i net.Interface) bool {
		return i.Flags&up != up || i.Flags&net.FlagLoopback != 0 || !Up(i.Name)
	})
	if len(all) == 0 {
		return nil
	}
	// macOS leaves the network of a USB-C cable out of its list of hardware on
	// the Mac that is the USB host. Its name changes with every plug.
	hardware, cable := physical(""), usb()
	return slices.DeleteFunc(all, func(i net.Interface) bool {
		return !slices.Contains(hardware, i.Name) && !(slices.Contains(cable, i.Name) && addressed(i))
	})
}

// addressed says whether macOS gave an interface an IPv4 address, if only one
// it made up. A USB-C cable makes a second interface without one, which seems
// to be for macOS itself.
func addressed(i net.Interface) bool {
	addrs, _ := i.Addrs()
	return slices.ContainsFunc(addrs, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.IP.To4() != nil
	})
}

// Useless says that a cable seems to go to another Mac and makes no network:
// mostly because the accessory was not allowed yet.
func Useless() bool {
	return sensors.MaybeMac() && !Up("bridge0") && !slices.ContainsFunc(usb(), Up)
}

func answers(ctx context.Context, addr string) bool {
	d := net.Dialer{Timeout: dial}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(addr, "22"))
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// WiFi says whether what this Mac sends to a name goes out over Wi-Fi.
func WiFi(ctx context.Context, name string) bool {
	// Nothing is sent: a UDP socket only picks the way out.
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "udp", net.JoinHostPort(name, "22"))
	if err != nil {
		return false
	}
	defer c.Close()
	local, err := netip.ParseAddrPort(c.LocalAddr().String())
	if err != nil {
		return false
	}
	out := local.Addr().Unmap()
	wifi := physical("IEEE80211")
	all, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, i := range all {
		if !slices.Contains(wifi, i.Name) || out.Zone() != "" && out.Zone() != i.Name {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(net.IP(out.AsSlice())) {
				return true
			}
		}
	}
	return false
}

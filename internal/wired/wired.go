// Package wired finds another Mac on the wired interfaces of this one: a
// Thunderbolt cable between the two, or Ethernet. It only looks, and changes
// no network setting.
package wired

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"tentacles/internal/sensors"
)

const (
	// lookup is how long the other Mac has to answer on one interface, and
	// dial how long its SSH port has. A cable answers in a few milliseconds.
	lookup = 400 * time.Millisecond
	dial   = 300 * time.Millisecond
)

// Find returns the addresses of a .local name that answer over SSH on a wired
// interface of this Mac, as fe80::1%bridge0. Such an address exists on every
// interface with a link, needs no setup, and can only leave through the
// interface it names. Without a wired link it returns at once.
func Find(ctx context.Context, name string) []string {
	if !strings.HasSuffix(strings.ToLower(name), ".local") {
		return nil
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		found []string
	)
	for _, i := range links() {
		wg.Go(func() {
			for _, a := range resolve(i.Index, name, lookup) {
				addr := a.WithZone(i.Name).String()
				if answers(ctx, addr) {
					mu.Lock()
					found = append(found, addr)
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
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
	names := physical("")
	return slices.DeleteFunc(all, func(i net.Interface) bool { return !slices.Contains(names, i.Name) })
}

// Useless says that a USB-C cable goes to another Mac and makes no network, as
// charging cables do: they have no Thunderbolt.
func Useless() bool { return sensors.MacConnected() && !Up("bridge0") }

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

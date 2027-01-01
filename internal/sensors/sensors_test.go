package sensors

import "testing"

// The lists are what two MacBooks said with a USB-C charging cable between
// them, one on a dock and the other on its own charger. What a Mac says with
// that charger taken away is only expected: nobody has seen it yet.
func TestAnotherMacAtAPort(t *testing.T) {
	var (
		empty  = port{}
		dock   = port{vendor: 0x2109, dual: true}
		gives  = port{vendor: apple, dual: true, gives: true}
		takes  = port{vendor: apple, dual: true}
		hidden = port{dual: true, gives: true} // before the owner allowed it
		brick  = port{vendor: apple}           // an Apple charger only gives
	)
	for name, c := range map[string]struct {
		ports          []port
		watts          int
		fromMac, maybe bool
	}{
		"the Mac on the dock":         {[]port{gives, dock, empty}, 65, false, true},
		"the Mac on its own charger":  {[]port{takes, empty, empty}, 30, false, true},
		"its charger taken away":      {[]port{takes, empty, empty}, 15, true, true},
		"power of an unknown size":    {[]port{takes}, 0, true, true},
		"not allowed yet":             {[]port{hidden, dock, empty}, 65, false, true},
		"a dock and no cable":         {[]port{empty, dock, empty}, 15, false, false},
		"a small charger of Apple's":  {[]port{brick, empty}, 15, false, false},
		"macOS does not say anything": {nil, 15, false, false},
	} {
		maybe := false
		for _, p := range c.ports {
			maybe = maybe || p.maybeMac()
		}
		if got := fromMac(c.ports, c.watts); got != c.fromMac || maybe != c.maybe {
			t.Errorf("%s: from a Mac %v, maybe a Mac %v", name, got, maybe)
		}
	}
}

func TestReadThisMac(t *testing.T) {
	if r, err := Read(); err == nil && r.FromMac && !r.OnAC {
		t.Fatal(r)
	}
	t.Log(usbPorts(), MaybeMac())
}

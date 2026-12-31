package remote

// Which way to the other Mac: a cable when there is one, or whatever macOS
// picks, as before. The way is chosen for every command, and only the address
// changes: the user, the port, the SSH key and the host key that must match
// are those of the saved name.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	homedir "tentacles/internal/home"
	"tentacles/internal/wired"
)

// Connection is how this Mac reaches another one.
type Connection string

const (
	Cable   Connection = "cable"
	WiFi    Connection = "wifi"
	Network Connection = "network" // neither for sure, such as a VPN
)

// Finder looks for ways to other Macs.
type Finder interface {
	// Wired returns the addresses of a Mac that answer on a wired interface of
	// this one, as fe80::1%bridge0.
	Wired(ctx context.Context, name string) []string
	// Up says whether that interface still has a link.
	Up(iface string) bool
	// WiFi says whether this Mac reaches the name over Wi-Fi otherwise.
	WiFi(ctx context.Context, name string) bool
}

type thisMac struct{}

func (thisMac) Wired(ctx context.Context, name string) []string { return wired.Find(ctx, name) }
func (thisMac) Up(iface string) bool                            { return wired.Up(iface) }
func (thisMac) WiFi(ctx context.Context, name string) bool      { return wired.WiFi(ctx, name) }

// Ways is a variable for the fake Macs. Nil is this Mac's real network, or no
// cable at all with TENTACLES_HOME set, so that a test never looks around.
var Ways Finder

func ways() Finder {
	if Ways == nil && os.Getenv("TENTACLES_HOME") == "" {
		return thisMac{}
	}
	return Ways
}

// route is a way to a Mac; the zero one is the usual way.
type route struct {
	name    string // the saved name, in lower case
	address string // on a wired interface
}

func (v route) wired() bool { return v.address != "" }

func (v route) iface() string {
	_, iface, _ := strings.Cut(v.address, "%")
	return iface
}

// options point ssh at the cable. The host key must be the one saved for the
// name, and nothing of the person's own configuration may lead elsewhere.
func (v route) options() []string {
	if !v.wired() {
		return nil
	}
	return []string{"-o", "HostName=" + strings.ReplaceAll(v.address, "%", "%%"), "-o", "HostKeyAlias=" + v.name,
		"-o", "ProxyCommand=none", "-o", "ControlPath=none"}
}

// route finds a cable to the Mac. Not finding one costs a few milliseconds.
func (r Client) route(ctx context.Context) route {
	_, name, ok := strings.Cut(string(r.Host), "@")
	w := ways()
	if !ok || w == nil || r.noCable {
		return route{}
	}
	name = strings.ToLower(name)
	for _, a := range w.Wired(ctx, name) {
		v := route{name, a}
		if v.iface() != "" && r.cable(ctx, v) {
			return v
		}
	}
	return route{}
}

// farEnd prints the interface of the other Mac that a connection came in by,
// and its type.
const farEnd = `i=${SSH_CONNECTION% *}; i=${i##*%}; echo "interface: $i"; /sbin/ifconfig -v "$i" | grep "type:" || :`

// cable says whether an address is the same Mac, with a cable at its end too:
// through a router, a wired Mac also reaches one that is on Wi-Fi. That Mac
// says so itself, after ssh checked its key, and it is remembered: the address
// belongs to that one interface.
func (r Client) cable(ctx context.Context, v route) bool {
	if known, ok := v.recall(); ok {
		return known
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := r.command(ctx, v, farEnd).Output()
	if err != nil {
		return false // not remembered: another try may do better
	}
	text := string(out)
	name, rest, _ := strings.Cut(strings.TrimPrefix(text, "interface: "), "\n")
	is := strings.HasPrefix(text, "interface: ") && name != "" && !strings.Contains(name, ":") &&
		!strings.Contains(rest, "type: Wi-Fi")
	v.remember(is)
	return is
}

// over runs f the best way there is and, when a cable fails, once more the
// usual way: if nothing ran there yet or, with r.again, if running it twice
// does no harm. f returns what ssh printed to stderr, and starts afresh when
// called again.
func (r Client) over(ctx context.Context, f func(ctx context.Context, via route) (stderr string, err error)) error {
	via := r.route(ctx)
	if !via.wired() {
		_, err := f(ctx, via)
		r.answered(err, "")
		return err
	}
	watched, stop := via.watch(ctx)
	said, err := f(watched, via)
	unplugged := errors.Is(context.Cause(watched), errUnplugged)
	stop()
	if err != nil && unplugged && ctx.Err() == nil {
		err = failure(ErrNoAnswer, errUnplugged.Error())
	}
	lost := errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrKeyChanged)
	if !lost {
		r.answered(err, Cable)
		return err
	}
	if ctx.Err() != nil {
		return err
	}
	via.forget()
	if !r.again && !neverStarted(said) {
		var e *Error
		if errors.As(err, &e) {
			e.cable = true
		}
		return err
	}
	_, err = f(ctx, route{})
	r.answered(err, "")
	return err
}

// repeatable is a Client whose commands may run twice without harm.
func (r Client) repeatable() Client {
	r.again = true
	return r
}

// answered tells the caller which way worked. Empty is the usual way.
func (r Client) answered(err error, by Connection) {
	if r.Connected == nil || errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrKeyChanged) {
		return
	}
	if by == "" {
		by = r.usual()
	}
	r.Connected(by)
}

func (r Client) usual() Connection {
	_, name, _ := strings.Cut(string(r.Host), "@")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if w := ways(); w != nil && w.WiFi(ctx, name) {
		return WiFi
	}
	return Network
}

// neverStarted says that ssh gave up before any command could run there.
func neverStarted(stderr string) bool {
	return keyChanged(stderr) || has(stderr, "ssh: connect to host", "Permission denied (")
}

var errUnplugged = errors.New("the cable was unplugged")

// watchEvery is how often the link is looked at while a command uses it.
var watchEvery = 500 * time.Millisecond

// watch ends the context when the cable is out, instead of leaving ssh to
// notice, which takes it most of a minute.
func (v route) watch(ctx context.Context) (context.Context, func()) {
	watched, cancel := context.WithCancelCause(ctx)
	w := ways()
	go func() {
		t := time.NewTicker(watchEvery)
		defer t.Stop()
		for down := 0; down < 2; { // twice in a row, not a blink
			select {
			case <-watched.Done():
				return
			case <-t.C:
			}
			if down++; w.Up(v.iface()) {
				down = 0
			}
		}
		cancel(errUnplugged)
	}()
	return watched, func() { cancel(nil) }
}

// command is ssh running a script there, one way.
func (r Client) command(ctx context.Context, via route, script string) *exec.Cmd {
	args := append([]string{"-n"}, via.options()...)
	args = append(args, options()...)
	c := exec.CommandContext(ctx, "ssh", append(args, string(r.Host), script)...)
	c.WaitDelay = waitDelay
	return c
}

// resuming passes on what a command prints and, when the command runs again
// from the start, leaves out what was already passed on.
type resuming struct {
	w          io.Writer
	sent, skip int64
}

func (o *resuming) Write(p []byte) (int, error) {
	n := len(p)
	if o.skip > 0 {
		cut := min(o.skip, int64(len(p)))
		o.skip -= cut
		p = p[cut:]
	}
	if len(p) > 0 {
		wrote, err := o.w.Write(p)
		o.sent += int64(wrote)
		if err != nil {
			return n - len(p) + wrote, err
		}
	}
	return n, nil
}

func (o *resuming) restart() { o.skip = o.sent }

// --- What is known of each address. It only saves asking again: ssh checks
// the host key every time.

type farSide struct {
	Cable bool      `json:"cable"`
	At    time.Time `json:"at"`
}

func (s farSide) fresh() bool {
	age := time.Since(s.At)
	return age >= 0 && (age < 10*time.Minute || s.Cable && age < 24*time.Hour)
}

var waysMu sync.Mutex

func waysPath() (string, error) {
	dir, err := homedir.Dir()
	return filepath.Join(dir, ".config", "tentacles", "ways.json"), err
}

func readWays() map[string]farSide {
	all := map[string]farSide{}
	if path, err := waysPath(); err == nil {
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &all) != nil {
			return map[string]farSide{} // a broken file is replaced
		}
	}
	for k, s := range all {
		if !s.fresh() {
			delete(all, k)
		}
	}
	return all
}

func (v route) key() string { return v.name + " " + v.address }

func (v route) recall() (cable, ok bool) {
	waysMu.Lock()
	defer waysMu.Unlock()
	s, ok := readWays()[v.key()]
	return s.Cable, ok
}

func (v route) remember(cable bool) {
	editWays(func(all map[string]farSide) { all[v.key()] = farSide{cable, time.Now()} })
}

func (v route) forget() { editWays(func(all map[string]farSide) { delete(all, v.key()) }) }

// editWays saves what it can: nothing depends on it.
func editWays(edit func(map[string]farSide)) {
	waysMu.Lock()
	defer waysMu.Unlock()
	path, err := waysPath()
	if err != nil {
		return
	}
	all := readWays()
	edit(all)
	b, err := json.Marshal(all)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	f, err := os.CreateTemp(filepath.Dir(path), "ways-*") // made 0600
	if err != nil {
		return
	}
	defer os.Remove(f.Name()) // gone already when the rename worked
	_, err = f.Write(append(b, '\n'))
	if errors.Join(err, f.Close()) == nil {
		_ = os.Rename(f.Name(), path)
	}
}

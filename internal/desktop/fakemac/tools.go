package fakemac

// What each fake does with what it was run with.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tentacles/internal/report"
)

const marker = "-fakemac"

// Main runs a fake and exits when the program was started as one. Otherwise it
// does nothing.
func Main() {
	if len(os.Args) < 4 || os.Args[1] != marker {
		return
	}
	w := &World{Dir: os.Args[2]}
	tool, args := os.Args[3], os.Args[4:]
	// A fake does not outlive the program that started it, however that ends.
	go func(parent int) {
		for os.Getppid() == parent {
			time.Sleep(200 * time.Millisecond)
		}
		os.Exit(1)
	}(os.Getppid())
	if os.Getenv(Record) != "" {
		// One line per call, so that a test can search arguments and environment.
		env, _ := json.Marshal(os.Environ())
		w.log("calls", "%s %q env=%s", tool, args, env)
	}
	os.Exit(w.run(tool, args))
}

func (w *World) run(tool string, args []string) int {
	switch tool {
	case "ssh":
		return w.ssh(args)
	case "scp":
		return w.copy(addrOf(args[len(args)-1]), "scp", 255)
	case "rsync":
		return w.rsync(args)
	case "ssh-copy-id":
		return w.copyID(args)
	case "ssh-keygen":
		return keygen(args)
	case "ssh-keyscan":
		addr := args[len(args)-1]
		if m, err := w.Get(addr); err == nil && !m.Down {
			fmt.Printf("%s ssh-ed25519 %s\n", addr, KeyBlob(addr))
		}
		return 0
	}
	return 2
}

// addrOf takes the address out of user@address or user@address:path.
func addrOf(s string) string {
	_, after, ok := strings.Cut(s, "@")
	if !ok {
		return ""
	}
	addr, _, _ := strings.Cut(after, ":")
	return strings.ToLower(addr)
}

func say(code int, format string, args ...any) int {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	return code
}

// reach waits as that Mac would, and answers for one that cannot be reached.
func (w *World) reach(addr string) (Mac, int) {
	m, err := w.Get(addr)
	if err != nil || m.Down {
		return m, say(255, "ssh: connect to host %s port 22: Operation timed out", addr)
	}
	time.Sleep(time.Duration(m.DelayMS) * time.Millisecond)
	if m, err = w.Get(addr); err != nil || m.Down {
		return m, say(255, "Connection closed by %s port 22", addr)
	}
	if due(m) {
		w.Set(addr, settle)
		m, _ = w.Get(addr)
	}
	if m.KeyChanged {
		return m, say(255, "@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @\nHost key verification failed.")
	}
	return m, 0
}

func (w *World) copy(addr, what string, code int) int {
	m, bad := w.reach(addr)
	if bad != 0 {
		return bad
	}
	if msg, ok := m.Fail[what]; ok {
		return say(code, "%s", msg)
	}
	return 0
}

func (w *World) rsync(args []string) int {
	if to := cableOf(args); to != "" && !w.Up(to) {
		return say(255, "ssh: connect to host fe80::1%%%s port 22: No route to host", to)
	}
	from, to := args[len(args)-2], args[len(args)-1]
	if addr := addrOf(from); addr != "" {
		if code := w.copy(addr, "rsync", 23); code != 0 {
			return code
		}
		_, path, _ := strings.Cut(from, ":")
		if err := results(path, to); err != nil {
			return say(1, "rsync: %v", err)
		}
		return 0
	}
	return w.copy(addrOf(to), "rsync", 12)
}

func (w *World) copyID(args []string) int {
	host := args[len(args)-1]
	addr := addrOf(host)
	m, bad := w.reach(addr)
	if bad != 0 {
		return bad
	}
	if m.KeyOnly {
		return say(1, "%s: Permission denied (publickey).", host)
	}
	ask := exec.Command(os.Getenv("SSH_ASKPASS"), host+"'s password:")
	out, err := ask.Output()
	if err != nil || Sum(strings.TrimSuffix(string(out), "\n")) != m.PasswordSum {
		return say(1, "%s: Permission denied (publickey,password,keyboard-interactive).", host)
	}
	w.Set(addr, func(m *Mac) { m.LetIn = true })
	return 0
}

func keygen(args []string) int {
	value := func(flag string) string {
		if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	if addr := value("-F"); addr != "" {
		b, _ := os.ReadFile(value("-f"))
		found := 1
		for line := range strings.Lines(string(b)) {
			if strings.HasPrefix(line, addr+" ") {
				fmt.Print(line)
				found = 0
			}
		}
		return found
	}
	key := value("-f")
	if err := os.WriteFile(key, []byte("fake private key\n"), 0o600); err != nil {
		return say(1, "%v", err)
	}
	if err := os.WriteFile(key+".pub", []byte("ssh-ed25519 "+KeyBlob("this mac")+"\n"), 0o600); err != nil {
		return say(1, "%v", err)
	}
	return 0
}

// words splits a script made of bare and single-quoted words.
func words(s string) (out []string) {
	var w strings.Builder
	quoted, started := false, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			quoted, started = !quoted, true
		case c == '\\' && !quoted && i+1 < len(s):
			i++
			w.WriteByte(s[i])
			started = true
		case c == ' ' && !quoted:
			if started {
				out = append(out, w.String())
				w.Reset()
				started = false
			}
		default:
			w.WriteByte(c)
			started = true
		}
	}
	if started {
		out = append(out, w.String())
	}
	return out
}

// cableOf is the interface that ssh was told to use, if any.
func cableOf(args []string) string {
	for _, a := range args {
		if _, iface, ok := strings.Cut(a, "HostName=fe80::1%%"); ok {
			iface, _, _ = strings.Cut(iface, " ") // rsync gives its ssh as one argument
			return iface
		}
	}
	return ""
}

func (w *World) ssh(args []string) int {
	if to := cableOf(args); to != "" && !w.Up(to) {
		return say(255, "ssh: connect to host fe80::1%%%s port 22: No route to host", to)
	}
	tty := false
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-o", "-i", "-F":
			args = args[1:]
		case "-tt", "-t":
			tty = true
		}
		args = args[1:]
	}
	if len(args) < 2 {
		return say(255, "usage")
	}
	addr, script := addrOf(args[0]), args[1]
	if strings.HasSuffix(script, "tentacles report") {
		// Held while this process lives: a second report would be an overlap.
		if l, err := os.OpenFile(filepath.Join(w.Dir, "busy", addr), os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			defer l.Close()
			if syscall.Flock(int(l.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
				w.log("overlaps", "%s", addr)
			}
		}
	}
	m, bad := w.reach(addr)
	if bad != 0 {
		return bad
	}
	if !m.LetIn {
		return say(255, "jobs@%s: Permission denied (publickey,password,keyboard-interactive).", addr)
	}
	if msg, ok := m.Fail["ssh"]; ok {
		return say(1, "%s", msg)
	}
	switch {
	case strings.Contains(script, "SSH_CONNECTION"): // where the cable ends there
		fmt.Println("interface: bridge0")
		return 0
	case script == "true" || strings.HasPrefix(script, "mkdir -p .cache"):
		return 0
	case strings.HasPrefix(script, "export LC_ALL=C; sudo"):
		return w.sudo(addr, m, script)
	case strings.HasPrefix(script, "umask 077;"):
		return w.write(addr, script)
	case tty:
		return w.extend(addr, m, script)
	case strings.Contains(script, "claude -p "):
		if m.ClaudeFails != "" {
			return say(1, "%s", m.ClaudeFails)
		}
		fmt.Println(`{"type":"result","is_error":false,"result":"ok"}`)
		return 0
	case strings.Contains(script, "claude-token.old"):
		if strings.Contains(script, "mv -f") { // the token was refused
			w.Set(addr, func(m *Mac) { m.Report.Claude.SignedIn = m.SignedBefore })
		}
		return 0
	case strings.HasPrefix(script, "/bin/sh -c "):
		return w.check(addr, m, words(script)[2])
	}
	if m.NotInstalled {
		return say(127, "sh: /usr/local/bin/tentacles: No such file or directory")
	}
	f := words(script)
	if len(f) < 2 {
		return say(1, "unexpected command")
	}
	switch f[1] {
	case "report":
		if m.TooOld {
			return say(1, "tentacles: unknown command: report")
		}
		if json.NewEncoder(os.Stdout).Encode(m.Report) != nil {
			return 1
		}
		return 0
	case "off", "on":
		if len(f) > 2 { // on --if-closed
			if m.TooOld {
				return say(1, "tentacles: too many arguments")
			}
			if s := m.Report.Status; s == nil {
				return say(1, "tentacles: the daemon did not answer")
			} else if !s.LidClosed || s.SensorError != "" {
				return say(report.LidOpenExit, "tentacles: the lid is open, or cannot be read")
			}
		}
		return w.control(addr, f[1])
	case "job":
		return w.job(addr, m, f[2:])
	}
	return say(1, "tentacles: unknown command: %s", f[1])
}

func (w *World) control(addr, cmd string) int {
	w.Set(addr, func(m *Mac) {
		s := m.Report.Status
		if s == nil {
			return
		}
		switch {
		case cmd == "off":
			s.Mode, s.MaintenanceUntil = "maintenance", time.Now().Add(time.Hour)
		case s.LidClosed && s.OnAC:
			s.Mode, s.MaintenanceUntil = "working", time.Time{}
		default:
			s.Mode, s.MaintenanceUntil = "stopped", time.Time{}
		}
	})
	return 0
}

func (w *World) job(addr string, m Mac, f []string) int {
	cmd, rest := f[0], f[1:]
	if msg, ok := m.Fail[cmd]; ok {
		return say(1, "tentacles: %s", msg)
	}
	// What a Mac of the version before does not know.
	if m.OneJob && slices.Contains([]string{"reserve", "queue", "forget", "folder"}, cmd) {
		return say(1, "tentacles: unknown job command: %s", cmd)
	}
	var flags []string
	for len(rest) > 0 && strings.HasPrefix(rest[0], "--") {
		if rest[0] != "--" {
			flags = append(flags, rest[0])
		}
		rest = rest[1:]
	}
	flag := func(name string) string {
		for _, f := range flags {
			if v, ok := strings.CutPrefix(f, "--"+name+"="); ok {
				return v
			}
		}
		return ""
	}
	pending := func(j report.Job) bool { return slices.Contains([]string{"waiting", "running", "paused"}, j.State) }
	allowed := func() string {
		if s := m.Report.Status; s == nil {
			return "the daemon did not answer"
		} else if s.Mode != "working" && s.Mode != "maintenance" {
			return "the Mac is stopped: close its lid and connect the charger"
		}
		return ""
	}
	busy := slices.IndexFunc(m.Report.Jobs, pending)
	switch cmd {
	case "allowed", "ready", "reserve":
		if why := allowed(); why != "" {
			return say(1, "tentacles: %s", why)
		}
		if cmd == "ready" && busy >= 0 {
			return say(1, "tentacles: a job is already running: %s", m.Report.Jobs[busy].Name)
		}
		if cmd == "reserve" {
			name := newName(rest[0])
			w.Set(addr, func(m *Mac) {
				if m.Reserved == nil {
					m.Reserved = map[string]string{}
				}
				m.Reserved[name] = rest[0]
				if image := flag("image"); image != "" {
					if m.Images == nil {
						m.Images = map[string]string{}
					}
					m.Images[name] = image
				}
			})
			return reply(report.Reservation{Name: name, Folder: ".tentacles/projects/" + rest[0]})
		}
	case "forget":
		w.Set(addr, func(m *Mac) { delete(m.Reserved, rest[0]) })
	case "start":
		j := w.enqueue(addr, newName(rest[0]), rest[0], rest[1:], "")
		fmt.Println(j.Name)
	case "queue":
		project, ok := m.Reserved[rest[0]]
		if !ok {
			return say(1, "tentacles: no such job: %s", rest[0])
		}
		why := ""
		if m.running() >= m.slots() {
			why = "needs 2.0 GB of memory, 1.1 GB are free"
		}
		j := w.enqueue(addr, rest[0], project, rest[1:], why)
		memory, _ := strconv.ParseFloat(flag("memory"), 64)
		image, keep := m.Images[rest[0]], slices.Contains(flags, "--keep")
		w.Set(addr, func(m *Mac) {
			for i := range m.Report.Jobs {
				if m.Report.Jobs[i].Name == j.Name {
					m.Report.Jobs[i].Image, m.Report.Jobs[i].Keep, m.Report.Jobs[i].MemoryGB = image, keep, memory
				}
			}
			delete(m.Images, j.Name)
		})
		return reply(report.Queued{Name: j.Name, State: j.State, Why: j.Why})
	case "folder":
		return reply(report.Folder{Job: flag("job"), Folder: ".tentacles/projects/" + rest[0]})
	case "cancel":
		if !slices.ContainsFunc(m.Report.Jobs, func(j report.Job) bool { return j.Name == rest[0] && pending(j) }) {
			return say(1, "tentacles: %s is not running", rest[0])
		}
		w.Set(addr, func(m *Mac) {
			for i, j := range m.Report.Jobs {
				if j.Name == rest[0] {
					m.Report.Jobs[i].State, m.Report.Jobs[i].Why, m.Report.Jobs[i].Ended = "cancelled", "", time.Now()
				}
			}
			settle(m) // its place is free
		})
	case "logs":
		name := rest[len(rest)-1]
		text := m.Output[name]
		for _, j := range m.Report.Jobs {
			if d := m.Live[j.Name]; j.Name == name && d > 0 && !j.Started.IsZero() {
				text = output(j, d)
			}
		}
		fmt.Print(text)
	case "clean":
		w.Set(addr, func(m *Mac) {
			m.Report.Jobs = slices.DeleteFunc(m.Report.Jobs, func(j report.Job) bool { return !pending(j) })
		})
	}
	return 0
}

func newName(project string) string { return project + "-" + time.Now().Format("0102-150405.000000") }

func reply(v any) int {
	if json.NewEncoder(os.Stdout).Encode(v) != nil {
		return 1
	}
	return 0
}

// enqueue puts a job on the list: running, or waiting for why.
func (w *World) enqueue(addr, name, project string, command []string, why string) report.Job {
	now := time.Now()
	j := report.Job{Name: name, Project: project, Command: command, State: "running", Started: now, Queued: now}
	if why != "" {
		j.State, j.Why, j.Started = "waiting", why, time.Time{}
	}
	w.Set(addr, func(m *Mac) {
		m.Report.Jobs = append([]report.Job{j}, m.Report.Jobs...)
		if m.Live == nil {
			m.Live = map[string]time.Duration{}
		}
		m.Live[name] = w.jobTime()
		delete(m.Reserved, name)
	})
	return j
}

// write is "cat > file": a new extension, or the token of Claude Code.
func (w *World) write(addr, script string) int {
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		return 1
	}
	if strings.Contains(script, "claude-token") {
		w.Set(addr, func(m *Mac) { m.SignedBefore, m.Report.Claude.SignedIn = m.Report.Claude.SignedIn, true })
	}
	return 0
}

func (w *World) sudo(addr string, m Mac, script string) int {
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return say(1, "sudo: no password was provided")
	}
	if Sum(strings.TrimSuffix(line, "\n")) != m.PasswordSum {
		return say(1, "Sorry, try again.\nsudo: no password was provided\nsudo: 1 incorrect password attempt")
	}
	if m.NotAdmin {
		return say(1, "jobs is not in the sudoers file.")
	}
	what := "install"
	if strings.Contains(script, "tentacles-new prepare ") {
		what = "prepare"
	}
	fmt.Println(marks.FindString(script)) // sudo let the command start
	fmt.Println("- daemon...")
	time.Sleep(time.Duration(m.DelayMS) * time.Millisecond)
	if msg, ok := m.Fail[what]; ok {
		return say(1, "tentacles: %s", msg)
	}
	w.Set(addr, func(m *Mac) {
		// The new daemon starts in maintenance.
		m.TooOld, m.NotInstalled = false, false
		m.Report.Version = w.Latest()
		m.Report.Status = &report.Status{Mode: "maintenance", LidClosed: false, OnAC: true, Version: w.Latest(),
			MaintenanceUntil: time.Now().Add(time.Hour)}
	})
	return 0
}

// SetLatest says which version an install puts on a Mac.
func (w *World) SetLatest(v string) error {
	return os.WriteFile(filepath.Join(w.Dir, "latest"), []byte(v), 0o600)
}

// Latest is that version.
func (w *World) Latest() string {
	b, _ := os.ReadFile(filepath.Join(w.Dir, "latest"))
	return string(b)
}

var (
	extensionFile = regexp.MustCompile(`\. \./([a-z0-9-]+)\.new`)
	marks         = regexp.MustCompile(`tentacles-[0-9a-f]{16}:`)
	sudoPrompt    = regexp.MustCompile(`-p [^ ]*(tentacles-[0-9a-f]{16}:)`)
)

// extend is an extension installing in a terminal, with sudo asking first.
func (w *World) extend(addr string, m Mac, script string) int {
	name := extensionFile.FindStringSubmatch(script)
	if name == nil {
		return say(1, "no extension")
	}
	// The prompt is what sudo is given; the other mark says it took it.
	var prompt, authorized string
	if p := sudoPrompt.FindStringSubmatch(script); p != nil {
		prompt = p[1]
	}
	for _, s := range marks.FindAllString(script, -1) {
		if s != prompt {
			authorized = s
		}
	}
	says, known := m.Software[name[1]]
	installed := slices.Contains(m.Report.Extensions, name[1])
	if installed && known && says == "" {
		w.start(addr, name[1])
		fmt.Print(authorized + "\r\nalready working\r\n")
		return 0
	}
	fmt.Print(prompt)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return say(1, "sudo: no password was provided")
	}
	if Sum(strings.TrimSuffix(line, "\n")) != m.PasswordSum {
		fmt.Print("\r\nSorry, try again.\r\n" + prompt)
		time.Sleep(10 * time.Second) // until the caller gives up
		return 1
	}
	if m.NotAdmin {
		fmt.Print("\r\njobs is not in the sudoers file.\r\n")
		return 1
	}
	fmt.Print("\r\n" + authorized + "\r\n")
	fmt.Print("installing " + name[1] + "\r\n")
	time.Sleep(time.Duration(m.DelayMS) * time.Millisecond)
	text, ok := strings.CutPrefix(says, "ok:")
	if says != "" {
		fmt.Print(strings.ReplaceAll(text, "\n", "\r\n") + "\r\n")
		if !ok {
			return 1
		}
	}
	fmt.Print("installed\r\n")
	w.Set(addr, func(m *Mac) {
		if !slices.Contains(m.Report.Extensions, name[1]) {
			m.Report.Extensions = append(m.Report.Extensions, name[1])
		}
		if m.Software == nil {
			m.Software = map[string]string{}
		}
		m.Software[name[1]] = ""
	})
	w.start(addr, name[1])
	return 0
}

// Stop stops the software of an extension on the Mac at addr, as a cut does.
// Its check starts it again.
func (w *World) Stop(addr, name string) error {
	return w.Set(addr, func(m *Mac) {
		if !slices.Contains(m.Report.Stopped, name) {
			m.Report.Stopped = append(m.Report.Stopped, name)
		}
	})
}

func (w *World) start(addr, name string) {
	w.Set(addr, func(m *Mac) {
		m.Report.Stopped = slices.DeleteFunc(m.Report.Stopped, func(n string) bool { return n == name })
	})
}

// check runs the check of the installed extensions, which starts what of
// theirs is not running.
func (w *World) check(addr string, m Mac, script string) int {
	_, after, ok := strings.Cut(script, "for f in ")
	files, _, ok2 := strings.Cut(after, "; do")
	if !ok || !ok2 {
		return say(1, "unexpected command")
	}
	names := m.Report.Extensions
	if files != "*.sh" {
		names = nil
		for _, f := range strings.Fields(files) {
			if n := strings.TrimSuffix(f, ".sh"); slices.Contains(m.Report.Extensions, n) {
				names = append(names, n)
			}
		}
	}
	code := 0
	for _, n := range names {
		if m.Software[n] == "" {
			w.start(addr, n)
			fmt.Printf("ok      %s\n", n)
		} else {
			fmt.Printf("FAILED  %s\n", n)
			if strings.Contains(script, "out=.check.") {
				fmt.Printf("| %s\n", strings.ReplaceAll(m.Software[n], "\n", "\n| "))
			}
			code = 1
		}
	}
	return code
}

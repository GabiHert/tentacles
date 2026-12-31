// Command tentacles turns borrowed Macs into extensions of your own. Each one
// works only while its lid is closed and its charger is connected.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"tentacles/internal/ctl"
	"tentacles/internal/daemon"
	"tentacles/internal/extensions"
	"tentacles/internal/home"
	"tentacles/internal/install"
	"tentacles/internal/jobs"
	"tentacles/internal/macs"
	"tentacles/internal/mcpserver"
	"tentacles/internal/policy"
	"tentacles/internal/prepare"
	"tentacles/internal/remote"
	"tentacles/internal/report"
	"tentacles/internal/report/gather"
	"tentacles/internal/sensors"
	"tentacles/internal/stats"
	"tentacles/internal/wired"
	"tentacles/skill"
)

const usage = `usage: tentacles [-m alias] <command>

Without -m, the command goes to the default Mac.

Borrowed Macs:
  setup <alias> <user@mac>       connect to a new Mac, protect its owner and add it
  add <alias> <user@mac>         only add a Mac that is already prepared
  macs                           list the Macs and the mode of each
  use <alias>                    choose the default Mac
  remove <alias>                 take a Mac off the list
  deploy                         install this version there (asks for the password)

Extensions, to add software to a Mac:
  extensions                     list the ones you can add
  extensions new <name>          start one of your own
  extend <name>... [KEY=value]   install extensions there
  check                          check that the installed ones work, starting what is not running

Jobs:
  run [--image <image>] [--memory GB] [--keep] -- <command>
                                 copy the current folder and run the command there, now if
                                 it fits or when its turn comes; with --image, in a container
  jobs                           list the jobs
  logs [-f] [job]                show the output (the latest job's if not named)
  cancel <job>                   kill a job, or take it out of the line
  pull [--job <job>] <path>      bring a result back into the project
  clean [--projects]             delete finished jobs and, if asked, project copies

Claude:
  claude <arguments>             run Claude Code there and print JSON
  claude-login                   authorize Claude Code there
  mcp                            MCP server, for Claude Desktop and other apps

Watch:
  on                             resume the watch
  off                            maintenance for 1 hour: an open lid kills nothing
  status                         show the mode, the lid, the charger and the connection

  version                        show the installed version

On the borrowed Mac, with sudo:
  install --user <job user>
  prepare --user <job user>
  uninstall
`

// version is set by scripts/release.sh.
var version = "dev"

// daemonSocket is a variable so that tests never reach a real daemon.
var daemonSocket = ctl.Socket

func main() {
	// ssh runs this program to ask for a password (remote.Client.LetIn). Its
	// arguments are ssh's question, so nothing else may read them first.
	if socket := os.Getenv("TENTACLES_ASKPASS"); socket != "" {
		if err := remote.AskPass(socket, strings.Join(os.Args[1:], " "), os.Stdout); err != nil {
			os.Exit(1)
		}
		return
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tentacles:", err)
		os.Exit(exitCode(err))
	}
}

// exitCode tells the app, over SSH, a refusal apart from a failure.
func exitCode(err error) int {
	if errors.Is(err, ctl.ErrLidOpen) {
		return report.LidOpenExit
	}
	return 1
}

func run(args []string) error {
	alias := ""
	if len(args) > 0 && args[0] == "-m" {
		if len(args) < 3 {
			return errors.New("usage: tentacles -m <alias> <command>")
		}
		alias, args = args[1], args[2:]
	}
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "on", "off", "status":
		// Sent by the app, not typed by a person, and so not in the usage: it
		// ends maintenance only if the lid is closed. Older versions refuse
		// the argument and change nothing.
		if cmd == "on" && alias == "" && len(rest) == 1 && rest[0] == "--if-closed" {
			s, err := ctl.Call(daemonSocket, "on-if-closed")
			if err == nil {
				printStatus(s)
			}
			return err
		}
		if len(rest) != 0 {
			return errors.New("too many arguments")
		}
		return control(alias, cmd)
	case "run", "jobs", "logs", "cancel", "pull", "clean", "claude", "claude-login", "deploy", "extend", "check":
		r, err := findMac(alias)
		if err != nil {
			return err
		}
		return runRemote(context.Background(), r, cmd, rest)
	}
	if alias != "" {
		return fmt.Errorf("-m does not apply to %s", cmd)
	}
	switch cmd {
	case "setup":
		return setup(rest)
	case "extensions":
		return listExtensions(rest)
	case "job": // run by the other Mac, over SSH
		return runJob(rest)
	case "report": // run by the other Mac, over SSH
		if len(rest) != 0 {
			return errors.New("too many arguments")
		}
		return printReport()
	case "add", "macs", "use", "remove":
		return manage(cmd, rest)
	case "version":
		fmt.Println(version)
		return nil
	case "mcp":
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		defer stop()
		return mcpserver.Run(ctx, version, loadMacs)
	case "daemon":
		return runDaemon(rest)
	case "install":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		name := fs.String("user", "", "job user")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := install.Install(*name); err != nil {
			return err
		}
		fmt.Println("installed, in maintenance for 1 hour")
		return nil
	case "prepare":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		name := fs.String("user", "", "job user")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		return prepare.Run(*name)
	case "uninstall":
		if err := install.Uninstall(); err != nil {
			return err
		}
		fmt.Println("removed, sleep is back to normal")
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	return fmt.Errorf("unknown command: %s", cmd)
}

// control talks to the daemon on this Mac, or to a borrowed one over SSH.
func control(alias, cmd string) error {
	if alias == "" {
		if _, err := os.Stat(ctl.Socket); err == nil {
			s, err := ctl.Call(ctl.Socket, cmd)
			if err != nil {
				return err
			}
			printStatus(s)
			return nil
		}
		if os.Getenv("SSH_CONNECTION") != "" {
			return errors.New("the daemon is not running on this Mac")
		}
	}
	r, err := findMac(alias)
	if err != nil {
		return err
	}
	var by remote.Connection
	r.Connected = func(c remote.Connection) { by = c }
	if err := r.Control(context.Background(), cmd); err != nil || cmd != "status" {
		return err
	}
	fmt.Println("connection:", connectionText(by, wired.Useless()))
	return nil
}

// connectionText says how this Mac reaches the other one. useless is a cable
// between two Macs that makes no network.
func connectionText(by remote.Connection, useless bool) string {
	text := map[remote.Connection]string{remote.Cable: "cable", remote.WiFi: "Wi-Fi"}[by]
	if text == "" {
		text = "network"
	}
	if useless && by != remote.Cable {
		text += " (the cable between the Macs makes no network: use a Thunderbolt one)"
	}
	return text
}

func findMac(alias string) (remote.Client, error) {
	l, err := loadMacs()
	if err != nil {
		return remote.Client{}, err
	}
	h, err := l.Get(alias)
	if err != nil {
		return remote.Client{}, err
	}
	dir, err := os.Getwd()
	return remote.Client{Host: h, Dir: dir, Out: os.Stdout, Err: os.Stderr}, err
}

func loadMacs() (*macs.List, error) {
	path, err := macs.DefaultPath()
	if err != nil {
		return nil, err
	}
	return macs.Load(path)
}

// setup prepares a new Mac and only then adds it to the list.
func setup(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: tentacles setup <alias> <user@mac.local>")
	}
	alias, host := args[0], args[1]
	l, err := loadMacs()
	if err != nil {
		return err
	}
	if err := l.Add(alias, host); err != nil { // checks the names first
		return err
	}
	r := remote.Client{Host: remote.Host(host), Out: os.Stdout, Err: os.Stderr}
	if err := r.Setup(context.Background()); err != nil {
		return err
	}
	if err := manage("add", args); err != nil {
		return err
	}
	fmt.Printf("\nDone. Close the other Mac's lid, on the charger, and run: tentacles -m %s on\n"+
		"To add software to it first, see: tentacles extensions\n", alias)
	return nil
}

func listExtensions(args []string) error {
	dir, err := extensions.Dir()
	if err != nil {
		return err
	}
	if len(args) == 2 && args[0] == "new" {
		p, err := extensions.Create(dir, args[1])
		if err != nil {
			return err
		}
		fmt.Printf("created: %s\nedit it, then run: tentacles extend %s\n", p, args[1])
		return nil
	}
	if len(args) != 0 {
		return errors.New("usage: tentacles extensions [new <name>]")
	}
	all, err := extensions.List(dir)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, e := range all {
		name := e.Name
		if e.Own {
			name += " (yours)"
		}
		fmt.Fprintf(w, "%s\t%s\n", name, e.Description)
	}
	return w.Flush()
}

func extend(ctx context.Context, r remote.Client, args []string) error {
	dir, err := extensions.Dir()
	if err != nil {
		return err
	}
	chosen, settings, err := extensions.Choose(dir, args)
	if err != nil {
		return err
	}
	if len(chosen) == 0 {
		return errors.New("usage: tentacles extend <name>... [KEY=value]")
	}
	for _, e := range chosen {
		fmt.Printf("%s:\n", e.Name)
		if err := r.Extend(ctx, e.Name, e.Script, settings); err != nil {
			return fmt.Errorf("%s: %w", e.Name, err)
		}
	}
	return nil
}

// runJob is the side of the job commands that runs on the borrowed Mac.
func runJob(args []string) error {
	dir, err := home.Dir()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	s := jobStore(dir, self)
	if len(args) == 0 {
		return errors.New("missing job command")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "list":
		revive(s)
		return s.Print(os.Stdout)
	case "dispatch":
		return s.RunDispatcher()
	case "allowed":
		return allowed()
	case "logs":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		tail := fs.Int("tail", 0, "last lines")
		follow := fs.Bool("follow", false, "follow until the end")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		return s.Logs(os.Stdout, fs.Arg(0), *tail, *follow)
	case "clean":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		projects := fs.Bool("projects", false, "also delete project copies")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		kept, err := s.Clean(*projects)
		if kept > 0 {
			fmt.Fprintf(os.Stderr, "%d job(s) have results in a folder of their own, which stayed. Bring them with: "+
				"tentacles pull --job <job> <path>. To delete those folders too: tentacles clean --projects\n", kept)
		}
		return err
	case "queue":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		memory := fs.Float64("memory", 0, "GB")
		keep := fs.Bool("keep", false, "keep the container until clean")
		wait := fs.Bool("wait", false, "wait until a container job starts")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() < 2 {
			return errors.New("missing name or command")
		}
		j, err := s.Queue(fs.Arg(0), fs.Args()[1:], int64(*memory*1e9), jobs.Options{Keep: *keep, Wait: *wait})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(gather.QueuedAs(j))
	case "folder":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		job := fs.String("job", "", "")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		folder, name, warning, err := s.Folder(fs.Arg(0), *job)
		if err != nil {
			return err
		}
		if warning != "" {
			fmt.Fprintln(os.Stderr, "tentacles:", warning)
		}
		return json.NewEncoder(os.Stdout).Encode(report.Folder{Job: name, Folder: ".tentacles/" + folder})
	}
	if len(rest) == 0 {
		return errors.New("missing name")
	}
	switch cmd {
	case "ready":
		if err := allowed(); err != nil {
			return err
		}
		return s.Ready(rest[0])
	case "start":
		if err := allowed(); err != nil {
			return err
		}
		name, err := s.Start(rest[0], rest[1:])
		if err == nil {
			fmt.Println(name)
		}
		return err
	case "reserve":
		// The memory is checked here, before anything is copied.
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		memory := fs.Float64("memory", 0, "GB")
		image := fs.String("image", "", "run in a container of this image")
		containers := fs.String("containers", "", "the extensions that could run it")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := s.CheckMemory(int64(*memory * 1e9)); err != nil {
			return err
		}
		if err := allowed(); err != nil {
			return err
		}
		var j jobs.Job
		if *image == "" {
			j, err = s.Reserve(fs.Arg(0))
		} else {
			j, err = s.ReserveImage(fs.Arg(0), *image, int64(*memory*1e9), strings.FieldsFunc(*containers, func(r rune) bool { return r == ',' }))
		}
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(report.Reservation{Name: j.Name, Folder: ".tentacles/" + j.Folder})
	case "forget":
		return s.Forget(rest[0])
	case "supervise":
		return s.Run(rest[0])
	case "cancel":
		return s.Cancel(rest[0], 10*time.Second)
	}
	return fmt.Errorf("unknown job command: %s", cmd)
}

// jobStore is the jobs of this Mac. Supervisors and the dispatcher are this
// command, whose path the guard spares; the guard is asked before anything
// starts.
func jobStore(dir, self string) jobs.Store {
	return jobs.Store{Dir: filepath.Join(dir, ".tentacles"), Err: os.Stderr,
		Supervise: []string{self, "job", "supervise"}, Dispatch: []string{self, "job", "dispatch"},
		Machine: jobs.ThisMac{Allowed: func() bool { return allowed() == nil }}}
}

// revive starts the dispatcher again if jobs need it, as after a restart. It
// is only a convenience of whatever was asked.
func revive(s jobs.Store) {
	if err := s.Revive(); err != nil {
		fmt.Fprintln(os.Stderr, "tentacles:", err)
	}
}

// allowed refuses work while the owner may be using the Mac.
func allowed() error {
	s, err := ctl.Call(daemonSocket, "status")
	if err != nil {
		return err
	}
	// The guard of 0.2.0 names the same two modes in Portuguese, and stays in
	// place until its Mac is updated.
	switch s.Mode {
	case policy.Working, policy.Maintenance, "trabalhando", "manutenção":
	default:
		return errors.New("the Mac is stopped: close its lid and connect the charger")
	}
	return nil
}

// printReport tells the other Mac how this one is doing.
func printReport() error {
	dir, err := home.Dir()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	revive(jobStore(dir, self)) // the app asks often: waiting jobs are not forgotten
	r, err := gather.Build(gather.Source{Version: version, Home: dir,
		Status: func() (report.Status, error) { return ctl.Call(daemonSocket, "status") }})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

// manage changes or shows the list of borrowed Macs.
func manage(cmd string, args []string) error {
	path, err := macs.DefaultPath()
	if err != nil {
		return err
	}
	l, err := macs.Load(path)
	if err != nil {
		return err
	}
	want := map[string]int{"add": 2, "macs": 0, "use": 1, "remove": 1}[cmd]
	if len(args) != want {
		return fmt.Errorf("tentacles %s needs %d argument(s)", cmd, want)
	}
	switch cmd {
	case "macs":
		return listMacs(l)
	case "add":
		err = l.Add(args[0], args[1])
	case "use":
		err = l.Use(args[0])
	case "remove":
		err = l.Remove(args[0])
	}
	if err != nil {
		return err
	}
	if err := l.Save(path); err != nil {
		return err
	}
	if cmd != "add" {
		return nil
	}
	p, err := installSkill()
	if err != nil {
		return err
	}
	fmt.Println("skill installed:", p)
	fmt.Printf("%s: %s\n", args[0], remote.Client{Host: l.Macs[args[0]]}.Mode(context.Background()))
	return nil
}

func listMacs(l *macs.List) error {
	if _, err := l.Get(""); len(l.Macs) == 0 {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MAC\tMODE\tADDRESS")
	for _, m := range l.Status(context.Background()) {
		name := m.Alias
		if m.Default {
			name += " (default)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", name, m.Mode, l.Macs[m.Alias])
	}
	return w.Flush()
}

func installSkill() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, ".claude", "skills", "tentacles", "SKILL.md")
	return p, skill.Install(p, skill.File)
}

func runRemote(ctx context.Context, r remote.Client, cmd string, args []string) error {
	switch cmd {
	case "run":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		memory := fs.Float64("memory", 0, "GB the job needs")
		image := fs.String("image", "", "run in a container of this image")
		keep := fs.Bool("keep", false, "keep the container until clean")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 || *memory < 0 || *keep && *image == "" {
			return errors.New("usage: tentacles run [--image <image> [--keep]] [--memory GB] -- npm test")
		}
		r.Memory, r.Image, r.Keep, r.Wait = *memory, *image, *keep, true
		return r.Run(ctx, fs.Args())
	case "extend":
		return extend(ctx, r, args)
	case "clean":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		projects := fs.Bool("projects", false, "also delete project copies")
		if err := fs.Parse(args); err != nil {
			return err
		}
		return r.Clean(ctx, *projects)
	case "logs":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		follow := fs.Bool("f", false, "follow until the end")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() > 1 {
			return errors.New("usage: tentacles logs [-f] [job]")
		}
		return r.Logs(ctx, fs.Arg(0), 0, *follow)
	case "cancel":
		if len(args) != 1 {
			return errors.New("tentacles cancel needs one argument")
		}
		return r.Cancel(ctx, args[0])
	case "pull":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		job := fs.String("job", "", "the job that made it")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: tentacles pull [--job <job>] <path>")
		}
		r.Job = *job
		return r.Pull(ctx, fs.Arg(0))
	case "claude":
		if len(args) == 0 {
			return errors.New(`usage: tentacles claude "what to do"`)
		}
		return r.Claude(ctx, args)
	}
	if len(args) != 0 {
		return errors.New("too many arguments")
	}
	switch cmd {
	case "jobs":
		return r.Jobs(ctx)
	case "check":
		return r.Check(ctx)
	case "claude-login":
		fmt.Print("Run \"claude setup-token\" on this Mac, in another window, and paste the token here (it stays hidden): ")
		token, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return err
		}
		return r.ClaudeLogin(ctx, strings.TrimSpace(string(token)))
	}
	if err := r.Deploy(ctx); err != nil {
		return err
	}
	fmt.Println("with the lid closed, go back to work with: tentacles on")
	return nil
}

func printStatus(s daemon.Status) {
	yes := func(b bool, t, f string) string {
		if b {
			return t
		}
		return f
	}
	fmt.Printf("mode: %s\nlid: %s\npower: %s\n", s.Mode,
		yes(s.LidClosed, "closed", "open"), yes(s.OnAC, "charger", "battery"))
	if !s.MaintenanceUntil.IsZero() {
		fmt.Printf("maintenance until: %s\n", s.MaintenanceUntil.Local().Format("15:04"))
	}
	if s.SensorError != "" {
		fmt.Printf("sensors: %s\n", s.SensorError)
	}
}

// newSampler measures the Mac for the daemon. Adding up the jobs' files waits
// for the charger, so that it never drains the owner's battery.
func newSampler(home string) *stats.Sampler {
	s := stats.New(home)
	s.OnBattery = func() bool {
		r, err := sensors.Read()
		return err == nil && (!r.OnAC || r.FromMac)
	}
	return s
}

func runDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	name := fs.String("user", "", "job user")
	dry := fs.Bool("dry-run", false, "only log what it would do")
	socket := fs.String("socket", ctl.Socket, "socket path")
	statePath := fs.String("state", install.StatePath, "state file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	u, err := user.Lookup(*name)
	if err != nil {
		return err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return err
	}
	if uid == 0 {
		return errors.New("the job user cannot be root")
	}
	if !*dry && os.Geteuid() != 0 {
		return errors.New("the daemon needs root")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	mac := daemon.Mac{UID: uid, Self: self}
	var sys daemon.System = mac
	if *dry {
		sys = &daemon.DryRun{Mac: mac}
	}
	d := &daemon.Daemon{Sys: sys, StatePath: *statePath, Now: time.Now, Version: version, Sampler: newSampler(u.HomeDir)}
	if err := d.Load(); err != nil {
		// Protecting the owner matters more than remembering maintenance.
		log.Printf("state ignored: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if l, err := ctl.Listen(*socket, uid); err != nil {
		log.Printf("no socket, the tentacles command will not work: %v", err)
	} else {
		defer l.Close()
		go ctl.Serve(l, d)
	}
	log.Printf("watching the processes of %s", *name)
	d.Run(ctx)
	return nil
}

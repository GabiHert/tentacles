// Command tentacles turns borrowed Macs into extensions of your own. Each one
// works only while its lid is closed and its charger is connected.
package main

import (
	"context"
	_ "embed"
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
	"tentacles/internal/install"
	"tentacles/internal/macs"
	"tentacles/internal/mcpserver"
	"tentacles/internal/prepare"
	"tentacles/internal/remote"
)

const usage = `uso: tentacles [-m apelido] <comando>

Sem -m, o comando vai para o Mac padrão.

Macs emprestados:
  setup <apelido> <usuario@mac>   prepara um Mac novo inteiro e cadastra
        [--disk 20] [--memory 4]  limites em GB, antes do apelido
  add <apelido> <usuario@mac>     só cadastra um Mac já preparado
  macs                            lista os Macs e o modo de cada um
  use <apelido>                   escolhe o Mac padrão
  remove <apelido>                tira um Mac da lista
  deploy                          instala lá esta versão do tentacles (pede a senha)

Jobs:
  run --image <img> -- <comando>  copia a pasta atual e roda o comando lá
  jobs                            lista os jobs
  logs [-f] [job]                 mostra a saída (sem nome, a do último job)
  cancel <job>                    mata um job
  pull <caminho>                  traz um resultado do projeto de volta
  clean                           apaga jobs terminados e imagens sem uso
  claude <argumentos>             roda o Claude Code lá e devolve JSON
  version                         mostra a versão instalada
  claude-login                    instala e autoriza o Claude Code lá
  mcp                             servidor MCP, para o Claude Desktop e outros apps

Vigilância:
  on                              religa a vigilância
  off                             manutenção por 1 hora: nada morre com a tampa aberta
  status                          mostra o modo, a tampa e o carregador

No Mac emprestado, com sudo:
  install --user <usuário dos jobs>
  prepare --user <usuário> [--disk 20]
  uninstall
`

// version is set by scripts/release.sh.
var version = "dev"

//go:embed skill/SKILL.md
var skill []byte

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tentacles:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	alias := ""
	if len(args) > 0 && args[0] == "-m" {
		if len(args) < 3 {
			return errors.New("uso: tentacles -m <apelido> <comando>")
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
		if len(rest) != 0 {
			return errors.New("argumento a mais")
		}
		return control(alias, cmd)
	case "run", "jobs", "logs", "cancel", "pull", "clean", "claude", "claude-login", "deploy":
		r, err := findMac(alias)
		if err != nil {
			return err
		}
		return runRemote(context.Background(), r, cmd, rest)
	}
	if alias != "" {
		return fmt.Errorf("-m não vale para %s", cmd)
	}
	switch cmd {
	case "setup":
		return setup(rest)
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
		name := fs.String("user", "", "usuário dos jobs")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if err := install.Install(*name); err != nil {
			return err
		}
		fmt.Println("instalado, em manutenção por 1 hora")
		return nil
	case "prepare":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		name := fs.String("user", "", "usuário dos jobs")
		disk := fs.Int("disk", 20, "limite de disco dos jobs, em GB")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		return prepare.Run(*name, *disk)
	case "uninstall":
		if err := install.Uninstall(); err != nil {
			return err
		}
		fmt.Println("removido, sono de volta ao normal")
		return nil
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	}
	return fmt.Errorf("comando desconhecido: %s", cmd)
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
			return errors.New("o daemon não está rodando neste Mac")
		}
	}
	r, err := findMac(alias)
	if err != nil {
		return err
	}
	return r.Control(context.Background(), cmd)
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
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	disk := fs.Int("disk", 20, "limite de disco dos jobs, em GB")
	memory := fs.Int("memory", 4, "limite de memória dos containers, em GB")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		return errors.New("uso: tentacles setup [--disk 20] [--memory 4] <apelido> <usuario@mac.local>")
	}
	alias, host := fs.Arg(0), fs.Arg(1)
	l, err := loadMacs()
	if err != nil {
		return err
	}
	if err := l.Add(alias, host); err != nil { // checks the names first
		return err
	}
	r := remote.Client{Host: remote.Host(host), Out: os.Stdout, Err: os.Stderr}
	if err := r.Setup(context.Background(), *disk, *memory); err != nil {
		return err
	}
	if err := manage("add", fs.Args()); err != nil {
		return err
	}
	fmt.Printf("\nPronto. Feche a tampa do outro Mac, na tomada, e rode: tentacles -m %s on\n", alias)
	return nil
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
		return fmt.Errorf("tentacles %s precisa de %d argumento(s)", cmd, want)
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
	fmt.Println("skill instalado:", p)
	fmt.Printf("%s: %s\n", args[0], remote.Client{Host: l.Macs[args[0]]}.Mode(context.Background()))
	return nil
}

func listMacs(l *macs.List) error {
	if _, err := l.Get(""); len(l.Macs) == 0 {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "MAC\tMODO\tENDEREÇO")
	for _, m := range l.Status(context.Background()) {
		name := m.Alias
		if m.Default {
			name += " (padrão)"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", name, m.Mode, l.Macs[m.Alias])
	}
	return w.Flush()
}

func installSkill() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	p := filepath.Join(home, ".claude", "skills", "tentacles", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	return p, os.WriteFile(p, skill, 0o644)
}

func runRemote(ctx context.Context, r remote.Client, cmd string, args []string) error {
	switch cmd {
	case "run":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		image := fs.String("image", "", "imagem do container, como node:22")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if *image == "" || strings.HasPrefix(*image, "-") || fs.NArg() == 0 {
			return errors.New("uso: tentacles run --image node:22 -- npm test")
		}
		return r.Run(ctx, *image, fs.Args())
	case "logs":
		fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
		follow := fs.Bool("f", false, "acompanha até o fim")
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() > 1 {
			return errors.New("uso: tentacles logs [-f] [job]")
		}
		return r.Logs(ctx, fs.Arg(0), 0, *follow)
	case "cancel", "pull":
		if len(args) != 1 {
			return fmt.Errorf("tentacles %s precisa de um argumento", cmd)
		}
		if cmd == "cancel" {
			return r.Cancel(ctx, args[0])
		}
		return r.Pull(ctx, args[0])
	case "claude":
		if len(args) == 0 {
			return errors.New(`uso: tentacles claude "o que fazer"`)
		}
		return r.Claude(ctx, args)
	}
	if len(args) != 0 {
		return errors.New("argumento a mais")
	}
	switch cmd {
	case "jobs":
		return r.Jobs(ctx)
	case "clean":
		return r.Clean(ctx)
	case "claude-login":
		fmt.Print("Rode \"claude setup-token\" neste Mac, em outra janela, e cole o token aqui (ele não aparece): ")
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
	fmt.Println("com a tampa fechada, volte a trabalhar com: tentacles on")
	return nil
}

func printStatus(s daemon.Status) {
	yes := func(b bool, t, f string) string {
		if b {
			return t
		}
		return f
	}
	fmt.Printf("modo: %s\ntampa: %s\nenergia: %s\n", s.Mode,
		yes(s.LidClosed, "fechada", "aberta"), yes(s.OnAC, "tomada", "bateria"))
	if !s.MaintenanceUntil.IsZero() {
		fmt.Printf("manutenção até: %s\n", s.MaintenanceUntil.Local().Format("15:04"))
	}
	if s.SensorError != "" {
		fmt.Printf("sensores: %s\n", s.SensorError)
	}
}

func runDaemon(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	name := fs.String("user", "", "usuário dos jobs")
	dry := fs.Bool("dry-run", false, "só registra o que faria")
	socket := fs.String("socket", ctl.Socket, "caminho do socket")
	statePath := fs.String("state", install.StatePath, "arquivo de estado")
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
		return errors.New("o usuário dos jobs não pode ser o root")
	}
	if !*dry && os.Geteuid() != 0 {
		return errors.New("o daemon precisa de root")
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
	d := &daemon.Daemon{Sys: sys, StatePath: *statePath, Now: time.Now}
	if err := d.Load(); err != nil {
		// Protecting the owner matters more than remembering maintenance.
		log.Printf("estado ignorado: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if l, err := ctl.Listen(*socket, uid); err != nil {
		log.Printf("sem socket, o comando tentacles não vai funcionar: %v", err)
	} else {
		defer l.Close()
		go ctl.Serve(l, d)
	}
	log.Printf("vigiando os processos de %s", *name)
	d.Run(ctx)
	return nil
}

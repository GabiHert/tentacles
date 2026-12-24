// Package macs keeps the list of borrowed Macs, by alias.
package macs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"tentacles/internal/remote"
)

type List struct {
	Default string                 `json:"default"`
	Macs    map[string]remote.Host `json:"macs"`
}

var validAlias = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// DefaultPath is where the list lives in the user's home folder.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".config", "tentacles", "macs.json"), err
}

// Load returns an empty list when there is no file yet.
func Load(path string) (*List, error) {
	l := &List{Macs: map[string]remote.Host{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for alias, h := range l.Macs {
		if err := check(alias, string(h)); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return l, nil
}

func (l *List) Save(path string) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func check(alias, host string) error {
	if !validAlias.MatchString(alias) {
		return fmt.Errorf("apelido inválido: %q (use letras minúsculas, números, - e _)", alias)
	}
	user, addr, ok := strings.Cut(host, "@")
	if !ok || user == "" || addr == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\n") {
		return fmt.Errorf("endereço inválido: %q (use usuario@mac.local)", host)
	}
	return nil
}

// Add adds or changes a Mac. The first one becomes the default.
func (l *List) Add(alias, host string) error {
	if err := check(alias, host); err != nil {
		return err
	}
	l.Macs[alias] = remote.Host(host)
	if l.Default == "" {
		l.Default = alias
	}
	return nil
}

func (l *List) Use(alias string) error {
	if _, err := l.Get(alias); err != nil {
		return err
	}
	l.Default = alias
	return nil
}

func (l *List) Remove(alias string) error {
	if _, err := l.Get(alias); err != nil {
		return err
	}
	delete(l.Macs, alias)
	if l.Default == alias {
		l.Default = ""
		if len(l.Macs) == 1 {
			l.Default = l.Aliases()[0]
		}
	}
	return nil
}

// Get returns a Mac by alias, or the default one when alias is empty.
func (l *List) Get(alias string) (remote.Host, error) {
	if len(l.Macs) == 0 {
		return "", errors.New("nenhum Mac cadastrado: tentacles add <apelido> usuario@mac.local")
	}
	if alias == "" {
		alias = l.Default
	}
	if alias == "" {
		return "", errors.New("escolha o Mac padrão: tentacles use <apelido>")
	}
	h, ok := l.Macs[alias]
	if !ok {
		return "", fmt.Errorf("não conheço o Mac %q; cadastrados: %s", alias, strings.Join(l.Aliases(), ", "))
	}
	return h, nil
}

func (l *List) Aliases() []string { return slices.Sorted(maps.Keys(l.Macs)) }

type Status struct {
	Alias   string `json:"alias"`
	Default bool   `json:"default"`
	Mode    string `json:"mode"`
}

// Status asks every Mac for its mode at the same time.
func (l *List) Status(ctx context.Context) []Status {
	out := make([]Status, len(l.Macs))
	var wg sync.WaitGroup
	for i, a := range l.Aliases() {
		wg.Go(func() {
			out[i] = Status{a, a == l.Default, remote.Client{Host: l.Macs[a]}.Mode(ctx)}
		})
	}
	wg.Wait()
	return out
}

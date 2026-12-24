// Package ctl carries on, off and status from the command to the daemon.
package ctl

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	"tentacles/internal/daemon"
)

const Socket = "/var/run/tentacles.sock"

// ErrLidOpen is how "on-if-closed" answers when it changed nothing.
var ErrLidOpen = daemon.ErrLidOpen

type Handler interface {
	On() (daemon.Status, error)
	OnIfClosed() (daemon.Status, error)
	Off() (daemon.Status, error)
	Status() (daemon.Status, error)
}

type response struct {
	Status daemon.Status `json:"status"`
	Error  string        `json:"error,omitempty"`
}

// Listen opens the socket for the job user only.
func Listen(path string, uid int) (net.Listener, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	old := syscall.Umask(0o177)
	l, err := net.Listen("unix", path)
	syscall.Umask(old)
	if err != nil {
		return nil, err
	}
	if err := os.Chown(path, uid, -1); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

func Serve(l net.Listener, h Handler) error {
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		if err != nil {
			log.Printf("socket: %v", err)
			time.Sleep(time.Second)
			continue
		}
		go handle(c, h)
	}
}

func handle(c net.Conn, h Handler) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	line, err := bufio.NewReaderSize(c, 64).ReadSlice('\n')
	if err != nil {
		return
	}
	var s daemon.Status
	switch cmd := strings.TrimSpace(string(line)); cmd {
	case "on":
		log.Print("command: on")
		s, err = h.On()
	case "on-if-closed":
		log.Print("command: on if closed")
		s, err = h.OnIfClosed()
	case "off":
		log.Print("command: off")
		s, err = h.Off()
	case "status":
		s, err = h.Status()
	default:
		err = errors.New("unknown command")
	}
	r := response{Status: s}
	if err != nil {
		r.Error = err.Error()
	}
	json.NewEncoder(c).Encode(r)
}

func Call(path, cmd string) (daemon.Status, error) {
	c, err := net.DialTimeout("unix", path, 3*time.Second)
	if err != nil {
		return daemon.Status{}, fmt.Errorf("the daemon did not answer: %w", err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprintln(c, cmd); err != nil {
		return daemon.Status{}, err
	}
	var r response
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return daemon.Status{}, err
	}
	if r.Error == ErrLidOpen.Error() {
		return r.Status, ErrLidOpen
	}
	if r.Error != "" {
		return r.Status, errors.New(r.Error)
	}
	return r.Status, nil
}

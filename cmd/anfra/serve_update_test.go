//go:build !windows

package main

import (
	"log/slog"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/meta"
	"golang.org/x/sys/unix"
)

// The serve that starts after an update listens on the socket the one before handed over, at the
// same address.
func TestTakeOverListenerKeepsTheAddress(t *testing.T) {
	before, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f, err := before.(*net.TCPListener).File()
	if err != nil {
		t.Fatal(err)
	}
	// A descriptor of the test's own, so the one the listener takes is closed once, by it.
	fd, err := unix.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	addr := before.Addr().String()
	_ = before.Close()
	t.Setenv(serveListenerFD, strconv.Itoa(fd))

	ln, ok := takeOverListener()
	if !ok {
		t.Fatal("no listener taken over")
	}
	defer ln.Close()
	if got := ln.Addr().String(); got != addr {
		t.Errorf("listens on %s, want %s", got, addr)
	}
	if _, again := takeOverListener(); again {
		t.Error("taken over twice: the variable stays set")
	}
}

func TestTakeOverListenerWithoutOne(t *testing.T) {
	t.Setenv(serveListenerFD, "")
	if _, ok := takeOverListener(); ok {
		t.Error("a listener without one handed over")
	}
	t.Setenv(serveListenerFD, "not a number")
	if _, ok := takeOverListener(); ok {
		t.Error("a listener from a bad variable")
	}
}

// A serve others reach is updated the way it was deployed, never by its own page; one inside the
// console can't restart itself; a build that isn't a release isn't updated at all.
func TestServeUpdaterBlocked(t *testing.T) {
	listen := func(addr string) net.Listener {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	blocked := func(ln net.Listener, siteURL string) string {
		return newServeUpdater(slog.New(slog.DiscardHandler), ln, siteURL, func() {}, &serveRestart{}).Blocked()
	}
	loopback := listen("127.0.0.1:0")

	// Tests run a build from source, which is never a release.
	if why := blocked(loopback, ""); !strings.Contains(why, "isn't a release") {
		t.Errorf("a build from source: %q", why)
	}

	before := meta.Version
	meta.Version = "0.24.0"
	t.Cleanup(func() { meta.Version = before })
	if why := blocked(loopback, ""); why != "" {
		t.Errorf("a release on loopback: %q, want it to update", why)
	}
	if why := blocked(listen("0.0.0.0:0"), ""); !strings.Contains(why, "beyond this machine") {
		t.Errorf("listening everywhere: %q", why)
	}
	if why := blocked(loopback, "https://anfra.example.com"); !strings.Contains(why, "beyond this machine") {
		t.Errorf("behind a proxy: %q", why)
	}
	output.inConsole = true
	t.Cleanup(func() { output.inConsole = false })
	if why := blocked(loopback, ""); !strings.Contains(why, "anfra console") {
		t.Errorf("inside the console: %q", why)
	}
}

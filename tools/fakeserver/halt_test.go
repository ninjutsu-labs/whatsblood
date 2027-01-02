package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
)

// What the server says about a login ends it at once, and the window hears why.
func TestOurClientStopsAndSaysWhy(t *testing.T) {
	for want, answer := range map[string]waBinary.Attrs{
		"halted Halt.Banned { seconds: 7200 }": {"reason": "402", "expire": "7200"},
		"halted Halt.Outdated":                 {"reason": "405"},
		"halted Halt.Refused":                  {"reason": "418"},
		"halted Halt.LoggedOut":                {"reason": "403"},
	} {
		t.Run(answer["reason"].(string), func(t *testing.T) {
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep")
			p := linkProbe(t, s, file)
			p.quit()
			waitFor(t, s, "the goodbye", inPhase("closed"))
			s.RefuseLogins(answer)
			p = startProbe(t, s, file)
			p.wait(want)
			p.wait("stopped")
		})
	}
}

// A server that ends the line after each login is asked five times, and then
// only a person goes on.
func TestOurClientStopsAfterFiveRefusals(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	p := linkProbe(t, s, file)
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	s.RefuseLogins(nil, nil, nil, nil, nil, nil, nil)
	p = startProbe(t, s, file)
	p.waitLong("halted Halt.Refused", time.Minute)
	p.wait("stopped")
	s.lock.Lock()
	left := len(s.noLogin)
	s.lock.Unlock()
	if left != 2 {
		t.Errorf("the client came %d times", 7-left)
	}
}

// A wrong clock is named, whether the certificate shows it or the login, and the
// client comes back by itself when the clock is right again.
func TestOurClientNamesAWrongClock(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	p := linkProbe(t, s, file)
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	if err := s.SetClock(72 * time.Hour); err != nil {
		t.Fatal(err)
	}
	p = startProbe(t, s, file)
	p.wait("halted Halt.WrongClock { server: 0 }")
	if err := s.SetClock(30 * time.Minute); err != nil {
		t.Fatal(err)
	}
	p.waitLong("link Link.Connected", time.Minute)
	if line := p.wait("halted Halt.WrongClock"); strings.Contains(line, "server: 0 ") {
		t.Errorf("the time of the server is missing: %q", line)
	}
	if err := s.SendText("still here"); err != nil {
		t.Fatal(err)
	}
	p.wait("message " + minaLID.String())
}

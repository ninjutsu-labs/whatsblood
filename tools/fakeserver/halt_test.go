package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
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
	// It is said once, and not with every try.
	for tries := 0; tries < 2; {
		switch line := p.next(); {
		case line == "link Link.Connecting":
			tries++
		case strings.HasPrefix(line, "halted"):
			t.Fatalf("said again: %q", line)
		}
	}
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

// When the time of the server jumps, no message goes by it until the next
// start, also after the line was cut. What went by a wrong time cannot come back.
func TestOurClientLetsNothingGoAfterAJumpOfTheTime(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	life := uint32(3600)
	text := "gone in an hour"
	if err := s.Send(&waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &text, ContextInfo: &waE2E.ContextInfo{Expiration: &life}}}); err != nil {
		t.Fatal(err)
	}
	p.wait("message " + minaLID.String())
	// The certificate stays as it is, so the client connects.
	s.lock.Lock()
	s.clock = 30 * time.Hour
	s.lock.Unlock()
	for range 2 {
		if err := s.Restart(); err != nil {
			t.Fatal(err)
		}
		p.wait("link Link.Connected")
	}
	// A message goes in the moment after the login, so one that came later shows that the other one has stayed.
	if err := s.SendText("still here"); err != nil {
		t.Fatal(err)
	}
	for {
		line := p.next()
		if strings.HasPrefix(line, "gone ") {
			t.Fatal("a message has gone by a time that nobody can trust")
		}
		if strings.HasSuffix(line, "still here") {
			break
		}
	}
	p.quit()
	// Two starts with the same time are enough to believe it.
	startProbe(t, s, file).wait("gone ")
}

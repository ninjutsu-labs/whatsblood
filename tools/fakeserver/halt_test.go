package main

import (
	"os"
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

// A server that says no is asked five times. Then only a person goes on, also
// after the program was closed and opened again.
func TestOurClientStopsAfterFiveRefusals(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	no := waBinary.Attrs{"reason": "418"}
	s.RefuseLogins(no, no, no, no, no, no)
	// Closed after two of them: the pause and the count go on.
	p := stays(t, s, file)
	before := s.State().Dials
	waitFor(t, s, "two refusals", func(State) bool { return s.refusals() == 4 })
	p.wait("link Link.Connecting")
	time.Sleep(300 * time.Millisecond)
	p.quit()
	p = stays(t, s, file)
	p.waitLong("halted Halt.Refused", time.Minute)
	p.wait("stopped")
	if n := s.State().Dials - before; s.refusals() != 1 || n > 5 {
		t.Errorf("the client came %d times", n)
	}
	p.quit()
	p = stays(t, s, file)
	p.wait("halted Halt.Refused")
	p.wait("stopped")
	time.Sleep(time.Second)
	if s.refusals() != 1 {
		t.Error("the client came again after a new start")
	}
	// The number is the first thing to look for.
	if log, err := os.ReadFile(filepath.Join(keysOf(file), "log")); err != nil || strings.Count(string(log), "stopped, 418") != 5 {
		t.Errorf("the log does not name the reason five times, %v", err)
	}
	// One more no is not the sixth, but the first.
	p.say("start")
	p.waitLong("link Link.Connected", 20*time.Second)
	if s.refusals() != 0 {
		t.Error("the click has done nothing")
	}
}

// What has stopped the client at once also holds after a new start, and one
// click is enough, also when the program is closed soon after it.
func TestOurClientStaysStoppedOverANewStart(t *testing.T) {
	for _, c := range []struct{ name, first, later string }{
		{"locked", "halted Halt.Banned { seconds: 7200 }", "halted Halt.Banned { seconds: 7"},
		{"outdated", "halted Halt.Outdated", "halted Halt.Outdated"},
		{"replaced", "halted Halt.Replaced", "halted Halt.Replaced"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep.db")
			linkProbe(t, s, file, "--read-only").quit()
			waitFor(t, s, "the goodbye", inPhase("closed"))
			switch c.name {
			case "locked":
				s.RefuseLogins(waBinary.Attrs{"reason": "402", "expire": "7200"})
			case "outdated":
				s.RefuseLogins(waBinary.Attrs{"reason": "405"})
			}
			p := stays(t, s, file)
			if c.name == "replaced" {
				p.wait("link Link.Connected")
				if err := s.Replace(); err != nil {
					t.Fatal(err)
				}
			}
			p.wait(c.first)
			p.wait("stopped")
			p.quit()
			before := s.State().Dials
			p = stays(t, s, file)
			p.wait(c.later)
			p.wait("stopped")
			if n := s.State().Dials - before; n != 0 {
				t.Errorf("%d connections after a new start", n)
			}
			p.say("start")
			p.wait("link Link.Connected")
			p.quit()
			waitFor(t, s, "the goodbye", inPhase("closed"))
			stays(t, s, file).wait("link Link.Connected")
		})
	}
}

// A line that is cut after each login is a bad network: the client never stops,
// says when it comes again, and a click ends the pause.
func TestOurClientGoesOnWithABadNetwork(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	s.RefuseLogins(nil, nil, nil, nil, nil, nil)
	p := stays(t, s, file)
	// After 1, 2 and 4 seconds comes one of 8, and the next one is of 1 again.
	p.waitLong("pause", 20*time.Second)
	p.waitLong("pause", 20*time.Second)
	clicked := time.Now()
	p.say("start")
	for {
		line := p.next()
		if strings.HasPrefix(line, "halted") || line == "stopped" {
			t.Fatalf("it stopped: %q", line)
		}
		if line == "link Link.Connected" {
			break
		}
	}
	if d := time.Since(clicked); d > 7*time.Second {
		t.Errorf("connected %v after the click", d)
	}
	if s.refusals() != 0 {
		t.Errorf("%d cuts are left", s.refusals())
	}
}

// The server may name a time to wait. A new start does not shorten it.
func TestOurClientWaitsAsLongAsTheServerWants(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	s.RefuseLogins(waBinary.Attrs{"reason": "503", "backoff": "7"})
	p := stays(t, s, file)
	p.wait("pause")
	begin := time.Now()
	p.quit()
	p = stays(t, s, file)
	p.waitLong("link Link.Connected", 20*time.Second)
	// The time is kept in whole seconds.
	if d := time.Since(begin); d < 5*time.Second {
		t.Errorf("it came after %v", d)
	}
}

// A click ends each pause, but not more often than every 10 seconds.
func TestOurClientDoesNotComeWithEachClick(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	busy := waBinary.Attrs{"reason": "503", "backoff": "600"}
	s.RefuseLogins(busy, busy)
	p := stays(t, s, file)
	p.wait("pause")
	begin := time.Now()
	p.say("start")
	p.wait("pause")
	if d := time.Since(begin); d > 5*time.Second {
		t.Errorf("the first click was heard after %v", d)
	}
	p.say("start")
	p.waitLong("link Link.Connected", 30*time.Second)
	if d := time.Since(begin); d < 9*time.Second {
		t.Errorf("the second click was heard after %v", d)
	}
	// The ten minutes do not come back with the next start.
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	stays(t, s, file).wait("link Link.Connected")
}

// A click ends the pause, and what the server says then ends it all. The window
// has to hear that the client has stopped, or nobody could start it again.
func TestOurClientStopsAfterAClick(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	s.RefuseLogins(waBinary.Attrs{"reason": "503", "backoff": "600"}, waBinary.Attrs{"reason": "403"})
	p := stays(t, s, file)
	p.wait("pause")
	p.say("start")
	p.wait("halted Halt.LoggedOut")
	p.wait("stopped")
}

// A connection that has held for a minute makes the refusals before it forgotten,
// also when the program ends before the line does. It takes a minute and a half:
// WB_MINUTES=2 go test -run ForgetsOldRefusals .
func TestOurClientForgetsOldRefusals(t *testing.T) {
	if os.Getenv("WB_MINUTES") == "" {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	no := waBinary.Attrs{"reason": "418"}
	s.RefuseLogins(no)
	p := stays(t, s, file)
	p.wait("link Link.Connected")
	time.Sleep(65 * time.Second)
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	// Four more would be the fifth.
	s.RefuseLogins(no, no, no, no)
	stays(t, s, file).waitLong("link Link.Connected", time.Minute)
}

// What ends before the login without a word is not clear. It counts apart.
func TestOurClientDoesNotKnowWhyItIsSilent(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	linkProbe(t, s, file).quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	s.RefuseLogins(Silence, nil, waBinary.Attrs{"reason": "503"})
	p := startProbe(t, s, file)
	p.waitLong("link Link.Connected", 20*time.Second)
	log, err := os.ReadFile(filepath.Join(keysOf(file), "log"))
	if err != nil {
		t.Fatal(err)
	}
	for want, n := range map[string]int{"counts as unclear": 1, "counts as a line that was cut": 2, "counts as a refusal": 0} {
		if got := strings.Count(string(log), want); got != n {
			t.Errorf("%q is %d times in the log, not %d", want, got, n)
		}
	}
}

// refusals is how many answers of RefuseLogins are left.
func (s *Server) refusals() int {
	s.lock.Lock()
	defer s.lock.Unlock()
	return len(s.noLogin)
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

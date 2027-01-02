package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
)

// stays starts our client as a window does that stays open: it begins without a
// yes, and after it has stopped a person may start it again.
func stays(t *testing.T, s *Server, file string) *probe {
	t.Helper()
	return startProbe(t, s, file, "--read-only", "--unasked", "--stays")
}

// scan links the client that shows a code.
func (p *probe) scan(s *Server) {
	p.t.Helper()
	code := strings.TrimPrefix(p.wait("codes https"), "codes ")
	waitFor(p.t, s, "the QR phase", inPhase("qr"))
	if err := s.Scan(code); err != nil {
		p.t.Fatal(err)
	}
	p.wait("link Link.Connected")
	waitFor(p.t, s, "the ready phase", inPhase("ready"))
}

// Nothing but a yes brings a code, each yes is good for one start, and a click
// too many is no second yes.
func TestOurClientStartsAgainWhenAPersonWants(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := stays(t, s, file)
	p.wait("to link")
	p.wait("stopped")
	p.say("people")
	p.wait("people 7")
	p.say("start")
	p.wait("to link")
	p.wait("stopped")
	if n := s.State().Dials; n != 0 {
		t.Fatalf("%d connections without a yes", n)
	}
	p.say("start with a yes")
	p.say("start with a yes")
	p.scan(s)
	if err := s.Unlink(); err != nil {
		t.Fatal(err)
	}
	p.wait("halted Halt.LoggedOut")
	p.wait("stopped")
	before := s.State().Dials
	p.say("start")
	p.wait("to link")
	p.wait("stopped")
	if n := s.State().Dials - before; n != 0 {
		t.Errorf("%d connections with an old yes", n)
	}
	p.say("start with a yes")
	p.scan(s)
	p.quit()
	// Linked, it needs no yes.
	p = stays(t, s, file)
	p.wait("link Link.Connected")
	p.quit()
}

// A lost key says so at every start and deletes nothing. Only a yes to a new
// link does away with what nobody can read, and the messages stay.
func TestOurClientLinksAgainWithoutItsKey(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	if err := s.SendText("before"); err != nil {
		t.Fatal(err)
	}
	p.wait("message ")
	waitFor(t, s, "the confirmation", func(State) bool { return s.Waiting() == 0 })
	p.quit()
	key := filepath.Join(keysOf(file), "key-1")
	kept, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(key); err != nil {
		t.Fatal(err)
	}
	p = stays(t, s, file)
	for range 2 {
		p.wait("halted Halt.KeyLost")
		p.wait("stopped")
		p.say("start")
	}
	p.wait("stopped")
	p.quit()
	// Nothing is gone: when the key comes back, the link goes on.
	if err = os.WriteFile(key, kept, 0o600); err != nil {
		t.Fatal(err)
	}
	p = stays(t, s, file)
	p.wait("link Link.Connected")
	p.quit()
	if err = os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if err = s.Unlink(); err != nil {
		t.Fatal(err)
	}
	p = stays(t, s, file)
	p.wait("halted Halt.KeyLost")
	p.wait("stopped")
	p.say("start with a yes")
	p.scan(s)
	if err = s.SendText("after"); err != nil {
		t.Fatal(err)
	}
	p.wait("message ")
	p.quit()
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	n := 0
	if err = db.QueryRow("SELECT count(*) FROM msg").Scan(&n); err != nil || n != 2 {
		t.Errorf("%d messages are there and not 2, %v", n, err)
	}
}

// The person may end the link also when the client has stopped.
func TestOurClientUnlinksItselfAfterItHasStopped(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	s.RefuseLogins(waBinary.Attrs{"reason": "402", "expire": "60"})
	p := stays(t, s, file)
	p.wait("halted Halt.Banned")
	p.wait("stopped")
	before := s.State().Dials
	p.say("unlink")
	p.waitLong("unlinked, the phone knows false", 5*time.Second)
	p.wait("stopped")
	p.ends()
	nothingLeft(t, file)
	if n := s.State().Dials - before; n != 0 {
		t.Errorf("%d connections after a ban", n)
	}
}

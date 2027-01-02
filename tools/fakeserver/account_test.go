package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// The chats of two accounts never come into one file: the second account goes
// again before anything of it is saved, and the chats of the first one stay.
func TestOurClientRefusesAnotherAccount(t *testing.T) {
	for _, mute := range []bool{false, true} {
		t.Run(fmt.Sprintf("mute %v", mute), func(t *testing.T) {
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep.db")
			p := linkProbe(t, s, file, "--read-only")
			if err := s.SendText("before"); err != nil {
				t.Fatal(err)
			}
			p.wait("message ")
			waitFor(t, s, "the confirmation", func(State) bool { return s.Waiting() == 0 })
			if err := s.Unlink(); err != nil {
				t.Fatal(err)
			}
			p.wait("halted Halt.LoggedOut")
			p.quit()

			db, err := sql.Open("sqlite", "file:"+file)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			owner := ""
			if err = db.QueryRow("SELECT who FROM owner").Scan(&owner); err != nil || owner != deviceLID.ToNonAD().String() {
				t.Fatalf("the chats belong to %q, %v", owner, err)
			}
			if _, err = db.Exec("UPDATE owner SET who = '100000000000099@lid'"); err != nil {
				t.Fatal(err)
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}

			// One that may write, as it must not do that either.
			p = startProbe(t, s, file, "--unasked", "--stays")
			p.wait("stopped")
			p.say("start with a yes")
			code := strings.TrimPrefix(p.wait("codes https"), "codes ")
			waitFor(t, s, "the QR phase", inPhase("qr"))
			if mute {
				s.Mute()
			}
			if err = s.Scan(code); err != nil {
				t.Fatal(err)
			}
			if mute {
				// Nothing is done in the name of the new account, and when the window closes now, the next start goes on.
				waitFor(t, s, "the end of the new link", func(st State) bool { return slices.Contains(st.Kinds, "iq set md") })
				p.say("newgroup x " + minaLID.String())
				p.wait("opened 2 Why.Offline")
				p.quit()
				if orders := s.OrdersTaken(); len(orders) != 0 {
					t.Errorf("the other account has made %q", orders)
				}
				p = stays(t, s, file)
			}
			p.waitLong(fmt.Sprintf("halted Halt.OtherAccount { phone_knows: %v }", !mute), 15*time.Second)
			p.wait("stopped")
			if !mute {
				// The phone does not show this computer any more.
				wantError(t, s.SendText("nobody"), "no client is linked")
			}
			p.quit()

			if db, err = sql.Open("sqlite", "file:"+file+"?mode=ro"); err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var messages, secrets int
			if err = db.QueryRow("SELECT (SELECT count(*) FROM msg), (SELECT count(*) FROM secret)").Scan(&messages, &secrets); err != nil {
				t.Fatal(err)
			}
			if messages != 1 || secrets != 0 {
				t.Errorf("%d messages and %d secrets are there", messages, secrets)
			}
		})
	}
}

package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (p *probe) code() string { return strings.TrimPrefix(p.wait("codes https"), "codes ") }

// WhatsApp can ask for a passkey, and we have none. This try ends at once, the
// window hears why, and the next click begins anew.
func TestOurClientSaysThatItHasNoPasskey(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := startProbe(t, s, file, "--read-only", "--stays")
	code := p.code()
	waitFor(t, s, "the QR phase", inPhase("qr"))
	s.AnswerScans(s.passkeyRequest())
	before := s.State().Dials
	if err := s.Scan(code); err != nil {
		t.Fatal(err)
	}
	p.wait("codes ")
	p.wait("halted Halt.NeedsPasskey")
	p.wait("stopped")
	waitFor(t, s, "the client to hang up", inPhase("waiting"))
	time.Sleep(1500 * time.Millisecond)
	if n := s.State().Dials; n != before {
		t.Errorf("the client came again by itself, %d times", n-before)
	}
	log := logOf(t, file)
	for _, want := range []string{"heard 1 notification passkey_prologue_request, passkey_request_options", "end, the server asks for a passkey to link, and we have none"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log does not say %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "that counts as") || strings.Contains(log, "pause of") {
		t.Errorf("it counts as a fault:\n%s", log)
	}
	// Nothing is left of it: the next start needs a yes, and links.
	p.say("start with a yes")
	next := p.code()
	if strings.Split(next, ",")[2] == strings.Split(code, ",")[2] {
		t.Error("the next try has the old keys")
	}
	waitFor(t, s, "the QR phase", inPhase("qr"))
	if err := s.Scan(next); err != nil {
		t.Fatal(err)
	}
	p.wait("link Link.Connected")
	p.quit()
}

// The codes stay good when a phone cannot link, and change their secret when
// the server wants it.
func TestOurClientGoesOnShowingCodes(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := startProbe(t, s, file)
	code := p.code()
	waitFor(t, s, "the QR phase", inPhase("qr"))
	s.AnswerScans(phoneTooOld())
	if err := s.Scan(code); err != nil {
		t.Fatal(err)
	}
	p.wait("trouble This phone cannot link devices.")
	if err := s.SayWhileLinking(s.newCodesRequest()); err != nil {
		t.Fatal(err)
	}
	next := p.code()
	if next == code || strings.Split(next, ",")[0] != strings.Split(code, ",")[0] {
		t.Errorf("not the same code with another secret:\n%s\n%s", code, next)
	}
	if err := s.SayWhileLinking(s.whileLinking("something new", "x", nil)); err != nil {
		t.Fatal(err)
	}
	if err := s.Scan(next); err != nil {
		t.Fatal(err)
	}
	p.wait("link Link.Connected")
	p.quit()
	if log := logOf(t, file); !strings.Contains(log, "a notification while linking that we do not know: ? of 13 letters") || strings.Contains(log, "something new") {
		t.Errorf("the log:\n%s", log)
	}
}

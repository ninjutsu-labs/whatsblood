package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// noEmptyCodes fails when the client has said that there are no codes: for the
// window that means "linked".
func (p *probe) noEmptyCodes() {
	p.t.Helper()
	for line := range p.skipped {
		if strings.TrimSpace(line) == "codes" {
			p.t.Error("the client said that the codes are gone, as if it was linked")
		}
	}
}

// Like whatsmeow, the client hangs up when the last code is over. It does not
// come again by itself, and the next click brings new codes at once.
func TestOurClientHangsUpAfterTheLastCode(t *testing.T) {
	s := startServer(t, NoFault)
	// A single one is good for 20 seconds.
	s.GiveCodes(1)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := startProbe(t, s, file, "--read-only", "--stays")
	code := p.code()
	begin := time.Now()
	waitFor(t, s, "the QR phase", inPhase("qr"))
	before := s.State().Dials
	// Another secret changes the code, and not its time.
	time.Sleep(10 * time.Second)
	if err := s.SayWhileLinking(s.newCodesRequest()); err != nil {
		t.Fatal(err)
	}
	if p.code() == code {
		t.Error("the same code with a new secret")
	}
	p.waitLong("stopped", 40*time.Second)
	if took := time.Since(begin); took < 19*time.Second || took > 27*time.Second {
		t.Errorf("it ended after %s, and the code was good for 20 seconds", took)
	}
	p.noEmptyCodes()
	waitFor(t, s, "the client to hang up", inPhase("waiting"))
	time.Sleep(1500 * time.Millisecond)
	if n := s.State().Dials; n != before {
		t.Errorf("the client came again by itself, %d times", n-before)
	}
	log := logOf(t, file)
	if !strings.Contains(log, "end, nobody has read a code in time") || strings.Contains(log, "that counts as") || strings.Contains(log, "pause of") {
		t.Errorf("the log:\n%s", log)
	}
	p.say("start with a yes")
	next := p.code()
	if next == code {
		t.Error("the same code again")
	}
	waitFor(t, s, "the QR phase", inPhase("qr"))
	if err := s.Scan(next); err != nil {
		t.Fatal(err)
	}
	p.wait("link Link.Connected")
	p.quit()
}

// The server goes away while a code is on screen. That is not "linked".
func TestOurClientLosesTheServerWhileCodesAreShown(t *testing.T) {
	s := startServer(t, NoFault)
	p := startProbe(t, s, filepath.Join(t.TempDir(), "keep.db"), "--read-only", "--stays")
	p.code()
	waitFor(t, s, "the QR phase", inPhase("qr"))
	s.Close()
	p.wait("stopped")
	p.noEmptyCodes()
	p.quit()
}

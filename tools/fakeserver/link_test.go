package main

import (
	"context"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/util/keys"
)

func TestWhatsmeowLinksAndReadsMessages(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	if got := *m.Store.ID; got != devicePN {
		t.Errorf("whatsmeow is linked as %s, want %s", got, devicePN)
	}
	before := s.State().PreKeys
	for _, text := range []string{"Hello from the fake phone", "And a second one: äöü 🩸"} {
		if err := s.SendText(text); err != nil {
			t.Fatal(err)
		}
		if got, want := receive(t, "the message", m.messages), "Mina: "+text; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	waitFor(t, s, "two receipts", func(st State) bool { return len(st.Delivered) == 2 })
	st := s.State()
	if st.PreKeys != before-1 {
		t.Errorf("%d prekeys left of %d, want one used", st.PreKeys, before)
	}
	if len(st.Retried) != 0 || st.LastError != "" {
		t.Errorf("unexpected state %+v", st)
	}
}

func TestChangedMessageIsRefused(t *testing.T) {
	s := startServer(t, ChangedMessage)
	m := link(t, s)
	if err := s.SendText("never readable"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "a retry request", func(st State) bool { return len(st.Retried) == 1 })
	if m.undecryptable() != 1 || len(m.messages) != 0 {
		t.Errorf("%d undecryptable and %d readable messages, want 1 and 0", m.undecryptable(), len(m.messages))
	}
}

func TestRepeatedMessageIsReadOnce(t *testing.T) {
	s := startServer(t, RepeatedMessage)
	m := link(t, s)
	if err := s.SendText("only once"); err != nil {
		t.Fatal(err)
	}
	receive(t, "the message", m.messages)
	waitFor(t, s, "an answer to both", func(st State) bool { return len(st.Delivered)+len(st.Retried) == 2 })
	time.Sleep(100 * time.Millisecond)
	if len(m.messages) != 0 {
		t.Error("the repeated message was read a second time")
	}
}

func TestOldQRIsRefused(t *testing.T) {
	s := startServer(t, NoFault)
	first := newMeow(t, s)
	old := showQR(t, s, first)
	first.Disconnect()
	second := newMeow(t, s)
	waitFor(t, s, "the first client to go", inPhase("waiting"))
	fresh := showQR(t, s, second)
	wantError(t, s.Scan(old), "not valid any more")
	if err := s.Scan(fresh); err != nil {
		t.Errorf("a refused scan must not stop the next one: %v", err)
	}
}

func TestSecondScanIsRefused(t *testing.T) {
	s := startServer(t, NoFault)
	wantError(t, s.Scan("https://wa.me/settings/linked_devices#a,b"), "not a QR code for linking")
	m := newMeow(t, s)
	qr := showQR(t, s, m)
	if err := s.Scan(qr); err != nil {
		t.Fatal(err)
	}
	wantError(t, s.Scan(qr), "linked already")
}

func TestQRWithOtherKeysIsRefused(t *testing.T) {
	s := startServer(t, NoFault)
	m := newMeow(t, s)
	qr := showQR(t, s, m)
	parsed, err := parseQR(qr)
	if err != nil {
		t.Fatal(err)
	}
	parsed.identity = *keys.NewKeyPair().Pub
	wantError(t, s.Scan(formatQR(parsed)), "other keys")
}

func TestLoginWithOtherNoiseKeyIsRefused(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	m.Disconnect()
	waitFor(t, s, "the client to go", inPhase("closed"))
	m.Store.NoiseKey = keys.NewKeyPair()
	if err := m.Connect(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "the refusal", func(st State) bool { return st.LastError != "" })
	if got := s.State().LastError; got != "login refused: this is not the linked device" {
		t.Errorf("got %q", got)
	}
}

func TestMessageBeforeLinkingIsAnError(t *testing.T) {
	wantError(t, startServer(t, NoFault).SendText("hello"), "no client is linked")
}

// logInAgain connects a client that is linked already.
func logInAgain(t *testing.T, s *Server, m *meow) {
	t.Helper()
	if err := m.Connect(); err != nil {
		t.Fatal(err)
	}
	receive(t, "the login", m.ready)
	waitFor(t, s, "the ready phase", inPhase("ready"))
}

func TestMessagesWaitWhileTheClientIsAway(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	m.Disconnect()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	for _, text := range []string{"one", "two"} {
		if err := s.SendText(text); err != nil {
			t.Fatal(err)
		}
	}
	logInAgain(t, s, m)
	for _, text := range []string{"one", "two"} {
		if got, want := receive(t, "the message", m.messages), "Mina: "+text; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	waitFor(t, s, "the confirmations", func(State) bool { return s.Waiting() == 0 })
	// What is confirmed does not come again.
	m.Disconnect()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	logInAgain(t, s, m)
	if err := s.SendText("three"); err != nil {
		t.Fatal(err)
	}
	if got := receive(t, "the message", m.messages); got != "Mina: three" {
		t.Errorf("got %q after the second login", got)
	}
}

// A message that meets a line which has just gone is not lost, as with a real
// server: it comes at the next login.
func TestMessagesWaitWhenTheLineIsGone(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	s.lock.Lock()
	gone := s.online
	s.lock.Unlock()
	m.Disconnect()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	// The moment before the server sees it.
	s.lock.Lock()
	s.online, s.state.Phase = gone, "ready"
	s.lock.Unlock()
	if err := s.SendText("one"); err != nil {
		t.Fatal(err)
	}
	logInAgain(t, s, m)
	if got := receive(t, "the message", m.messages); got != "Mina: one" {
		t.Errorf("got %q", got)
	}
}

func TestPhoneUnlinksTheClient(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	if err := s.SendText("before"); err != nil {
		t.Fatal(err)
	}
	receive(t, "the message", m.messages)
	if err := s.Unlink(); err != nil {
		t.Fatal(err)
	}
	receive(t, "the end of the link", m.out)
	wantError(t, s.Unlink(), "no client is linked")
	wantError(t, s.SendText("nobody"), "no client is linked")
	// A new device can be linked, and Mina can write to it.
	again := link(t, s)
	if err := s.SendText("after"); err != nil {
		t.Fatal(err)
	}
	if got := receive(t, "the message", again.messages); got != "Mina: after" {
		t.Errorf("got %q", got)
	}
}

func TestUnlinkedWhileAway(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	m.Disconnect()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	if err := s.Unlink(); err != nil {
		t.Fatal(err)
	}
	if err := m.Connect(); err != nil {
		t.Fatal(err)
	}
	if reason := receive(t, "the end of the link", m.out); !reason.IsLoggedOut() {
		t.Errorf("the reason is %s", reason)
	}
}

func TestClientLogsOut(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	if err := m.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "the log-out", inPhase("waiting"))
	wantError(t, s.Unlink(), "no client is linked")
}

func TestClientUploadsNewKeysWhenFewAreLeft(t *testing.T) {
	s := startServer(t, NoFault)
	link(t, s)
	wantError(t, s.UsePreKeys(100000), "there are only")
	if err := s.UsePreKeys(2); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "new keys", func(st State) bool { return st.PreKeys > 2 })
}

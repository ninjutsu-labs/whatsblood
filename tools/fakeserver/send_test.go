package main

import (
	"context"
	"slices"
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

// whatsmeow is the judge of the server's device lists, keys and answers.
func TestWhatsmeowWritesToAllDevices(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	write := func(text string) {
		t.Helper()
		if _, err := m.SendMessage(context.Background(), minaLID, &waE2E.Message{Conversation: &text}); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	// Mina's phone forgets the session, asks again, and gets it.
	s.LoseSession()
	write("second")
	waitFor(t, s, "both messages on all devices", func(st State) bool { return len(st.Reached) == 6 })
	st := s.State()
	slices.Sort(st.Reached)
	chat := "to " + minaLID.String() + ": "
	want := []string{"me:0 " + chat + "first", "me:0 " + chat + "second", "mina:0 first", "mina:0 second", "mina:3 first", "mina:3 second"}
	if !slices.Equal(st.Reached, want) || len(st.Unread) == 0 || len(st.Twice) != 0 {
		t.Errorf("unexpected state %+v", st)
	}
	// And the other way round, from the device that whatsmeow wrote to first.
	if err := s.SendFromLaptop("hello from the laptop"); err != nil {
		t.Fatal(err)
	}
	if got := receive(t, "the message", m.messages); got != "Mina: hello from the laptop" {
		t.Errorf("got %q", got)
	}
}

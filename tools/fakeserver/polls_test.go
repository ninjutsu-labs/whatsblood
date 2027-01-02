package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// oneSecret knows the secret of one poll.
type oneSecret struct {
	*store.NoopStore
	secret []byte
	author types.JID
}

func (o *oneSecret) GetMessageSecret(context.Context, types.JID, types.JID, types.MessageID) ([]byte, types.JID, error) {
	return o.secret, o.author, nil
}

// vote is sealed by the original code, for somebody who votes in this poll.
func vote(t *testing.T, voter *contact, poll *waE2E.Message, id string, author types.JID, mine bool, answers ...string) *waE2E.Message {
	t.Helper()
	pn, lid := voter.pn, voter.lid
	pn.Device, lid.Device = 3, 3
	device := &store.Device{ID: &pn, LID: lid, MsgSecrets: &oneSecret{secret: poll.MessageContextInfo.MessageSecret, author: author}}
	info := &types.MessageInfo{ID: id, MessageSource: types.MessageSource{Chat: author, Sender: author, IsFromMe: mine}}
	m, err := whatsmeow.NewClient(device, waLog.Noop).EncryptPollVote(context.Background(), info,
		&waE2E.PollVoteMessage{SelectedOptions: whatsmeow.HashPollOptions(answers)})
	if err != nil {
		t.Fatal(err)
	}
	return &waE2E.Message{PollUpdateMessage: m}
}

// Votes are opened whoever asks, and whichever of their two addresses people use.
func TestOurClientCountsVotes(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	send := func(how func(*waE2E.Message) error, m *waE2E.Message) string {
		t.Helper()
		if err := how(m); err != nil {
			t.Fatal(err)
		}
		sent := s.State().Sent
		return sent[len(sent)-1]
	}
	chat := minaLID.String()
	poll := (&whatsmeow.Client{}).BuildPollCreation("When?", []string{"now", "later", "never"}, 2)

	hers := send(s.Send, poll)
	p.wait("message " + chat + " " + chat + " " + hers + " Ticks.Incoming <poll When? now/later/never 2>")
	send(s.Send, vote(t, s.mina, poll, hers, minaLID, true, "later", "never"))
	p.wait("voted " + hers + " " + chat + " ~Mina [1, 2]")
	send(s.Send, vote(t, s.mina, poll, hers, minaPN, true, "now"))
	p.wait("voted " + hers + " " + chat + " ~Mina [0]")
	send(s.Send, vote(t, s.mina, poll, hers, minaLID, true))
	p.wait("voted " + hers + " " + chat + " ~Mina []")
	for _, author := range []types.JID{minaLID, minaPN} {
		send(s.SendFromPhone, vote(t, s.me, poll, hers, author, false, "never"))
		p.wait("voted " + hers + " me You [2]")
	}

	mine := send(s.SendFromPhone, &waE2E.Message{PollCreationMessageV3: poll.PollCreationMessage, MessageContextInfo: poll.MessageContextInfo})
	p.wait("message " + chat + " me " + mine + " Ticks.Sent <poll When? now/later/never 2>")
	// A new start reads the secret from the disk.
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	p = startProbe(t, s, file)
	p.wait("link Link.Connected")
	for _, author := range []types.JID{s.me.lid, s.me.pn} {
		send(s.Send, vote(t, s.mina, poll, mine, author, false, "later"))
		p.wait("voted " + mine + " " + chat + " ~Mina [1]")
	}

	// Sealed by somebody else, or for a poll that nobody knows: no vote, and nothing in the chat.
	send(s.Send, vote(t, s.me, poll, mine, s.me.lid, false, "now"))
	send(s.Send, vote(t, s.mina, poll, "NOWHERE", minaLID, true, "now"))
	last := send(s.Send, &waE2E.Message{Conversation: new("so?")})
	if line := p.next(); line != "message "+chat+" "+chat+" "+last+" Ticks.Incoming so?" {
		t.Errorf("after the wrong votes came %q", line)
	}
	// The vote is here before its poll, which has the number after the vote.
	var number int
	if _, err := fmt.Sscanf(last, "FAKE%06d", &number); err != nil {
		t.Fatal(err)
	}
	early := fmt.Sprintf("FAKE%06d", number+2)
	send(s.Send, vote(t, s.mina, poll, early, minaLID, true, "never"))
	if id := send(s.Send, poll); id != early {
		t.Fatalf("the poll has the name %s, and the vote is for %s", id, early)
	}
	p.wait("voted " + early + " " + chat + " ~Mina [2]")
	if st := s.State(); len(st.Retried) != 0 {
		t.Errorf("the client could not read %q", st.Retried)
	}
	p.quit()
}

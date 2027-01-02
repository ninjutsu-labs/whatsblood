package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/store"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

// A message that had to be sent again comes after what has happened to it.
// The client never shows what was taken back, nor the words from before an
// edit. The original code makes the orders.
func TestOurClientKeepsWhatWasTakenBack(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	chat := minaLID.String()
	mina := whatsmeow.NewClient(&store.Device{ID: &s.mina.pn, LID: s.mina.lid}, waLog.Noop)
	send := func(m *waE2E.Message) string {
		t.Helper()
		if err := s.Send(m); err != nil {
			t.Fatal(err)
		}
		sent := s.State().Sent
		return sent[len(sent)-1]
	}
	text := func(words string) *waE2E.Message { return &waE2E.Message{Conversation: &words} }
	// The name of the message that comes so many after this one.
	later := func(id string, n int) string {
		var number int
		if _, err := fmt.Sscanf(id, "FAKE%06d", &number); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("FAKE%06d", number+n)
	}
	first := send(text("hello"))
	p.wait("message " + chat + " " + chat + " " + first)

	// Of two edits the newer one counts.
	gone, other := later(first, 4), later(first, 5)
	send(mina.BuildRevoke(minaLID, minaLID, gone))
	send(mina.BuildEdit(minaLID, other, text("better")))
	send(mina.BuildEdit(minaLID, other, text("best")))
	waitFor(t, s, "the orders", func(st State) bool { return len(st.Delivered) >= 4 })
	if id := send(text("taken back")); id != gone {
		t.Fatalf("the message is %s, and not %s", id, gone)
	}
	send(text("good"))
	last := send(text("end"))
	p.wait("message " + chat + " " + chat + " " + last)

	// The same for what comes out of the history.
	old := later(last, 1000)
	send(mina.BuildRevoke(minaLID, minaLID, old))
	part := &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_RECENT.Enum(), Progress: proto.Uint32(100), Conversations: []*waHistorySync.Conversation{{
		ID: proto.String(chat), Messages: []*waHistorySync.HistorySyncMsg{{Message: &waWeb.WebMessageInfo{
			Key:     &waCommon.MessageKey{RemoteJID: proto.String(chat), FromMe: proto.Bool(false), ID: proto.String(old)},
			Message: text("taken back long ago"), MessageTimestamp: proto.Uint64(1_700_000_000)}}}}}}
	if err := s.SendHistory(part, true); err != nil {
		t.Fatal(err)
	}
	p.wait("past 100")
	p.quit()
	for line := range p.skipped {
		if strings.Contains(line, "taken back") || strings.HasSuffix(line, " good") {
			t.Errorf("the client said %q", line)
		}
	}
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, x := range []struct {
		id, text string
		kind     int
	}{{gone, "", 5}, {other, "best", 0}, {old, "", 5}} {
		var words string
		var kind int
		if err := db.QueryRow("SELECT kind, text FROM msg WHERE id = ?", x.id).Scan(&kind, &words); err != nil || kind != x.kind || words != x.text {
			t.Errorf("%s is %d %q, %v", x.id, kind, words, err)
		}
	}
}

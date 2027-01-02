package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types/events"
)

// plain makes a client that asks for https get http. Our media server has no
// certificate, and whatsmeow always wants one.
type plain struct{ http.RoundTripper }

func (p plain) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme = "http"
	return p.RoundTripper.RoundTrip(r)
}

// The original reads the history of our phone, so our client is not tested
// with something that only we understand.
func TestWhatsmeowReadsTheHistory(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	m.SetMediaHTTPClient(&http.Client{Transport: plain{&http.Transport{DialContext: (&net.Dialer{}).DialContext}}})
	parts := make(chan *waHistorySync.HistorySync, 10)
	m.AddEventHandler(func(event any) {
		if e, ok := event.(*events.HistorySync); ok {
			parts <- e.Data
		}
	})
	if err := s.SendPast(Past{Count: 300, Chats: 10, Start: 1_700_000_000}, 3); err != nil {
		t.Fatal(err)
	}
	count := 0
	for range 3 {
		for _, chat := range receive(t, "a part of the history", parts).GetConversations() {
			for _, one := range chat.GetMessages() {
				if !strings.HasPrefix(one.GetMessage().GetMessage().GetConversation(), "old ") {
					t.Errorf("got %v", one)
				}
				count++
			}
		}
	}
	if count != 300 {
		t.Errorf("got %d messages", count)
	}
	waitFor(t, s, "the client to take note", func(st State) bool { return len(st.Parts) == 3 })
}

// checkPast reads the store of our client with another program: each message
// of the history is there once, in its chat and from its writer.
func checkPast(t *testing.T, file string, p Past) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query("SELECT id, chat, sender, text, at, ticks FROM msg WHERE id LIKE 'OLD%' ORDER BY n")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	i := 0
	for ; rows.Next(); i++ {
		var id, chat, sender, text string
		var at, ticks int64
		if err = rows.Scan(&id, &chat, &sender, &text, &at, &ticks); err != nil {
			t.Fatal(err)
		}
		n := p.chatOf(i)
		from, tick := p.jid(n).String(), int64(0)
		if i%4 == 0 {
			from, tick = "me", 4
		} else if n%5 == 4 {
			from = p.person(i % p.Chats).String()
		}
		want := fmt.Sprintf("OLD%07d %s %s old %d %d %d", i, p.jid(n), from, i, p.Start+int64(i), tick)
		if got := fmt.Sprintf("%s %s %s %s %d %d", id, chat, sender, text, at, ticks); got != want {
			t.Fatalf("row %d is %q, want %q", i, got, want)
		}
	}
	if err = rows.Err(); err != nil || i != p.Count {
		t.Errorf("%d of %d old messages are there, %v", i, p.Count, err)
	}
	// Who has no name is "Somebody". The number behind an address helps nobody.
	var digits int
	if err = db.QueryRow("SELECT (SELECT count(*) FROM msg WHERE name GLOB '[0-9]*' OR q_name GLOB '[0-9]*') + (SELECT count(*) FROM chat WHERE name GLOB '[0-9]*')").Scan(&digits); err != nil || digits != 0 {
		t.Errorf("%d names are numbers, %v", digits, err)
	}
	for n, want := range map[int]string{0: "~Person 0", 4: "Group 4"} {
		var name string
		var many, unread int
		if err = db.QueryRow("SELECT name, many, unread FROM chat WHERE id = ?", p.jid(n).String()).Scan(&name, &many, &unread); err != nil {
			t.Fatal(err)
		}
		if name != want || (many == 1) != (n == 4) || unread != n%3 {
			t.Errorf("chat %d is called %q, group %d, unread %d", n, name, many, unread)
		}
	}
}

func TestOurClientReadsTheHistory(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	past := Past{Count: 3000, Chats: 10, Start: 1_700_000_000}
	if err := s.SendPast(past, 4); err != nil {
		t.Fatal(err)
	}
	p.wait("past 100")
	if left, err := filepath.Glob(filepath.Join(keysOf(file), "part*")); err != nil || len(left) != 0 {
		t.Errorf("a file is still there: %q, %v", left, err)
	}
	waitFor(t, s, "the client to take note", func(st State) bool { return len(st.Parts) == 4 && s.Waiting() == 0 })
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// Whatever happens to a file, all messages arrive in the end.
func TestOurClientGetsSpoiledFilesAgain(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	s.SpoilFiles(FileGone, FileBroken, FileForged)
	past := Past{Count: 2000, Chats: 10, Start: 1_700_000_000}
	if err := s.SendPast(past, 1); err != nil {
		t.Fatal(err)
	}
	p.wait("past 100")
	if st := s.State(); len(st.Parts) != 4 || st.Fetched != 4 {
		t.Errorf("%d parts and %d downloads", len(st.Parts), st.Fetched)
	}
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// When the line breaks or the server is busy, nobody bothers the phone.
func TestOurClientFetchesAgainLater(t *testing.T) {
	for _, trouble := range []Trouble{FileShort, ServerBusy} {
		t.Run(string(trouble), func(t *testing.T) {
			t.Parallel()
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep.db")
			p := linkProbe(t, s, file)
			s.SpoilFiles(trouble)
			past := Past{Count: 2000, Chats: 10, Start: 1_700_000_000}
			begin := time.Now()
			if err := s.SendPast(past, 1); err != nil {
				t.Fatal(err)
			}
			p.wait("past 100")
			// The first pause is 2 seconds, and the second would be 8.
			if took := time.Since(begin); took < 2*time.Second || took > 8*time.Second {
				t.Errorf("it took %v", took)
			}
			if st := s.State(); st.Fetched != 2 || len(st.Parts) != 1 {
				t.Errorf("%d downloads and %d parts", st.Fetched, len(st.Parts))
			}
			p.quit()
			waitFor(t, s, "the goodbye", inPhase("closed"))
			checkPast(t, file, past)
		})
	}
}

// A file from before is checked like a new one. The phone is not asked again,
// because nothing is wrong with what it has sent.
func TestOurClientDoesNotBelieveAnOldFile(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	past := Past{Count: 2000, Chats: 10, Start: 1_700_000_000}
	if err := s.SendPast(past, 1); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(keysOf(file), "part"), bytes.Repeat([]byte("x"), 5000), 0o600); err != nil {
		t.Fatal(err)
	}
	p := startProbe(t, s, file)
	p.wait("past 100")
	if st := s.State(); st.Fetched != 1 || len(st.Parts) != 1 {
		t.Errorf("%d downloads and %d parts", st.Fetched, len(st.Parts))
	}
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// A client that is killed again and again goes on where it was.
func TestOurClientGoesOnWithTheHistory(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	past := Past{Count: 30_000, Chats: 40, Start: 1_700_000_000}
	if err := s.SendPast(past, 3); err != nil {
		t.Fatal(err)
	}
	kills := 0
	for begin := time.Now(); ; kills++ {
		p := startProbe(t, s, file)
		p.wait("link Link.Connected")
		timeout := time.After(time.Duration(40+30*kills) * time.Millisecond)
		for over := false; !over; {
			select {
			case line := <-p.lines:
				if line == "past 100" {
					p.quit()
					waitFor(t, s, "the goodbye", inPhase("closed"))
					if kills < 3 {
						t.Errorf("the client was killed only %d times", kills)
					}
					t.Logf("killed %d times", kills)
					// Nobody has asked the phone for a part again.
					if ids := slices.Compact(slices.Sorted(slices.Values(s.State().Parts))); len(ids) != 3 {
						t.Errorf("the phone has sent %q", ids)
					}
					checkPast(t, file, past)
					return
				}
			case <-timeout:
				over = true
			}
		}
		p.kill()
		waitFor(t, s, "the client to be gone", inPhase("closed"))
		if time.Since(begin) > time.Minute {
			t.Fatal("the client never comes to an end")
		}
	}
}

// What is on this computer already is saved also when the client may not connect
// any more, and nobody who wants to go on has to wait for that.
func TestOurClientSavesTheHistoryWithoutAConnection(t *testing.T) {
	for _, click := range []bool{false, true} {
		t.Run(fmt.Sprintf("click %v", click), func(t *testing.T) {
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep.db")
			p := linkProbe(t, s, file, "--read-only")
			past := Past{Count: 40_000, Chats: 40, Start: 1_700_000_000}
			if err := s.SendPast(past, 1); err != nil {
				t.Fatal(err)
			}
			if line := p.wait("past "); line == "past 100" {
				t.Fatal("the history was too short for this test")
			}
			p.kill()
			waitFor(t, s, "the client to be gone", inPhase("closed"))
			s.RefuseLogins(waBinary.Attrs{"reason": "402", "expire": "60"})
			p = stays(t, s, file)
			p.wait("halted Halt.Banned")
			if click {
				p.say("start")
				p.wait("link Link.Connected")
			}
			p.wait("past 100")
			if !click {
				p.wait("stopped")
			}
			if n := s.State().Fetched; n != 1 {
				t.Errorf("%d downloads", n)
			}
			p.quit()
			checkPast(t, file, past)
		})
	}
}

// The phone may call a part the last one while another one waits. 100 means that
// nothing is left.
func TestOurClientIsNotDoneBeforeTheLastPart(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	past := Past{Count: 200, Chats: 5, Start: 1_700_000_000}
	for k := range 2 {
		if err := s.SendHistory(past.Part(waHistorySync.HistorySync_FULL, uint32(k), 100, 100*k, 100*k+100), true); err != nil {
			t.Fatal(err)
		}
	}
	p := startProbe(t, s, file, "--read-only")
	p.wait("past 99")
	p.wait("past 100")
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// Half a file is no file. Without a connection there is no other, so the client
// stops, and fetches it when it is back.
func TestOurClientWaitsWithHalfAFile(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	s.SpoilFiles(FileStuck)
	past := Past{Count: 2000, Chats: 10, Start: 1_700_000_000}
	if err := s.SendPast(past, 1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "the download", func(st State) bool { return st.Fetched == 1 && s.Waiting() == 0 })
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	s.RefuseLogins(waBinary.Attrs{"reason": "402", "expire": "60"})
	p = stays(t, s, file)
	p.wait("halted Halt.Banned")
	p.wait("stopped")
	if n := s.State().Fetched; n != 1 {
		t.Errorf("%d downloads without a connection", n)
	}
	p.say("start")
	p.wait("past 100")
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// New messages do not wait for old ones. Each computer is as fast as it is, so
// the same is measured before the history, and nearly all messages count, as a
// single one can be held up by something else.
func TestTheHistoryDisturbsNobody(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"))
	over := false
	one := func() time.Duration {
		begin := time.Now()
		if err := s.SendText("new"); err != nil {
			t.Fatal(err)
		}
		for line := p.next(); !strings.HasPrefix(line, "message"); line = p.next() {
			over = over || line == "past 100"
		}
		return time.Since(begin)
	}
	tell := func(when string, took []time.Duration) (most, worst time.Duration) {
		slices.Sort(took)
		count := len(took)
		most, worst = took[count*95/100], took[count-1]
		step := 100 * time.Microsecond
		t.Logf("measured: %d new messages %s the history, the middle %v, 95 %% within %v, the worst %v", count, when, took[count/2].Round(step), most.Round(step), worst.Round(step))
		return most, worst
	}
	// The first ones also make the session and the chat.
	for range 5 {
		one()
	}
	var before, during []time.Duration
	for range 40 {
		before = append(before, one())
	}
	if err := s.SendPast(Past{Count: 40_000, Chats: 40, Start: 1_700_000_000}, 1); err != nil {
		t.Fatal(err)
	}
	for !over {
		during = append(during, one())
	}
	alone, _ := tell("before", before)
	most, worst := tell("during", during)
	if len(during) < 20 || most > max(200*time.Millisecond, historyFactor*alone) || worst > 5*time.Second {
		t.Error("the history holds up new messages")
	}
}

// So many times slower than without a history. It is 3 to 16, also on two busy
// cores, and about 100 when ten times as many old messages are saved in one
// step. Then there is also room for fewer than 20 new ones.
const historyFactor = 60

// What came while the client was away is more important than what is old.
func TestNewMessagesComeBeforeOldOnes(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	if err := s.SendPast(Past{Count: 2000, Chats: 10, Start: 1_700_000_000}, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PileUp(3000, 20, 1_800_000_000); err != nil {
		t.Fatal(err)
	}
	p := startProbe(t, s, file)
	for line := p.next(); line != "link Link.Connected"; line = p.next() {
		if strings.HasPrefix(line, "past") {
			t.Fatal("the old messages came first")
		}
	}
	p.wait("past 100")
}

// A file that never ends holds up nobody, not even the end of the program.
func TestOurClientLeavesAStuckFile(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"))
	s.SpoilFiles(FileStuck)
	if err := s.SendPast(Past{Count: 2000, Chats: 10, Start: 1_700_000_000}, 1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "the download", func(st State) bool { return st.Fetched == 1 })
	if err := s.SendText("still here"); err != nil {
		t.Fatal(err)
	}
	p.wait("message")
	p.say("quit")
	// The file server is given up after 30 seconds, so the end did not wait for it.
	ctx, stop := context.WithTimeout(t.Context(), waitTime)
	defer stop()
	gone := make(chan error, 1)
	go func() { gone <- p.cmd.Wait() }()
	select {
	case <-gone:
	case <-ctx.Done():
		t.Error("the client does not end")
	}
}

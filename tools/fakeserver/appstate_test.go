package main

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	people  = string(appstate.WAPatchCriticalUnblockLow)
	chats   = string(appstate.WAPatchRegularLow)
	actions = string(appstate.WAPatchRegularHigh)
)

// The original reads the state that our phone writes: a snapshot, a patch, a
// patch in a file and an entry that is taken out.
func TestWhatsmeowReadsTheState(t *testing.T) {
	s := startServer(t, NoFault)
	m := link(t, s)
	m.SetMediaHTTPClient(&http.Client{Transport: plain{&http.Transport{DialContext: (&net.Dialer{}).DialContext}}})
	pins := make(chan bool, 10)
	names := make(chan string, 10)
	m.EmitAppStateEventsOnFullSync = true
	m.AddEventHandler(func(event any) {
		switch e := event.(type) {
		case *events.Pin:
			pins <- e.Action.GetPinned()
		case *events.Contact:
			names <- e.Action.GetFullName()
		}
	})
	now := time.Now()
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	do(s.ChangeState(chats, now, false, pinEntry(minaPN, true), archiveEntry(groupJID, true)))
	do(s.Snapshot(chats))
	do(s.ChangeState(chats, now, false, pinEntry(minaPN, false)))
	do(s.ChangeState(people, now, true, contactEntry(minaPN, minaLID, "Mina from work")))
	do(s.ShareStateKeys())
	waitFor(t, s, "the keys to arrive", func(st State) bool { return len(st.Delivered) > 0 })
	ctx := context.Background()
	do(m.FetchAppState(ctx, appstate.WAPatchRegularLow, true, false))
	do(m.FetchAppState(ctx, appstate.WAPatchCriticalUnblockLow, true, false))
	if !receive(t, "the pin", pins) || receive(t, "the end of the pin", pins) {
		t.Error("the pins are wrong")
	}
	if name := receive(t, "the name", names); name != "Mina from work" {
		t.Errorf("the name is %q", name)
	}
	gone := pinEntry(minaPN, false)
	gone.Remove = true
	do(s.ChangeState(chats, now, false, gone, markEntry(minaPN, false)))
	do(m.FetchAppState(ctx, appstate.WAPatchRegularLow, false, false))
	version, _, err := m.Store.AppState.GetAppStateVersion(ctx, chats)
	if err != nil || version != 3 {
		t.Errorf("whatsmeow is at version %d, %v", version, err)
	}
}

// stateOf is the phone in a test. Each step that fails ends the test.
type stateOf struct {
	t *testing.T
	s *Server
	p *probe
}

// crash kills the client when the server has all its confirmations. What is not
// confirmed comes again after the next start, and would be counted twice.
func (x stateOf) crash() {
	x.t.Helper()
	waitFor(x.t, x.s, "all to be confirmed", func(State) bool { return x.s.Waiting() == 0 })
	x.p.kill()
	waitFor(x.t, x.s, "the client to be gone", inPhase("closed"))
}

func (x stateOf) do(err error) {
	x.t.Helper()
	if err != nil {
		x.t.Fatal(err)
	}
}

// says waits for these lines. Those of one chat come in this order, and the chats
// in any, as a whole collection has no order.
func (x stateOf) says(want ...string) {
	x.t.Helper()
	about := func(line string) string {
		words := strings.Fields(line)
		return strings.Join(words[:min(2, len(words))], " ")
	}
	for len(want) > 0 {
		got := x.p.wait("")
		i := slices.IndexFunc(want, func(line string) bool { return about(line) == about(got) })
		if i < 0 {
			continue
		}
		if got != want[i] {
			x.t.Errorf("got %q, want %q", got, want[i])
		}
		want = slices.Delete(want, i, i+1)
	}
}

// change has the phone write one patch, and the server tell the client.
func (x stateOf) change(name string, entries ...StateEntry) {
	x.t.Helper()
	x.do(x.s.ChangeState(name, time.Now(), false, entries...))
	x.do(x.s.TellState(name))
}

func logOf(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(keysOf(file), "log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// nothingOpen looks for a file with the address book in it, without a lock.
func (x stateOf) nothingOpen(file string) {
	x.t.Helper()
	x.do(filepath.WalkDir(filepath.Dir(file), func(path string, _ fs.DirEntry, err error) error {
		if filepath.Ext(path) == ".state" {
			x.t.Errorf("the address book lies open in %s", path)
		}
		return err
	}))
}

func stateLine(chat fmt.Stringer, pinned bool, muted string, archived, marked bool) string {
	pin := "-"
	if pinned {
		pin = "pinned"
	}
	return fmt.Sprintf("state %s %s %s %v %v", chat, pin, muted, archived, marked)
}

func TestOurClientReadsTheState(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, nil}
	now := time.Now()
	x.do(s.StartGroup(2))
	x.do(s.ChangeState(people, now, false, contactEntry(minaPN, minaLID, "Old name"), contactEntry(memberLID(0), memberLID(0), "Zoe")))
	x.do(s.Snapshot(people))
	x.do(s.ChangeState(people, now, true, contactEntry(minaPN, minaLID, "Mina from work")))
	x.do(s.ChangeState(chats, now, false, pinEntry(minaPN, true), archiveEntry(groupJID, true)))
	x.p = linkProbe(t, s, file, "--read-only")
	x.do(s.SendText("one"))
	x.p.wait("message")
	// The news is there, and the key is not.
	x.do(s.TellState(chats))
	x.do(s.SendText("still one"))
	x.p.wait("message")
	if s.State().StateAsked != 0 {
		t.Error("the client asks before it has a key")
	}
	x.do(s.ShareStateKeys())
	x.says("renamed "+minaLID.String()+" Mina from work", stateLine(minaLID, true, "0", false, false))
	// What is known of a chat counts from its first message on.
	x.do(s.SendToGroup(0, false, "hello all", false))
	if line := x.p.wait("Event.Chats"); !strings.Contains(line, "archived: true") || !strings.Contains(line, "The Crew") {
		t.Errorf("the new row is %s", line)
	}
	x.change(actions, muteEntry(minaPN, -1))
	x.says(stateLine(minaLID, true, "always", false, false))
	until := now.Add(8 * time.Hour).Unix()
	x.change(actions, muteEntry(minaPN, until), muteEntry(groupJID, 0))
	x.says(stateLine(minaLID, true, fmt.Sprint(until), false, false))
	x.change(chats, pinEntry(minaPN, false), markEntry(minaPN, false))
	x.says(stateLine(minaLID, false, fmt.Sprint(until), false, true))

	// The archive: who wants it has a chat come back with its next message.
	x.change(chats, unarchiveEntry(true))
	waitFor(t, s, "the answer", func(st State) bool { return st.StateAsked == 9 })
	x.do(s.SendToGroup(1, false, "anybody?", false))
	x.says(stateLine(groupJID, false, "0", false, false))

	// Away while the phone writes more than fits in one answer.
	x.crash()
	for i := range 2*patchesAtOnce + 1 {
		x.do(s.ChangeState(people, now, false, contactEntry(minaPN, minaLID, fmt.Sprintf("Mina %d", i))))
	}
	x.do(s.TellState(people))
	x.p = startProbe(t, s, file, "--read-only")
	x.says("renamed " + minaLID.String() + " Mina 2")
	x.says("renamed " + minaLID.String() + " Mina 5")
	x.says("renamed " + minaLID.String() + " Mina 6")
	gone := contactEntry(minaPN, minaLID, "")
	gone.Remove = true
	x.change(people, gone)
	// Out of the address book she is called as she calls herself.
	x.says("renamed " + minaLID.String() + " ~Mina")

	// Nothing is asked without news.
	asked := s.State().StateAsked
	x.crash()
	x.p = startProbe(t, s, file, "--read-only")
	x.p.wait("link Link.Connected")

	// Messages that go: one for us alone, all up to a time, the chat.
	x.do(s.SendText("two"))
	two := strings.Fields(x.p.wait("message " + minaLID.String()))[3]
	if now := s.State().StateAsked; now != asked {
		t.Errorf("asked %d times for nothing new", now-asked)
	}
	x.change(actions, forMeEntry(minaPN, two))
	x.says("gone " + two)
	x.change(actions, clearEntry(minaPN, now.Add(-time.Hour), true))
	x.says(fmt.Sprintf("cleared %s %d true", minaLID, now.Add(-time.Hour).Unix()))
	later := time.Now().Add(time.Minute)
	x.change(actions, deleteChatEntry(groupJID, later))
	x.says(fmt.Sprintf("cleared %s %d false", groupJID, later.Unix()), "chat gone "+groupJID.String())
	x.p.quit()

	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	x.do(err)
	defer func() { _ = db.Close() }()
	var all string
	x.do(db.QueryRow("SELECT group_concat(id || ' ' || name || ' ' || last || ' ' || pinned || ' ' || (muted > 1000) || ' ' || archived || ' ' || marked, '; ') FROM chat").Scan(&all))
	if log := logOf(t, file); strings.Contains(log, "a sum of the state is wrong") {
		t.Error("our sum is other than the one of the phone")
	}
	if want := minaLID.String() + " +" + minaPN.User + " still one 0 1 0 1"; all != want {
		t.Errorf("the chats are %q, want %q", all, want)
	}
}

// What the phone has not signed does not count, also when all sums are right.
func TestOurClientDoesNotBelieveAForgedEntry(t *testing.T) {
	for what, forge := range map[string]func(*StateEntry){
		"seal":  func(e *StateEntry) { e.BadSeal = true },
		"index": func(e *StateEntry) { e.BadIndex = true },
	} {
		t.Run(what, func(t *testing.T) {
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep.db")
			x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
			forged := pinEntry(minaPN, true)
			forge(&forged)
			x.do(s.ChangeState(chats, time.Now(), false, forged))
			x.do(s.ShareStateKeys())
			waitFor(t, s, "all questions", func(st State) bool { return st.StateAsked == 6 })
			x.do(s.SendText("hello"))
			if line := x.p.wait("message"); !strings.HasSuffix(line, "hello") {
				t.Errorf("got %q", line)
			}
			// The log is written after the window has heard of the message.
			waitFor(t, s, "a word about it", func(State) bool { return strings.Contains(logOf(t, file), "does not add up") })
		})
	}
}

// A file with a part of the state that cannot be had now holds up nothing else,
// and the next connection tries again.
func TestTheStateComesWithoutOneFile(t *testing.T) {
	for what, troubles := range map[string][]Trouble{"gone": {FileGone}, "busy": {ServerBusy, ServerBusy, ServerBusy}} {
		t.Run(what, func(t *testing.T) {
			s := startServer(t, NoFault)
			if err := s.StartGroup(2); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "keep.db")
			x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
			x.do(s.ChangeState(people, time.Now(), false, contactEntry(minaPN, minaLID, "Mina from work")))
			x.do(s.Snapshot(people))
			x.do(s.ChangeState(chats, time.Now(), false, archiveEntry(groupJID, true)))
			s.SpoilFiles(troubles...)
			x.do(s.ShareStateKeys())
			// The window never hears of this file. It is not ours to show.
			for want := stateLine(groupJID, false, "0", true, false); ; {
				line := x.p.waitLong("", 2*waitTime)
				if strings.HasPrefix(line, "file ") {
					t.Errorf("the window hears %q", line)
				}
				if line == want {
					break
				}
			}
			// After its last try it waits for the next connection.
			x.do(s.SendToGroup(1, false, "still here", false))
			x.p.wait("message")
			if got := s.State().Fetched; got != len(troubles) {
				t.Errorf("fetched %d times, not %d", got, len(troubles))
			}
			x.crash()
			x.p = startProbe(t, s, file, "--read-only")
			// Nothing to see in the window yet: there is no chat with her.
			waitFor(t, s, "the client to take it in", func(State) bool { return strings.Count(logOf(t, file), "changes of the state") == 2 })
			if got := s.State().Fetched; got != len(troubles)+1 {
				t.Errorf("fetched %d times, not %d", got, len(troubles)+1)
			}
			x.do(s.SendText("hello"))
			if line := x.p.wait("Event.Chats"); !strings.Contains(line, "name: Mina from work") {
				t.Errorf("the new row is %s", line)
			}
			x.p.wait("message")
			x.p.quit()
			db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
			x.do(err)
			defer func() { _ = db.Close() }()
			var name string
			x.do(db.QueryRow("SELECT name FROM msg ORDER BY n DESC").Scan(&name))
			if name != "Mina from work" {
				t.Errorf("the writer is called %q", name)
			}
		})
	}
}

// A phone that never answers is not asked for ever.
func TestThePhoneIsAskedFiveTimesForAKey(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
	x.do(s.ChangeState(chats, time.Now(), false, archiveEntry(groupJID, true)))
	x.do(s.ShareStateKeys())
	x.p.wait("state ")
	s.NewStateKey()
	x.change(chats, archiveEntry(groupJID, false))
	waitFor(t, s, "the first question", func(st State) bool { return len(st.KeysAsked) == 1 })
	// Each start asks once more, and then no more. It is killed when that is
	// through: a question counts before it is sent, so an earlier end loses one.
	refused := func() int { return strings.Count(logOf(t, file), "not asked again") }
	for start := 2; start <= 7; start++ {
		x.crash()
		before := refused()
		x.p = startProbe(t, s, file, "--read-only")
		if start <= 5 {
			waitFor(t, s, fmt.Sprint("question ", start), func(st State) bool { return len(st.KeysAsked) == start })
		} else {
			waitFor(t, s, "the client to ask no more", func(State) bool { return refused() > before })
		}
	}
	if got := len(s.State().KeysAsked); got != 5 {
		t.Errorf("the phone was asked %d times", got)
	}
	x.do(s.ShareStateKeys())
	x.says(stateLine(groupJID, false, "0", false, false))
}

// The state can be here before the history, and after it.
func TestTheStateAndTheHistoryInAnyOrder(t *testing.T) {
	past := Past{Count: 100, Chats: 5, Start: 1_700_000_000}
	for _, first := range []string{"state", "history"} {
		t.Run(first+" first", func(t *testing.T) {
			s := startServer(t, NoFault)
			file := filepath.Join(t.TempDir(), "keep.db")
			x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
			x.do(s.ChangeState(people, time.Now(), false, contactEntry(past.jid(0), past.jid(0), "Zoe from school")))
			x.do(s.ChangeState(chats, time.Now(), false, archiveEntry(past.jid(0), true), pinEntry(past.jid(1), true)))
			history := func() {
				x.do(s.SendPast(past, 1))
				x.p.wait("past 100")
			}
			if first == "history" {
				history()
			}
			x.do(s.ShareStateKeys())
			x.p.wait("state ")
			if first == "state" {
				history()
			}
			x.p.quit()
			db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
			x.do(err)
			defer func() { _ = db.Close() }()
			for i, want := range []string{"Zoe from school false true", "~Person 1 true false", "~Person 2 false false"} {
				var name string
				var pinned, archived bool
				x.do(db.QueryRow("SELECT name, pinned > 0, archived FROM chat WHERE id = ?", past.jid(i).String()).Scan(&name, &pinned, &archived))
				if got := fmt.Sprint(name, " ", pinned, " ", archived); got != want {
					t.Errorf("chat %d is %q, want %q", i, got, want)
				}
			}
			var writer string
			x.do(db.QueryRow("SELECT name FROM msg WHERE sender = ? LIMIT 1", past.jid(0).String()).Scan(&writer))
			if first == "state" && writer != "Zoe from school" {
				t.Errorf("the writer is called %q", writer)
			}
		})
	}
}

// Patches twice, with a gap, and a whole collection that nobody has asked for.
func TestOurClientDoesNotBelieveAnswersThatDoNotFit(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
	x.do(s.ChangeState(chats, time.Now(), false, pinEntry(minaPN, true), archiveEntry(groupJID, true)))
	x.do(s.Snapshot(chats))
	x.do(s.ShareStateKeys())
	// Nobody has said yet who this number is. The first message does.
	x.says(stateLine(minaPN, true, "0", false, false))
	x.do(s.SendText("hello"))
	if line := x.p.wait("Event.Chats"); !strings.Contains(line, minaLID.String()) || strings.Contains(line, "pinned: 0") {
		t.Errorf("the new row is %s", line)
	}
	count := func() int { return s.State().StateAsked }
	settled := func(what string, want int) {
		t.Helper()
		waitFor(t, s, what, func(st State) bool { return st.StateAsked >= want })
		x.do(s.SendText(what))
		x.p.wait("message")
		if got := count(); got != want {
			t.Errorf("%s: asked %d times, not %d", what, got, want)
		}
	}
	settled("all five", 5)
	// Patches that it knows already: it asks for everything once more.
	marked := true
	before := count()
	s.SpoilState(StateRepeat)
	x.change(chats, markEntry(minaPN, false))
	x.says(stateLine(minaLID, true, "0", false, true))
	settled("repeated", before+2)
	// Without the first of two patches nothing adds up.
	before = count()
	s.SpoilState(StateGap)
	marked = !marked
	x.do(s.ChangeState(chats, time.Now(), false, muteEntry(groupJID, -1)))
	x.change(chats, markEntry(minaPN, !marked))
	x.says(stateLine(minaLID, true, "0", false, marked), stateLine(groupJID, false, "always", true, false))
	settled("a gap", before+2)
	// A whole collection that nobody has asked for could be an old one. Now the client asks for it, and gets the new one.
	before = count()
	s.SpoilState(StateWhole)
	marked = !marked
	x.do(s.ChangeState(chats, time.Now(), false, muteEntry(groupJID, 0)))
	x.change(chats, markEntry(minaPN, !marked))
	x.says(stateLine(groupJID, false, "0", true, false), stateLine(minaLID, true, "0", false, marked))
	settled("an old whole", before+3)
	// All that comes is older than what we had. The log says it, and the next news brings the rest.
	s.SpoilState(StateChanged, StateBehind)
	marked = !marked
	before = count()
	x.change(chats, markEntry(minaPN, !marked))
	settled("behind", before+2)
	waitFor(t, s, "a word about it", func(State) bool {
		return strings.Count(logOf(t, file), "the state read anew has version 1, and it was ") == 1
	})
	marked = !marked
	x.change(chats, markEntry(minaPN, !marked))
	waitFor(t, s, "the rest", func(st State) bool { return st.StateAsked >= before+5 })
	// Somebody has left the address book, and all that comes is a whole one without them.
	x.change(people, contactEntry(minaPN, minaLID, "Mina from work"))
	x.says("renamed " + minaLID.String() + " Mina from work")
	gone := contactEntry(minaPN, minaLID, "")
	gone.Remove = true
	s.SpoilState(StateChanged)
	x.do(s.ChangeState(people, time.Now(), false, gone))
	x.do(s.Snapshot(people))
	x.do(s.TellState(people))
	x.says("renamed " + minaLID.String() + " +" + minaPN.User)
}

func TestOurClientDoesNotBelieveAWrongState(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
	x.do(s.ChangeState(chats, time.Now(), false, pinEntry(minaPN, true), archiveEntry(groupJID, true)))
	x.do(s.Snapshot(chats))
	x.do(s.ShareStateKeys())
	// Nobody has said yet who this number is. The first message does.
	x.says(stateLine(minaPN, true, "0", false, false))
	x.do(s.SendText("hello"))
	if line := x.p.wait("Event.Chats"); !strings.Contains(line, minaLID.String()) || strings.Contains(line, "pinned: 0") {
		t.Errorf("the new row is %s", line)
	}
	count := func() int { return s.State().StateAsked }
	settled := func(what string, want int) {
		t.Helper()
		waitFor(t, s, what, func(st State) bool { return st.StateAsked >= want })
		x.do(s.SendText(what))
		x.p.wait("message")
		if got := count(); got != want {
			t.Errorf("%s: asked %d times, not %d", what, got, want)
		}
	}
	settled("all five", 5)
	// Each is asked once more, for the whole collection, and then it is right.
	marked := false
	for _, trouble := range []StateTrouble{StateChanged, StateOld} {
		before := count()
		s.SpoilState(trouble)
		marked = !marked
		x.change(chats, markEntry(minaPN, !marked))
		x.says(stateLine(minaLID, true, "0", false, marked))
		settled(string(trouble), before+2)
	}
	x.nothingOpen(file)
	// Wrong twice: it is left alone until there is news.
	before := count()
	s.SpoilState(StateChanged, StateMissing)
	x.change(chats, muteEntry(minaPN, -1))
	settled("wrong twice", before+2)
	x.change(chats, pinEntry(minaPN, false))
	// It reads the whole collection, and more patches than fit in one answer.
	x.says(stateLine(minaLID, true, "always", false, false), stateLine(minaLID, false, "always", false, false))
	settled("right again", before+4)
	// A wrong sum under a genuine patch is taken, as the original does.
	s.SpoilState(StateSum)
	x.change(chats, pinEntry(minaPN, true))
	x.says(stateLine(minaLID, true, "always", false, false))
	settled("a wrong sum", before+5)
	// No answer: the next connection asks again. And an answer without an end.
	s.SpoilState(StateRefused)
	x.change(chats, pinEntry(minaPN, false))
	settled("refused", before+6)
	s.SpoilState(StateEndless)
	x.crash()
	x.p = startProbe(t, s, file, "--read-only")
	settled("endless", before+7)
	x.change(chats, markEntry(minaPN, false))
	x.says(stateLine(minaLID, false, "always", false, true))

	// A new key that has not come yet.
	s.NewStateKey()
	x.change(chats, pinEntry(minaPN, true))
	settled("no key", before+9)
	x.change(chats, muteEntry(minaPN, 0))
	settled("still no key", before+10)
	if asked := s.State().KeysAsked; !slices.Equal(asked, []string{"000000000002"}) {
		t.Errorf("the phone was asked for the keys %q", asked)
	}
	x.do(s.ShareStateKeys())
	x.says(stateLine(minaLID, true, "0", false, true))
}

// Many people who only stand in the address book.
func crowdPN(i int) types.JID {
	return types.JID{User: fmt.Sprintf("155503%06d", i), Server: types.DefaultUserServer}
}

func crowdLID(i int) types.JID {
	return types.JID{User: fmt.Sprintf("300000%09d", i), Server: types.HiddenUserServer}
}

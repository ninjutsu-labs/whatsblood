package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/store"
	waLog "go.mau.fi/whatsmeow/util/log"
)

// Five people with two devices each write in a group. The client reads all of
// it, also after a new start and when a key was lost.
func TestOurClientReadsAGroup(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	if err := s.StartGroup(5); err != nil {
		t.Fatal(err)
	}
	var want []string
	write := func(person int, laptop bool, lost bool) {
		t.Helper()
		text := fmt.Sprintf("message %d", len(want))
		if err := s.SendToGroup(person, laptop, text, lost); err != nil {
			t.Fatal(err)
		}
		want = append(want, fmt.Sprintf("%s ~Member %d %s", memberLID(person), person, text))
	}
	for round := range 2 {
		for i := range 10 {
			write(i/2, i%2 == 1, round == 0 && i == 7)
			p.wait("message")
		}
	}
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	for i := range 10 {
		write(i/2, i%2 == 1, false)
	}
	p = startProbe(t, s, file)
	p.wait("link Link.Connected")
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	if asked := s.State().Retried; len(asked) != 1 {
		t.Errorf("the client has asked again for %q", asked)
	}
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.Query("SELECT sender, name, text FROM msg WHERE chat = ? ORDER BY n", groupJID.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var sender, name, text string
		if err := rows.Scan(&sender, &name, &text); err != nil {
			t.Fatal(err)
		}
		got = append(got, sender+" "+name+" "+text)
	}
	if rows.Err() != nil || !slices.Equal(got, want) {
		t.Errorf("in the group is %q, want %q", got, want)
	}
	var name string
	var many int
	if err := db.QueryRow("SELECT name, many FROM chat WHERE id = ?", groupJID.String()).Scan(&name, &many); err != nil {
		t.Fatal(err)
	}
	if name != "The Crew" || many != 1 {
		t.Errorf("the chat is called %q, group %d", name, many)
	}
}

// The client knows its groups from the first login on, and hears what happens
// in them: now, while it is away, and each of it once.
func TestOurClientKnowsItsGroups(t *testing.T) {
	s := startServer(t, NoFault)
	if err := s.StartGroup(5); err != nil {
		t.Fatal(err)
	}
	// The answer is larger than what Blood takes by itself.
	s.AddCrowds(300, 200)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	waitFor(t, s, "the question about groups", func(st State) bool { return st.GroupsTold == 1 })
	people := func(tag string, all ...int) waBinary.Node {
		var list []waBinary.Node
		for _, i := range all {
			list = append(list, waBinary.Node{Tag: "participant", Attrs: waBinary.Attrs{"jid": memberLID(i)}})
		}
		return waBinary.Node{Tag: tag, Content: list}
	}
	change := func(what waBinary.Node, want string) {
		t.Helper()
		if err := s.ChangeGroup(what); err != nil {
			t.Fatal(err)
		}
		if line := p.wait("message " + groupJID.String()); !strings.HasSuffix(line, want) {
			t.Errorf("%q, want %q", line, want)
		}
	}
	change(people("remove", 2, 3), "<~Member 0 removed +15550200002 and somebody>")
	if err := s.SendToGroup(3, false, "hello", false); err != nil {
		t.Fatal(err)
	}
	p.wait("message " + groupJID.String())
	change(waBinary.Node{Tag: "subject", Attrs: waBinary.Attrs{"subject": "Night shift"}}, "named the group “Night shift”>")
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	change = func(what waBinary.Node, _ string) {
		if err := s.ChangeGroup(what); err != nil {
			t.Fatal(err)
		}
	}
	change(waBinary.Node{Tag: "locked"}, "")
	change(waBinary.Node{Tag: "subject", Attrs: waBinary.Attrs{"subject": "Day shift"}}, "")
	p = startProbe(t, s, file, "--read-only")
	p.wait("link Link.Connected")
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var name string
	var notices int
	if err := db.QueryRow("SELECT name, (SELECT count(*) FROM msg WHERE chat = chat.id AND kind = 7) FROM chat WHERE id = ?", groupJID.String()).Scan(&name, &notices); err != nil {
		t.Fatal(err)
	}
	if name != "Day shift" || notices != 4 {
		t.Errorf("the group is called %q and has %d notices", name, notices)
	}
	if told := s.State().GroupsTold; told != 1 {
		t.Errorf("the client has asked %d times about its groups", told)
	}
}

// What the window asks for: who is in the group, who is in the address book, and
// who has read a message. All of it comes from the disk. What a client that only
// reads may not do gets a no at once.
func TestOurClientAnswersTheWindow(t *testing.T) {
	s := startServer(t, NoFault)
	if err := s.StartGroup(3); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
	waitFor(t, s, "the question about groups", func(st State) bool { return st.GroupsTold == 1 })
	x.do(s.ChangeState(people, time.Now(), false, contactEntry(minaPN, minaLID, "Mina Harker")))
	x.do(s.ShareStateKeys())
	waitFor(t, s, "the state", func(st State) bool { return st.StateAsked >= 5 })
	x.do(s.SendToGroup(0, false, "hello", false))
	line := strings.Fields(x.p.wait("message " + groupJID.String()))
	id := line[3]
	chat := groupJID.String()

	x.p.say("info " + chat)
	if line := x.p.wait("info " + chat); !strings.Contains(line, "~Member 0") || !strings.Contains(line, "You") {
		t.Errorf("the page about the group: %q", line)
	}
	// Somebody goes, and the page comes again by itself.
	x.do(s.ChangeGroup(waBinary.Node{Tag: "remove", Content: []waBinary.Node{{Tag: "participant", Attrs: waBinary.Attrs{"jid": memberLID(2)}}}}))
	if line := x.p.wait("info " + chat); strings.Count(line, ",") != 2 {
		t.Errorf("the page after that: %q", line)
	}
	x.p.say("people")
	if line := x.p.wait("people 7"); line != "people 7 "+minaLID.String()+" Mina Harker +"+minaPN.User {
		t.Errorf("the address book: %q", line)
	}
	x.p.say("leave " + chat)
	x.p.wait("done 8 Why.NotAllowed")

	// The message becomes one of mine.
	x.crash()
	rw, err := sql.Open("sqlite", "file:"+file)
	x.do(err)
	_, err = rw.Exec("UPDATE msg SET sender = 'me' WHERE id = ?", id)
	x.do(err)
	x.do(rw.Close())
	x.p = startProbe(t, s, file, "--read-only")
	x.p.wait("link Link.Connected")
	x.p.say("receipts " + chat + " " + id)
	if line := x.p.wait("receipts " + id); !strings.HasPrefix(line, "receipts "+id+" read  got  unknown ") || strings.Count(line, ",") != 1 {
		t.Errorf("nobody has it yet: %q", line)
	}
	x.do(s.SendGroupReceipt(0, "", id))
	if line := x.p.wait("receipts " + id); !strings.Contains(line, " got ~Member 0 unknown ") {
		t.Errorf("one has it: %q", line)
	}
	// The question counts on the next connection too.
	x.do(s.Restart())
	x.p.wait("link Link.Connected")
	x.do(s.SendGroupReceipt(1, "read", id))
	if line := x.p.wait("receipts " + id); strings.Contains(line, " read  got ") || !strings.HasSuffix(line, " unknown ") {
		t.Errorf("one has it, and one has read it: %q", line)
	}
	x.do(s.SendGroupReceipt(0, "read", id))
	x.p.wait("ticked " + id + " Ticks.Read")
	x.p.say("receipts " + chat + " " + id)
	for line := ""; !strings.HasSuffix(line, " got  unknown "); {
		line = x.p.wait("receipts " + id)
	}
}

// Member 0 is an admin, and the others are not. The original code makes the
// order to delete what somebody else wrote.
func TestOurClientLetsOnlyAdminsDelete(t *testing.T) {
	s := startServer(t, NoFault)
	if err := s.StartGroup(3); err != nil {
		t.Fatal(err)
	}
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"), "--read-only")
	deletes := func(who int, id string) {
		t.Helper()
		pn, lid := s.group.members[who*2].pn, s.group.members[who*2].lid
		original := whatsmeow.NewClient(&store.Device{ID: &pn, LID: lid}, waLog.Noop)
		if err := s.WriteToGroup(who, false, original.BuildRevoke(groupJID, memberLID(1), id), false); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"first", "second"} {
		if err := s.SendToGroup(1, false, text, false); err != nil {
			t.Fatal(err)
		}
		p.wait("message")
	}
	sent := s.State().Sent
	first, second := sent[len(sent)-2], sent[len(sent)-1]
	deletes(2, first)
	deletes(0, second)
	if line := p.wait("deleted"); line != "deleted "+second {
		t.Errorf("after both orders came %q", line)
	}
	p.quit()
}

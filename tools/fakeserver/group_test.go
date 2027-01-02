package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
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
	p.say("quit")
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
	p.say("quit")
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

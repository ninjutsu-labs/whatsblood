package main

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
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
	if name != "Group" || many != 1 {
		t.Errorf("the chat is called %q, group %d", name, many)
	}
}

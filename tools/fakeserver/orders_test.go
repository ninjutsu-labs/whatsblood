package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A new chat by its number, a new group, and everything a person can do to a
// group. What the server does not do is said, and for whom.
func TestOurClientLooksAfterGroups(t *testing.T) {
	s := startServer(t, NoFault)
	if err := s.StartGroup(4); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, linkProbe(t, s, file)}
	waitFor(t, s, "the question about groups", func(st State) bool { return st.GroupsTold == 1 })
	ask := func(command, want string) {
		t.Helper()
		x.p.say(command)
		word, _, _ := strings.Cut(want, " ")
		if line := x.p.wait(word + " "); line != want {
			t.Errorf("%s: %q, want %q", command, line, want)
		}
	}
	one, two, three := memberLID(1).String(), memberLID(2).String(), memberLID(3).String()

	// Somebody we have never written to.
	x.p.say("newchat +1-555-020-0001")
	if line := x.p.wait("Event.Chats"); !strings.Contains(line, "id: "+one+", name: +15550200001, group: false") {
		t.Errorf("the new chat: %q", line)
	}
	x.p.wait("opened 1 Why.Nothing " + one)
	// It is there already, and is only opened.
	ask("newchat 0015550200001", "opened 1 Why.Nothing "+one)
	ask("newchat +1555999", "opened 1 Why.NotThere ")
	ask("newchat 5550200001", "opened 1 Why.NotThere ")

	s.MakePrivate(memberLID(2), "403")
	x.p.say("newgroup Choir " + one + "," + two + "," + one)
	line := x.p.wait("Event.Chats")
	_, chat, _ := strings.Cut(line, "id: ")
	chat, _, _ = strings.Cut(chat, ",")
	if !strings.Contains(line, "id: "+chat+", name: Choir, group: true") {
		t.Errorf("the new group: %q", line)
	}
	x.p.wait("opened 2 Why.Nothing " + chat)
	ask("info "+chat, "info "+chat+" You*,+15550200001 true  ")
	ask("add "+chat+" "+two+","+three+","+one, "refused 3 "+two+" Why.Private")
	x.p.wait("done 3 Why.Nothing")
	ask("promote "+chat+" "+three, "done 5 Why.Nothing")
	ask("remove "+chat+" "+one, "done 4 Why.Nothing")
	ask("remove "+chat+" "+one, "done 4 Why.NotThere")
	// Twice, because the second one has to name the first.
	ask("about "+chat+" Mondays", "done 7 Why.Nothing")
	ask("about "+chat+" Tuesdays", "done 7 Why.Nothing")
	ask("rename "+chat+" Band", "done 6 Why.Nothing")
	ask("info "+chat, "info "+chat+" You*,somebody* true  Tuesdays")
	// Also what has to be known after a new start.
	x.crash()
	x.p = startProbe(t, s, file)
	x.p.wait("link Link.Connected")
	s.DescribeForOthers("Sundays")
	ask("about "+chat+" Fridays", "done 7 Why.Nothing")
	s.Refuse("403")
	ask("rename "+chat+" Nope", "done 6 Why.NotAllowed")
	s.Refuse("")
	// The line breaks before the answer. Nobody knows whether it happened, and it is not sent again.
	before := len(s.OrdersTaken())
	s.Refuse("silent")
	x.p.say("rename " + chat + " Late")
	waitFor(t, s, "the order", func(State) bool { return slices.Contains(s.ordersSince(before), "subject") })
	x.do(s.Restart())
	x.p.wait("done 6 Why.Other")
	x.p.wait("link Link.Connected")
	s.Refuse("")
	ask("leave "+chat, "done 8 Why.Nothing")
	ask("info "+chat, "info "+chat+" somebody* false  Fridays")
	if all := s.ordersSince(before); !slices.Equal(all, []string{"subject", "leave"}) {
		t.Errorf("the server has heard %v", all)
	}
}

func (s *Server) ordersSince(n int) []string { return s.OrdersTaken()[n:] }

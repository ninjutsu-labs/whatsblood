package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// whatsmeow understands what we say about a community, so our client may be
// measured by it.
func TestWhatsmeowReadsTheCommunity(t *testing.T) {
	s := startServer(t, NoFault)
	s.StartCommunity()
	m := link(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), waitTime)
	defer cancel()
	waitFor(t, s, "the login", inPhase("ready"))

	groups, err := m.GetJoinedGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := map[types.JID]*types.GroupInfo{}
	for _, g := range groups {
		found[g.JID] = g
	}
	if len(found) != 3 || !found[townJID(0)].IsParent || !found[townJID(townNews)].IsDefaultSubGroup || !found[townJID(townNews)].IsAnnounce ||
		found[townJID(townChoir)].LinkedParentJID != townJID(0) || found[townJID(townChoir)].IsDefaultSubGroup {
		t.Errorf("the groups: %+v", groups)
	}
	below, err := m.GetSubGroups(ctx, townJID(0))
	if err != nil {
		t.Fatal(err)
	}
	if len(below) != 4 || !below[0].IsDefaultSubGroup || below[2].JID != townJID(townChess) || below[2].Name != "Chess" || below[3].IsDefaultSubGroup {
		t.Errorf("the groups of the community: %+v", below)
	}
	if _, err := m.GetSubGroups(ctx, townJID(townChoir)); err == nil {
		t.Error("a group that is no community has groups")
	}

	heard := make(chan *events.GroupInfo, 4)
	m.AddEventHandler(func(e any) {
		if g, ok := e.(*events.GroupInfo); ok {
			heard <- g
		}
	})
	for _, in := range []bool{false, true} {
		if err := s.TieGroup(townChoir, in); err != nil {
			t.Fatal(err)
		}
		for _, want := range []struct {
			chat, other types.JID
			kind        types.GroupLinkChangeType
		}{{townJID(0), townJID(townChoir), types.GroupLinkChangeTypeSub}, {townJID(townChoir), townJID(0), types.GroupLinkChangeTypeParent}} {
			g := receive(t, "a notice about the community", heard)
			change := g.Unlink
			if in {
				change = g.Link
			}
			if change == nil || g.JID != want.chat || change.Type != want.kind || change.Group.JID != want.other {
				t.Errorf("in %t, from %s: %+v", in, want.chat, change)
			}
		}
	}
}

// A group goes out of the community and comes back, and another one that we are
// not in goes too. Our group says it. The community is no chat.
func TestOurClientLivesInACommunity(t *testing.T) {
	s := startServer(t, NoFault)
	s.StartCommunity()
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	waitFor(t, s, "the question about groups", func(st State) bool { return st.GroupsTold == 1 })
	tie := func(n int, in bool) {
		t.Helper()
		if err := s.TieGroup(n, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct {
		in   bool
		want string
	}{{false, "<~Ada took this group out of the community “Our Town”>"}, {true, "<~Ada added this group to the community “Our Town”>"}} {
		tie(townChess, x.in)
		tie(townChoir, x.in)
		if line := p.wait("message "); !strings.HasPrefix(line, "message "+townJID(townChoir).String()) || !strings.HasSuffix(line, x.want) {
			t.Errorf("%q, want %q", line, x.want)
		}
	}
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	// The name of the community was told with the groups, so nobody asks again.
	if told := s.State().GroupsTold; told != 1 {
		t.Errorf("the client has asked %d times about its groups", told)
	}
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var chats, town int
	if err := db.QueryRow("SELECT count(*), coalesce(sum(id = ?), 0) FROM chat", townJID(0).String()).Scan(&chats, &town); err != nil {
		t.Fatal(err)
	}
	if chats != 1 || town != 0 {
		t.Errorf("%d chats, and %d for the community", chats, town)
	}
}

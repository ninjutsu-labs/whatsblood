package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

// The groups of the community. We are in the first two, and not in the others.
const (
	townNews = iota + 1
	townChoir
	townChess
	townGarden
)

// townJID is the community itself with 0, and else one of its groups.
func townJID(n int) types.JID {
	return types.JID{User: fmt.Sprintf("1203638%011d", n), Server: types.GroupServer}
}

// townGroup is a group of the community, or one that could become one.
type townGroup struct {
	jid  types.JID
	name string
	in   bool // the client's person is in it
	asks bool // an admin has to agree
	out  bool // it does not belong to the community now
}

// StartCommunity makes a community that somebody else leads: its
// announcements, a choir with us in it, and two groups that we could join.
func (s *Server) StartCommunity() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.town = []*townGroup{
		{jid: townJID(townNews), name: "Our Town", in: true}, {jid: townJID(townChoir), name: "Choir", in: true},
		{jid: townJID(townChess), name: "Chess"}, {jid: townJID(townGarden), name: "Garden", asks: true},
	}
}

func townMembers(me *contact) []waBinary.Node {
	return []waBinary.Node{
		{Tag: "participant", Attrs: waBinary.Attrs{"jid": me.lid.ToNonAD(), "phone_number": me.pn.ToNonAD()}},
		{Tag: "participant", Attrs: waBinary.Attrs{"jid": crowdMember(1), "type": "superadmin"}},
	}
}

func (g *townGroup) node(me *contact) waBinary.Node {
	all := townMembers(me)
	if !g.out {
		all = append(all, waBinary.Node{Tag: "linked_parent", Attrs: waBinary.Attrs{"jid": townJID(0)}})
	}
	if g.jid == townJID(townNews) {
		all = append(all, waBinary.Node{Tag: "default_sub_group"}, waBinary.Node{Tag: "announcement", Attrs: waBinary.Attrs{"v_id": "1"}})
	}
	if g.asks {
		all = append(all, waBinary.Node{Tag: "membership_approval_mode", Content: []waBinary.Node{{Tag: "group_join", Attrs: waBinary.Attrs{"state": "on"}}}})
	}
	return waBinary.Node{Tag: "group", Attrs: waBinary.Attrs{"id": g.jid.User, "subject": g.name, "addressing_mode": "lid", "creation": time.Now().Unix()}, Content: all}
}

// townNodes describes the community and those of its groups that we are in. It
// needs the lock.
func (s *Server) townNodes() []waBinary.Node {
	if s.town == nil {
		return nil
	}
	all := []waBinary.Node{{Tag: "group", Attrs: waBinary.Attrs{"id": townJID(0).User, "subject": "Our Town", "addressing_mode": "lid", "creation": time.Now().Unix()},
		Content: append(townMembers(s.me), waBinary.Node{Tag: "parent", Attrs: waBinary.Attrs{"default_membership_approval_mode": "request_required"}})}}
	for _, g := range s.town {
		if g.in {
			all = append(all, g.node(s.me))
		}
	}
	return all
}

// aboutTown answers a question to the community or to one of its groups. Nil
// means that it is about something else. It needs the lock.
func (s *Server) aboutTown(id string, question *waBinary.Node) *waBinary.Node {
	to, _ := question.Attrs["to"].(types.JID)
	if _, ok := question.GetOptionalChildByTag("sub_groups"); ok {
		if s.town == nil || to != townJID(0) {
			return refusedOrder(id, to, "404")
		}
		var all []waBinary.Node
		for _, g := range s.town {
			if g.out {
				continue
			}
			node := waBinary.Node{Tag: "group", Attrs: waBinary.Attrs{"id": g.jid.User, "subject": g.name, "s_t": time.Now().Unix()}}
			if g.jid == townJID(townNews) {
				node.Content = []waBinary.Node{{Tag: "default_sub_group"}}
			}
			all = append(all, node)
		}
		answer := result(id, waBinary.Node{Tag: "sub_groups", Content: all})
		answer.Attrs["from"] = to
		return &answer
	}
	for _, node := range s.townNodes() {
		if node.Attrs["id"] == to.User {
			answer := result(id, node)
			answer.Attrs["from"] = to
			return &answer
		}
	}
	return nil
}

// TieGroup puts a group into the community, or takes it out. The community
// says it, and the group too when we are in it.
func (s *Server) TieGroup(n int, in bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	first, second := s.newID(), s.newID()
	s.lock.Lock()
	defer s.lock.Unlock()
	i := slices.IndexFunc(s.town, func(g *townGroup) bool { return g.jid == townJID(n) })
	if i < 0 {
		return errors.New("the community has no such group")
	}
	g := s.town[i]
	g.out = !in
	say := func(id string, from types.JID, kind string, other types.JID, name string) {
		tie := waBinary.Node{Tag: "unlink", Attrs: waBinary.Attrs{"unlink_type": kind, "unlink_reason": "unlink_group"}}
		if in {
			tie = waBinary.Node{Tag: "link", Attrs: waBinary.Attrs{"link_type": kind}}
		}
		tie.Content = []waBinary.Node{{Tag: "group", Attrs: waBinary.Attrs{"jid": other, "subject": name, "s_t": time.Now().Unix()}}}
		s.deliver(ctx, waBinary.Node{Tag: "notification", Attrs: waBinary.Attrs{"from": from, "type": "w:gp2", "id": id, "participant": crowdMember(1),
			"notify": "Ada", "t": time.Now().Unix()}, Content: []waBinary.Node{tie}})
	}
	say(first, townJID(0), "sub_group", g.jid, g.name)
	if g.in {
		say(second, g.jid, "parent_group", townJID(0), "Our Town")
	}
	return nil
}

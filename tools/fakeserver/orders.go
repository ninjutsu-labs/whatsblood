package main

import (
	"fmt"
	"slices"
	"strings"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

// madeGroup is a group that the client has made.
type madeGroup struct {
	jid            types.JID
	name           string
	about, aboutID string
	members        []types.JID
	admins         map[types.JID]bool
}

// orders is what the client may do to groups, and what it did.
type orders struct {
	groups []*madeGroup
	// Whoever is in here cannot be added, for this reason.
	private map[types.JID]string
	// The next orders get this code instead of an answer, or with "silent" nothing at all.
	refuse string
	Taken  []string
}

// Refuse has the server say this code to every order from now on. "" ends it, and "silent" means no answer.
func (s *Server) Refuse(code string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.orders.refuse = code
}

// MakePrivate has somebody refuse to be added to groups.
func (s *Server) MakePrivate(who types.JID, code string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.orders.private == nil {
		s.orders.private = map[types.JID]string{}
	}
	s.orders.private[who] = code
}

// DescribeForOthers has another admin change the description of the last group
// that the client has made, and nobody tells the client.
func (s *Server) DescribeForOthers(text string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	g := s.orders.groups[len(s.orders.groups)-1]
	g.about, g.aboutID = text, "OTHERS"
}

// OrdersTaken tells what the client has asked for, in this order.
func (s *Server) OrdersTaken() []string {
	s.lock.Lock()
	defer s.lock.Unlock()
	return slices.Clone(s.orders.Taken)
}

func refusedOrder(id string, to any, code string) *waBinary.Node {
	return &waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"id": id, "type": "error", "from": to},
		Content: []waBinary.Node{{Tag: "error", Attrs: waBinary.Attrs{"code": code, "text": "no"}}}}
}

// node describes the group as the real server does. Its maker leads it.
func (g *madeGroup) node(me *contact, extra ...waBinary.Node) waBinary.Node {
	people := []waBinary.Node{{Tag: "participant", Attrs: waBinary.Attrs{"jid": me.lid.ToNonAD(), "phone_number": me.pn.ToNonAD(), "type": "superadmin"}}}
	for _, jid := range g.members {
		attrs := waBinary.Attrs{"jid": jid}
		if g.admins[jid] {
			attrs["type"] = "admin"
		}
		people = append(people, waBinary.Node{Tag: "participant", Attrs: attrs})
	}
	people = append(people, extra...)
	if g.about != "" {
		people = append(people, waBinary.Node{Tag: "description", Attrs: waBinary.Attrs{"id": g.aboutID}, Content: []waBinary.Node{{Tag: "body", Content: []byte(g.about)}}})
	}
	return waBinary.Node{Tag: "group", Attrs: waBinary.Attrs{"id": g.jid.User, "subject": g.name, "addressing_mode": "lid"}, Content: people}
}

// made finds a group that the client has made. It needs the lock.
func (s *Server) made(jid any) *madeGroup {
	for _, g := range s.orders.groups {
		if g.jid == jid {
			return g
		}
	}
	return nil
}

// add puts people into the group, and gives a node for each: with an error for
// those who cannot be added. It needs the lock.
func (s *Server) add(g *madeGroup, people []waBinary.Node) (in, out []waBinary.Node) {
	for _, p := range people {
		if p.Tag != "participant" {
			continue
		}
		jid, _ := p.Attrs["jid"].(types.JID)
		code := s.orders.private[jid]
		if s.contactAt(jid) == nil {
			code = "404"
		} else if code == "" && slices.Contains(g.members, jid) {
			code = "409"
		}
		if code != "" {
			out = append(out, waBinary.Node{Tag: "participant", Attrs: waBinary.Attrs{"jid": jid, "error": code}})
			continue
		}
		g.members = append(g.members, jid)
		in = append(in, waBinary.Node{Tag: "participant", Attrs: waBinary.Attrs{"jid": jid}})
	}
	return in, out
}

// order does what the client wants with a group. Nil means no answer.
func (s *Server) order(id string, iq *waBinary.Node) *waBinary.Node {
	s.lock.Lock()
	defer s.lock.Unlock()
	to := iq.Attrs["to"]
	if len(iq.GetChildren()) != 1 {
		return refusedOrder(id, to, "400")
	}
	what := iq.GetChildren()[0]
	s.orders.Taken = append(s.orders.Taken, what.Tag)
	if s.orders.refuse == "silent" {
		return nil
	} else if s.orders.refuse != "" {
		return refusedOrder(id, to, s.orders.refuse)
	}
	done := func(content ...waBinary.Node) *waBinary.Node {
		n := result(id, content...)
		n.Attrs["from"] = to
		return &n
	}
	switch what.Tag {
	case "create":
		name, _ := what.Attrs["subject"].(string)
		// The real one wants to know these too.
		for _, tag := range []string{"member_add_mode", "ephemeral", "membership_approval_mode"} {
			if _, ok := what.GetOptionalChildByTag(tag); !ok {
				return refusedOrder(id, to, "400")
			}
		}
		g := &madeGroup{jid: types.JID{User: fmt.Sprintf("12036300000000%04d", 100+len(s.orders.groups)), Server: types.GroupServer}, name: name, admins: map[types.JID]bool{}}
		_, out := s.add(g, what.GetChildren())
		s.orders.groups = append(s.orders.groups, g)
		return done(g.node(s.me, out...))
	case "leave":
		left, ok := what.GetOptionalChildByTag("group")
		if g := s.made(left.Attrs["id"]); ok && g != nil {
			s.orders.groups = slices.DeleteFunc(s.orders.groups, func(x *madeGroup) bool { return x == g })
			return done(waBinary.Node{Tag: "leave", Content: []waBinary.Node{{Tag: "group", Attrs: waBinary.Attrs{"id": g.jid}}}})
		}
		return refusedOrder(id, to, "404")
	}
	g := s.made(to)
	if g == nil {
		return refusedOrder(id, to, "404")
	}
	switch what.Tag {
	case "add":
		in, out := s.add(g, what.GetChildren())
		return done(waBinary.Node{Tag: "add", Content: append(in, out...)})
	case "remove", "promote", "demote":
		var all []waBinary.Node
		for _, p := range what.GetChildren() {
			jid, _ := p.Attrs["jid"].(types.JID)
			attrs := waBinary.Attrs{"jid": jid}
			if !slices.Contains(g.members, jid) {
				attrs["error"] = "404"
			} else if what.Tag == "remove" {
				g.members = slices.DeleteFunc(g.members, func(x types.JID) bool { return x == jid })
			} else {
				g.admins[jid] = what.Tag == "promote"
			}
			all = append(all, waBinary.Node{Tag: "participant", Attrs: attrs})
		}
		return done(waBinary.Node{Tag: what.Tag, Content: all})
	case "subject":
		name, _ := what.Content.([]byte)
		g.name = string(name)
		return done()
	case "description":
		// Whoever does not know the description that is there may not replace it.
		if before, _ := what.Attrs["prev"].(string); before != g.aboutID {
			return refusedOrder(id, to, "409")
		}
		body, _ := what.GetChildByTag("body").Content.([]byte)
		g.about, g.aboutID = string(body), ""
		if what.Attrs["delete"] != "true" {
			g.aboutID, _ = what.Attrs["id"].(string)
		}
		return done()
	}
	return refusedOrder(id, to, "400")
}

// whoHas answers the question who has a phone number.
func (s *Server) whoHas(user waBinary.Node) waBinary.Node {
	asked, _ := user.GetChildByTag("contact").Content.([]byte)
	number, _, _ := strings.Cut(string(asked), "@")
	c := s.contactAt(types.JID{User: number, Server: types.DefaultUserServer})
	if c == nil {
		return waBinary.Node{Tag: "user", Attrs: waBinary.Attrs{"pn_jid": types.JID{User: number, Server: types.DefaultUserServer}},
			Content: []waBinary.Node{{Tag: "contact", Attrs: waBinary.Attrs{"type": "out"}, Content: asked}}}
	}
	return waBinary.Node{Tag: "user", Attrs: waBinary.Attrs{"jid": c.lid, "pn_jid": c.pn},
		Content: []waBinary.Node{{Tag: "contact", Attrs: waBinary.Attrs{"type": "in"}, Content: asked}}}
}

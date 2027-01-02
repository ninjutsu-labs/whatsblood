package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/libsignal/groups"
	"go.mau.fi/libsignal/protocol"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

var groupJID = types.JID{User: "120363000000000001", Server: types.GroupServer}

// group is a group with the linked device in it. Each other member has a phone
// and a laptop, and each of these has a key of its own for the group.
type group struct {
	name    string
	members []*contact        // phone and laptop of the first person, then of the next
	told    map[*contact]bool // the client was sent the key of this device
	written map[string]groupMessage
}

type groupMessage struct {
	from *contact
	text string
}

func memberLID(person int) types.JID {
	return types.JID{User: fmt.Sprintf("200000000000%03d", person), Server: types.HiddenUserServer}
}

// StartGroup makes a group of so many people and the client's own person.
func (s *Server) StartGroup(people int) error {
	g := &group{name: "The Crew", told: map[*contact]bool{}, written: map[string]groupMessage{}}
	for i := range people {
		account := keys.NewKeyPair()
		pn := types.JID{User: fmt.Sprintf("15550200%03d", i), Server: types.DefaultUserServer}
		phone := newContact(memberLID(i), pn, fmt.Sprintf("Member %d", i), account)
		laptop, err := phone.companion(laptopDevice, account)
		if err != nil {
			return err
		}
		g.members = append(g.members, phone, laptop)
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	s.group = g
	s.contacts = append(s.contacts, g.members...)
	return nil
}

// shareKey is what the others need to read what this device writes to the group.
func (c *contact) shareKey(ctx context.Context) (*groups.GroupCipher, *waE2E.Message, error) {
	name := protocol.NewSenderKeyName(groupJID.String(), c.lid.SignalAddress())
	builder := groups.NewGroupSessionBuilder(c.store, signalSerializer)
	key, err := builder.Create(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	id := groupJID.String()
	return groups.NewGroupCipher(builder, name, c.store), &waE2E.Message{SenderKeyDistributionMessage: &waE2E.SenderKeyDistributionMessage{
		GroupID: &id, AxolotlSenderKeyDistributionMessage: key.Serialize()}}, nil
}

// direct is a message for the linked device alone, with the proof that a new
// session needs. It needs the lock.
func (s *Server) direct(ctx context.Context, from *contact, message *waE2E.Message) ([]waBinary.Node, error) {
	if err := s.meet(ctx, from); err != nil {
		return nil, err
	}
	body, kind, err := from.encrypt(ctx, deviceLID.SignalAddress(), message)
	if err != nil {
		return nil, err
	}
	out := []waBinary.Node{{Tag: "enc", Attrs: waBinary.Attrs{"v": "2", "type": kind}, Content: body}}
	if from.proof != nil && kind == "pkmsg" {
		proof, err := from.proofNode(true)
		if err != nil {
			return nil, err
		}
		out = append(out, proof)
	}
	return out, nil
}

// SendToGroup has one device of a member write. With lost the client is not
// given the key of this device, though the device believes so.
func (s *Server) SendToGroup(person int, laptop bool, text string, lost bool) error {
	return s.WriteToGroup(person, laptop, &waE2E.Message{Conversation: &text}, lost)
}

// WriteToGroup is the same with any message. Only a text can be sent again.
func (s *Server) WriteToGroup(person int, laptop bool, message *waE2E.Message, lost bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.linked == nil || s.group == nil {
		return errors.New("no client is linked, or there is no group")
	}
	at := person * 2
	if laptop {
		at++
	}
	from := s.group.members[at]
	cipher, key, err := from.shareKey(ctx)
	if err != nil {
		return err
	}
	var parts []waBinary.Node
	if !s.group.told[from] && !lost {
		if parts, err = s.direct(ctx, from, key); err != nil {
			return err
		}
	}
	s.group.told[from] = true
	plain, err := proto.Marshal(message)
	if err != nil {
		return err
	}
	sealed, err := cipher.Encrypt(ctx, append(plain, bytes.Repeat([]byte{5}, 5)...))
	if err != nil {
		return err
	}
	parts = append(parts, waBinary.Node{Tag: "enc", Attrs: waBinary.Attrs{"v": "2", "type": "skmsg"}, Content: sealed.SignedSerialize()})
	s.lastID++
	id := fmt.Sprintf("FAKE%06d", s.lastID)
	s.group.written[id] = groupMessage{from, message.GetConversation()}
	return s.toGroup(ctx, id, from, parts)
}

// toGroup hands a message on. It needs the lock.
func (s *Server) toGroup(ctx context.Context, id string, from *contact, parts []waBinary.Node) error {
	node := waBinary.Node{Tag: "message", Content: parts, Attrs: waBinary.Attrs{"from": groupJID, "participant": from.lid, "participant_pn": from.pn,
		"addressing_mode": "lid", "id": id, "type": "text", "t": time.Now().Unix(), "notify": from.name}}
	s.state.Sent = append(s.state.Sent, id)
	s.deliver(ctx, node)
	return nil
}

// writeAgain has a sender answer a client that could not read a message: in a
// new session, and for this client alone.
func (s *Server) writeAgain(ctx context.Context, receipt *waBinary.Node) error {
	id, _ := receipt.Attrs["id"].(string)
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.group != nil && receipt.Attrs["to"] == groupJID {
		return s.groupAgain(ctx, id, receipt.Attrs["participant"])
	}
	message, ok := s.again[id]
	if !ok || receipt.Attrs["to"] != minaLID {
		return nil
	}
	s.mina.forget(deviceLID.SignalAddress())
	parts, err := s.direct(ctx, s.mina, message)
	if err != nil {
		return err
	}
	node := waBinary.Node{Tag: "message", Content: parts, Attrs: waBinary.Attrs{"from": minaLID, "sender_pn": minaPN, "id": id,
		"type": "text", "t": time.Now().Unix(), "notify": "Mina"}}
	s.deliver(ctx, node)
	return nil
}

// groupAgain sends a message of a group once more, with the key for the group.
func (s *Server) groupAgain(ctx context.Context, id string, who any) error {
	m, ok := s.group.written[id]
	if !ok || who != m.from.lid {
		return fmt.Errorf("the client asks %v for %s, which is not from there", who, id)
	}
	m.from.forget(deviceLID.SignalAddress())
	_, message, err := m.from.shareKey(ctx)
	if err != nil {
		return err
	}
	message.Conversation = &m.text
	parts, err := s.direct(ctx, m.from, message)
	if err != nil {
		return err
	}
	return s.toGroup(ctx, id, m.from, parts)
}

// node describes the group as the server does. Every second number is hidden.
// It needs the lock.
func (g *group) node(me *contact) waBinary.Node {
	people := []waBinary.Node{{Tag: "participant", Attrs: waBinary.Attrs{"jid": me.lid.ToNonAD(), "phone_number": me.pn.ToNonAD()}}}
	for i := 0; i < len(g.members); i += 2 {
		attrs := waBinary.Attrs{"jid": g.members[i].lid}
		if i%4 == 0 {
			attrs["phone_number"] = g.members[i].pn
		}
		if i == 0 {
			attrs["type"] = "superadmin"
		}
		people = append(people, waBinary.Node{Tag: "participant", Attrs: attrs})
	}
	return waBinary.Node{Tag: "group", Attrs: waBinary.Attrs{"id": groupJID.User, "subject": g.name, "addressing_mode": "lid",
		"creation": time.Now().Unix(), "size": len(people)}, Content: people}
}

func crowdJID(i int) types.JID {
	return types.JID{User: fmt.Sprintf("12036399%010d", i), Server: types.GroupServer}
}

func crowdMember(n int) types.JID {
	return types.JID{User: fmt.Sprintf("30000%09d", n), Server: types.HiddenUserServer}
}

// AddCrowds makes so many groups of so many people.
func (s *Server) AddCrowds(count, people int) {
	s.lock.Lock()
	defer s.lock.Unlock()
	for i := range count {
		var members []waBinary.Node
		for k := range people {
			n := i*people + k
			members = append(members, waBinary.Node{Tag: "participant", Attrs: waBinary.Attrs{
				"jid":          crowdMember(n),
				"phone_number": types.JID{User: fmt.Sprintf("1555%07d", n), Server: types.DefaultUserServer}}})
		}
		s.crowds = append(s.crowds, waBinary.Node{Tag: "group", Attrs: waBinary.Attrs{"id": crowdJID(i).User,
			"subject": fmt.Sprintf("Crowd %d", i), "addressing_mode": "lid"}, Content: members})
	}
}

// aboutGroups answers who is in all groups, or in one.
func (s *Server) aboutGroups(id string, question *waBinary.Node) waBinary.Node {
	s.lock.Lock()
	defer s.lock.Unlock()
	if _, all := question.GetOptionalChildByTag("participating"); all {
		all := append(slices.Clone(s.crowds), s.townNodes()...)
		if s.group != nil {
			all = append(all, s.group.node(s.me))
		}
		return result(id, waBinary.Node{Tag: "groups", Content: all})
	}
	if answer := s.aboutTown(id, question); answer != nil {
		return *answer
	}
	if g := s.made(question.Attrs["to"]); g != nil {
		return result(id, g.node(s.me))
	}
	if s.group == nil || question.Attrs["to"] != groupJID {
		return waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"id": id, "type": "error", "from": question.Attrs["to"]},
			Content: []waBinary.Node{{Tag: "error", Attrs: waBinary.Attrs{"code": "404", "text": "item-not-found"}}}}
	}
	return result(id, s.group.node(s.me))
}

// ChangeGroup has the first member do something to the group, and everybody in
// it hears of that.
func (s *Server) ChangeGroup(what waBinary.Node) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	id := s.newID()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.group == nil {
		return errors.New("there is no group")
	}
	if name, ok := what.Attrs["subject"].(string); ok {
		s.group.name = name
	}
	first := s.group.members[0]
	node := waBinary.Node{Tag: "notification", Attrs: waBinary.Attrs{"from": groupJID, "type": "w:gp2", "id": id, "participant": first.lid,
		"participant_pn": first.pn, "notify": first.name, "t": time.Now().Unix()}, Content: []waBinary.Node{what}}
	s.deliver(ctx, node)
	return nil
}

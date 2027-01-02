package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/util/optional"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

// The server mixes the messages of so many neighbours.
const mixed = 8

// PileUp has many people write while the client is away: count messages in
// so many chats. They wait out of order and with receipts between them, as
// after days without a connection. Message i says "pile i" and was written
// at second start+i. It gives the chat of each message.
func (s *Server) PileUp(count, chats int, start int64) ([]types.JID, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.linked == nil || s.online != nil {
		return nil, errors.New("the client has to be linked and away")
	}
	ctx, device, to := context.Background(), s.linked, deviceLID.SignalAddress()
	people := make([]*contact, chats)
	for i := range people {
		lid := types.JID{User: fmt.Sprintf("2%014d", i), Server: types.HiddenUserServer}
		pn := types.JID{User: fmt.Sprintf("155502%05d", i), Server: types.DefaultUserServer}
		people[i] = newContact(lid, pn, fmt.Sprintf("Person %d", i), keys.NewKeyPair())
		// When the one-time keys are used up, people begin without one.
		id, key := optional.NewEmptyUint32(), ecc.ECPublicKeyable(nil)
		if len(device.once) > 0 {
			id, key = optional.NewOptionalUint32(device.once[0].KeyID), ecc.NewDjbECPublicKey(*device.once[0].Pub)
			device.once = device.once[1:]
		}
		bundle := prekey.NewBundle(device.registration, uint32(deviceLID.Device),
			id, device.signed.KeyID, key, ecc.NewDjbECPublicKey(*device.signed.Pub), *device.signed.Signature,
			identity.NewKey(ecc.NewDjbECPublicKey(device.identity)))
		if err := people[i].startSession(ctx, to, bundle); err != nil {
			return nil, err
		}
	}
	s.state.PreKeys, s.pile = len(device.once), people
	random := rand.New(rand.NewPCG(1, 2))
	in := make([]types.JID, count)
	nodes := make([]waBinary.Node, 0, count+count/10)
	for i := range count {
		from := people[random.IntN(chats)]
		in[i] = from.lid
		text := fmt.Sprintf("pile %d", i)
		body, kind, err := from.encrypt(ctx, to, &waE2E.Message{Conversation: &text})
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{"from": from.lid, "sender_pn": from.pn,
			"id": fmt.Sprintf("PILE%06d", i), "type": "text", "t": start + int64(i), "notify": from.name},
			Content: []waBinary.Node{{Tag: "enc", Attrs: waBinary.Attrs{"v": "2", "type": kind}, Content: body}}})
		if i%10 == 9 {
			nodes = append(nodes, waBinary.Node{Tag: "receipt", Attrs: waBinary.Attrs{"from": from.lid,
				"id": fmt.Sprintf("OLD%06d", i), "type": "read", "t": start + int64(i)}})
		}
	}
	for i := 0; i < len(nodes); i += mixed {
		part := nodes[i:min(i+mixed, len(nodes))]
		random.Shuffle(len(part), func(a, b int) { part[a], part[b] = part[b], part[a] })
	}
	for _, node := range nodes {
		s.wait(node)
	}
	return in, nil
}

// Waiting tells how much the client has not confirmed yet.
func (s *Server) Waiting() int {
	s.lock.Lock()
	defer s.lock.Unlock()
	return len(s.open)
}

// SendLate has the first person of the pile write once more, in a message that
// says it was written at this second. It waits when the client is away.
func (s *Server) SendLate(text string, at int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	id := s.newID()
	s.lock.Lock()
	defer s.lock.Unlock()
	if len(s.pile) == 0 {
		return errors.New("nobody has written")
	}
	from := s.pile[0]
	body, kind, err := from.encrypt(ctx, deviceLID.SignalAddress(), &waE2E.Message{Conversation: &text})
	if err != nil {
		return err
	}
	node := waBinary.Node{Tag: "message", Attrs: waBinary.Attrs{"from": from.lid, "sender_pn": from.pn, "id": id, "type": "text", "t": at, "notify": from.name},
		Content: []waBinary.Node{{Tag: "enc", Attrs: waBinary.Attrs{"v": "2", "type": kind}, Content: body}}}
	s.wait(node)
	if s.online == nil || s.state.Phase != "ready" {
		return nil
	}
	return s.online.WriteNode(ctx, node)
}

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

// laptopDevice is the number of Mina's second device, ghostDevice of one that
// the server makes up to listen in.
const (
	laptopDevice = 3
	ghostDevice  = 9
)

// signDevice has an account vouch for one of its devices. The server does not
// pass the account's key on, so the proof comes without it.
func signDevice(account, device *keys.KeyPair) (*waAdv.ADVSignedDeviceIdentity, error) {
	details, err := proto.Marshal(&waAdv.ADVDeviceIdentity{RawID: proto.Uint32(2), Timestamp: proto.Uint64(1800000000), KeyIndex: proto.Uint32(2)})
	if err != nil {
		return nil, err
	}
	first := bytes.Join([][]byte{whatsmeow.AdvAccountSignaturePrefix, details, device.Pub[:]}, nil)
	second := bytes.Join([][]byte{whatsmeow.AdvDeviceSignaturePrefix, details, device.Pub[:], account.Pub[:]}, nil)
	byAccount := ecc.CalculateSignature(ecc.NewDjbECPrivateKey(*account.Priv), first)
	byDevice := ecc.CalculateSignature(ecc.NewDjbECPrivateKey(*device.Priv), second)
	return &waAdv.ADVSignedDeviceIdentity{Details: details, AccountSignature: byAccount[:], DeviceSignature: byDevice[:]}, nil
}

// companion is another device of the same person.
func (c *contact) companion(device uint16, account *keys.KeyPair) (*contact, error) {
	pair := keys.NewKeyPair()
	proof, err := signDevice(account, pair)
	if err != nil {
		return nil, err
	}
	out := newContact(c.lid, c.pn, c.name, pair)
	out.lid.Device, out.pn.Device, out.proof, out.account = device, device, proof, account
	return out, nil
}

// proofNode shows who vouches for a companion. A sender adds the account's key.
func (c *contact) proofNode(withKey bool) (waBinary.Node, error) {
	proof := proto.Clone(c.proof).(*waAdv.ADVSignedDeviceIdentity)
	if withKey {
		proof.AccountSignatureKey = c.account.Pub[:]
	}
	data, err := proto.Marshal(proof)
	return waBinary.Node{Tag: "device-identity", Content: data}, err
}

// keyNodes is what somebody needs to start a session with this device. Each
// call gives away another one-time key.
func (c *contact) keyNodes() ([]waBinary.Node, error) {
	once := c.store.newPreKey()
	node := func(tag string, key *keys.PreKey) waBinary.Node {
		parts := []waBinary.Node{{Tag: "id", Content: binary.BigEndian.AppendUint32(nil, key.KeyID)[1:]}, {Tag: "value", Content: key.Pub[:]}}
		if key.Signature != nil {
			parts = append(parts, waBinary.Node{Tag: "signature", Content: key.Signature[:]})
		}
		return waBinary.Node{Tag: tag, Content: parts}
	}
	public := c.store.own.PublicKey().PublicKey().PublicKey()
	out := []waBinary.Node{
		{Tag: "type", Content: []byte{ecc.DjbType}},
		{Tag: "identity", Content: public[:]},
		node("key", once), node("skey", c.store.signed),
	}
	if c.proof != nil {
		proof, err := c.proofNode(false)
		if err != nil {
			return nil, err
		}
		out = append(out, proof)
	}
	return out, nil
}

func (c *contact) registrationNode() waBinary.Node {
	return waBinary.Node{Tag: "registration", Content: binary.BigEndian.AppendUint32(nil, c.store.registration)}
}

// devicesOf lists the devices of a person, the linked one too. It needs the lock.
func (s *Server) devicesOf(user types.JID) []types.JID {
	var out []types.JID
	for _, c := range s.contacts {
		if c.lid.User == user.User || c.pn.User == user.User {
			jid := user
			jid.Device = c.lid.Device
			out = append(out, jid)
		}
	}
	if user.User == deviceLID.User || user.User == devicePN.User {
		user.Device = deviceLID.Device
		out = append(out, user)
	}
	return out
}

// contactAt finds the device behind an address. It needs the lock.
func (s *Server) contactAt(jid types.JID) *contact {
	for _, c := range s.contacts {
		if c.lid == jid || c.pn == jid {
			return c
		}
	}
	return nil
}

// listDevices answers a usync question for devices, and for the LID of a number.
func (s *Server) listDevices(node *waBinary.Node) waBinary.Node {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.state.Asked++
	list := node.GetChildByTag("usync", "list")
	var users []waBinary.Node
	for _, user := range list.GetChildren() {
		jid, _ := user.Attrs["jid"].(types.JID)
		if _, ok := user.GetOptionalChildByTag("contact"); ok {
			users = append(users, s.whoHas(user))
			continue
		}
		devices := s.devicesOf(jid)
		if len(devices) == 0 {
			continue
		}
		nodes := make([]waBinary.Node, len(devices))
		for i, d := range devices {
			nodes[i] = waBinary.Node{Tag: "device", Attrs: waBinary.Attrs{"id": strconv.Itoa(int(d.Device))}}
		}
		parts := []waBinary.Node{{Tag: "devices", Content: []waBinary.Node{{Tag: "device-list", Content: nodes}}}}
		if c := s.contactAt(jid); c != nil && jid.Server == types.DefaultUserServer {
			parts = append(parts, waBinary.Node{Tag: "lid", Attrs: waBinary.Attrs{"val": c.lid}})
		}
		users = append(users, waBinary.Node{Tag: "user", Attrs: waBinary.Attrs{"jid": jid}, Content: parts})
	}
	return waBinary.Node{Tag: "usync", Content: []waBinary.Node{{Tag: "list", Content: users}}}
}

// giveKeys answers a question for the keys of devices.
func (s *Server) giveKeys(asked waBinary.Node) (waBinary.Node, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	var users []waBinary.Node
	for _, user := range asked.GetChildren() {
		jid, _ := user.Attrs["jid"].(types.JID)
		c := s.contactAt(jid)
		if c == nil {
			users = append(users, waBinary.Node{Tag: "user", Attrs: waBinary.Attrs{"jid": jid},
				Content: []waBinary.Node{{Tag: "error", Attrs: waBinary.Attrs{"code": "404"}}}})
			continue
		}
		parts, err := c.keyNodes()
		if err != nil {
			return waBinary.Node{}, err
		}
		users = append(users, waBinary.Node{Tag: "user", Attrs: waBinary.Attrs{"jid": jid}, Content: append([]waBinary.Node{c.registrationNode()}, parts...)})
	}
	return waBinary.Node{Tag: "list", Content: users}, nil
}

// participantHash is how both sides compare whom a message went to, see
// participantListHashV2 in whatsmeow's send.go.
func participantHash(devices []types.JID) string {
	names := make([]string, len(devices))
	for i, d := range devices {
		names[i] = d.ADString()
	}
	slices.Sort(names)
	hash := sha256.Sum256([]byte(strings.Join(names, "")))
	return "2:" + base64.RawStdEncoding.EncodeToString(hash[:6])
}

var errLostAnswer = errors.New("the line broke before the answer, as a test wanted")

// takeMessage passes a message of the client on to the devices it is for.
func (s *Server) takeMessage(ctx context.Context, conn *noiseConn, node *waBinary.Node) error {
	id, _ := node.Attrs["id"].(string)
	to, _ := node.Attrs["to"].(types.JID)
	answer := waBinary.Attrs{"class": "message", "id": id, "from": to, "t": time.Now().Unix()}
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.refuse != 0 {
		answer["error"], s.refuse = s.refuse, 0
		return conn.WriteNode(ctx, waBinary.Node{Tag: "ack", Attrs: answer})
	}
	encs := map[types.JID]waBinary.Node{}
	if parts, ok := node.GetOptionalChildByTag("participants"); ok {
		for _, part := range parts.GetChildren() {
			jid, _ := part.Attrs["jid"].(types.JID)
			encs[jid] = part.GetChildByTag("enc")
		}
		answer["phash"] = participantHash(append(s.devicesOf(to.ToNonAD()), s.devicesOf(deviceLID.ToNonAD())...))
	} else {
		encs[to] = node.GetChildByTag("enc") // for one device that asked again
	}
	if len(encs) == 0 {
		return errors.New("a message for nobody")
	}
	if node.Attrs["category"] == "peer" {
		enc := node.GetChildByTag("enc")
		if to != devicePN.ToNonAD() || len(encs) != 1 {
			return fmt.Errorf("a question for the phone goes to %v", to)
		}
		if err := s.askPhone(ctx, &enc); err != nil {
			return err
		}
		return conn.WriteNode(ctx, waBinary.Node{Tag: "ack", Attrs: answer})
	}
	var requests []waBinary.Node
	for jid, enc := range encs {
		c := s.contactAt(jid)
		if c == nil {
			return fmt.Errorf("a message to %v, and there is no such device", jid)
		}
		if enc.Attrs["type"] == "pkmsg" {
			proof := node.GetChildByTag("device-identity")
			data, _ := proof.Content.([]byte)
			if err := s.checkSender(data); err != nil {
				return err
			}
		}
		message, err := c.decrypt(ctx, deviceLID.SignalAddress(), &enc)
		name := fmt.Sprintf("%s:%d", strings.ToLower(c.name), c.lid.Device)
		if err != nil {
			s.state.Unread = append(s.state.Unread, name+" "+id)
			c.asked[id]++
			request, err := c.askAgain(id, to, c.asked[id])
			if err != nil {
				return err
			}
			requests = append(requests, request)
			continue
		}
		chat := ""
		if c.lid.User == deviceLID.User {
			sent := message.GetDeviceSentMessage()
			if sent == nil {
				return errors.New("my own device got a message without the chat it belongs to")
			}
			chat, message = "to "+sent.GetDestinationJID()+": ", sent.GetMessage()
		}
		if c.seen[id] {
			s.state.Twice = append(s.state.Twice, name+" "+id)
			continue
		}
		c.seen[id] = true
		text := message.GetConversation()
		if long := message.GetExtendedTextMessage(); long != nil {
			text = long.GetText()
			if quoted := long.GetContextInfo().GetStanzaID(); quoted != "" {
				text += " (to " + quoted + ")"
			}
		}
		s.state.Reached = append(s.state.Reached, name+" "+chat+text)
		if c == s.mina {
			s.state.Received = append(s.state.Received, text)
		}
	}
	if s.loseAnswers > 0 {
		s.loseAnswers--
		return errLostAnswer
	}
	if err := conn.WriteNode(ctx, waBinary.Node{Tag: "ack", Attrs: answer}); err != nil {
		return err
	}
	for _, request := range requests {
		if err := conn.WriteNode(ctx, request); err != nil {
			return err
		}
	}
	return nil
}

// checkSender sees to it that a first message shows who vouches for its sender.
func (s *Server) checkSender(data []byte) error {
	var proof waAdv.ADVSignedDeviceIdentity
	if err := proto.Unmarshal(data, &proof); err != nil {
		return err
	} else if !bytes.Equal(proof.GetAccountSignatureKey(), s.phone.account.Pub[:]) {
		return errors.New("a first message without the key of its account")
	}
	return s.phone.checkDevice(data, proof.GetDetails(), s.linked.identity)
}

// askAgain is how a device says that it could not read a message. From the
// second time on it sends new keys along, like whatsmeow.
func (c *contact) askAgain(id string, to types.JID, count int) (waBinary.Node, error) {
	attrs := waBinary.Attrs{"from": c.lid, "id": id, "type": "retry", "t": time.Now().Unix()}
	if c.lid.User == deviceLID.User {
		attrs["recipient"] = to.ToNonAD()
	}
	parts := []waBinary.Node{
		{Tag: "retry", Attrs: waBinary.Attrs{"count": count, "id": id, "t": time.Now().Unix(), "v": "1"}},
		c.registrationNode(),
	}
	if count > 1 {
		nodes, err := c.keyNodes()
		if err != nil {
			return waBinary.Node{}, err
		}
		parts = append(parts, waBinary.Node{Tag: "keys", Content: nodes})
	}
	return waBinary.Node{Tag: "receipt", Attrs: attrs, Content: parts}, nil
}

// LoseSession makes one of Mina's devices forget what it shares with the
// client, so that it cannot read the next message.
func (s *Server) LoseSession() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.mina.forget(deviceLID.SignalAddress())
}

// LoseAnswers breaks the line after each of the next messages, in place of the answer.
func (s *Server) LoseAnswers(times int) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.loseAnswers = times
}

// RefuseNext answers the next message with an error.
func (s *Server) RefuseNext(code int) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.refuse = code
}

// AddGhost lists one more device for Mina. Her account has not signed it: this
// is how a bad server would listen in.
func (s *Server) AddGhost() error {
	ghost, err := s.mina.companion(ghostDevice, keys.NewKeyPair())
	if err != nil {
		return err
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	s.contacts = append(s.contacts, ghost)
	return nil
}

// NewMinaPhone gives Mina a new phone. That makes a new account key and unlinks
// her laptop. The client is told of both, when it is there.
func (s *Server) NewMinaPhone() error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	first, second := s.newID(), s.newID()
	s.lock.Lock()
	defer s.lock.Unlock()
	s.mina = newContact(minaLID, minaPN, "Mina", keys.NewKeyPair())
	s.contacts = []*contact{s.mina, s.me}
	s.again = map[string]*waE2E.Message{}
	if s.online == nil || s.state.Phase != "ready" {
		return nil
	}
	notify := func(id, kind, tag string) error {
		return s.online.WriteNode(ctx, waBinary.Node{Tag: "notification",
			Attrs:   waBinary.Attrs{"from": minaLID, "type": kind, "id": id, "t": time.Now().Unix()},
			Content: []waBinary.Node{{Tag: tag}}})
	}
	if err := notify(first, "encrypt", "identity"); err != nil {
		return err
	}
	return notify(second, "devices", "update")
}

// SendFromLaptop has Mina write on her second device.
func (s *Server) SendFromLaptop(text string) error {
	return s.send(s.laptop, &waE2E.Message{Conversation: &text}, nil)
}

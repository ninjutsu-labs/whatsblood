package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/util/optional"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

// Made-up people. The numbers are from the range kept free for fiction.
var (
	devicePN  = types.JID{User: "15550100001", Device: 5, Server: types.DefaultUserServer}
	deviceLID = types.JID{User: "100000000000001", Device: 5, Server: types.HiddenUserServer}
	minaPN    = types.JID{User: "15550100002", Server: types.DefaultUserServer}
	minaLID   = types.JID{User: "100000000000002", Server: types.HiddenUserServer}
)

const (
	qrRefs        = 6
	stepTimeout   = 20 * time.Second
	maxUploadKeys = 1000
)

// Fault makes the server misbehave in one way, to see that a client notices.
type Fault string

// The faults.
const (
	NoFault         Fault = ""
	WrongRoot       Fault = "wrong-root"       // the certificate is signed by another root key
	ChangedMessage  Fault = "changed-message"  // one bit of each message is flipped
	RepeatedMessage Fault = "repeated-message" // each message is sent twice, under two ids
)

// Options for NewServer.
type Options struct {
	Port  int   // 0 picks a free one
	Root  *Root // nil makes a new one
	Fault Fault
	Log   *slog.Logger
}

// State is what the server knows about the client.
type State struct {
	Phase      string   `json:"phase"` // waiting, qr, scanned, linked, ready or closed
	PreKeys    int      `json:"prekeys"`
	Sent       []string `json:"sent"`        // ids of the messages sent
	Delivered  []string `json:"delivered"`   // ids the client confirmed
	Retried    []string `json:"retried"`     // ids the client could not read and asked for again
	Received   []string `json:"received"`    // texts the client wrote to the contact
	Reached    []string `json:"reached"`     // each device and what it read
	Unread     []string `json:"unread"`      // each device and the id it could not read
	Twice      []string `json:"twice"`       // each device and the id that came again
	Asked      int      `json:"asked"`       // questions for the devices of somebody
	Parts      []string `json:"parts"`       // ids of the parts of the history that the client has taken note of
	Fetched    int      `json:"fetched"`     // downloads of files
	Resumed    int      `json:"resumed"`     // those among them that went on in the middle
	Kinds      []string `json:"kinds"`       // each kind of thing that the client has ever said, once
	GroupsTold int      `json:"groups_told"` // answers about who is in a group
	KeysAsked  []string `json:"keys_asked"`  // keys that the phone was asked for
	StateAsked int      `json:"state_asked"` // questions for the state of the chats
	Dials      int      `json:"dials"`       // connections of any kind, also those that said nothing
	LastError  string   `json:"last_error"`
}

// Server plays WhatsApp's server, one phone and one contact.
type Server struct {
	opts     Options
	root     *Root
	static   *keys.KeyPair
	chain    []byte
	phone    *phone
	mina     *contact
	laptop   *contact // Mina's second device
	me       *contact // the phone as a sender of messages
	byNumber bool
	answers  []waBinary.Node // to the next scans
	codes    int             // for the next client, 0 for as many as the real server gives
	listen   net.Listener
	http     *http.Server
	ctx      context.Context // ends when the server closes
	stop     context.CancelFunc
	busy     sync.WaitGroup

	lock    sync.Mutex
	state   State
	pairing *pairing // the client that shows a QR code now
	linked  *linkedDevice
	online  *noiseConn
	orders  orders
	pile    []*contact      // who has written in PileUp
	waiting []waBinary.Node // what the client has not confirmed, the oldest first
	open    map[string]bool // the ids in waiting that are still to be confirmed
	lastID  int

	contacts    []*contact              // all devices but the linked one
	mute        bool                    // no answer to a client that wants to unlink itself
	files       map[string]*stored      // by path
	kept        []*upload               // files of messages, on the phone
	announced   map[string]*historyFile // by the id of the message
	troubles    []Trouble               // for the next downloads
	refuse      int                     // the error for the next message
	loseAnswers int
	signer      *Root
	clock       time.Duration    // how far our clock is ahead
	noLogin     []waBinary.Attrs // what the next logins are told; without attributes the line just ends
	group       *group
	crowds      []waBinary.Node           // more groups, in which nothing ever happens
	again       map[string]*waE2E.Message // what Mina's new phone sends once more, by id

	stateKeys     []*stateKey
	chatState     map[string]*collection
	stateTroubles []StateTrouble // for the next answers
}

type scan struct {
	qr   *qrData
	done chan error
}

type pairing struct {
	scans chan scan
	says  chan waBinary.Node
}

// linkedDevice is the device the phone has allowed, and its public keys.
type linkedDevice struct {
	noise, identity [32]byte
	registration    uint32
	signed          *keys.PreKey
	once            []*keys.PreKey
}

// NewServer starts listening on 127.0.0.1.
func NewServer(opts Options) (*Server, error) {
	if !slices.Contains([]Fault{NoFault, WrongRoot, ChangedMessage, RepeatedMessage}, opts.Fault) {
		return nil, fmt.Errorf("unknown fault %q", opts.Fault)
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.DiscardHandler)
	}
	if opts.Root == nil {
		opts.Root = NewRoot()
	}
	s := &Server{
		opts: opts, root: opts.Root, static: keys.NewKeyPair(),
		phone: &phone{account: keys.NewKeyPair()}, state: State{Phase: "waiting"},
	}
	minaPair := keys.NewKeyPair()
	s.mina = newContact(minaLID, minaPN, "Mina", minaPair)
	// The phone's identity key is the one of the account.
	s.me = newContact(deviceLID.ToNonAD(), devicePN.ToNonAD(), "Me", s.phone.account)
	var err error
	if s.laptop, err = s.mina.companion(laptopDevice, minaPair); err != nil {
		return nil, err
	}
	s.contacts = []*contact{s.mina, s.laptop, s.me}
	s.ctx, s.stop = context.WithCancel(context.Background())
	signer := s.root
	if opts.Fault == WrongRoot {
		signer = NewRoot()
	}
	s.signer = signer
	if err = s.SetClock(0); err != nil {
		return nil, err
	}
	if s.listen, err = listenLocal(opts.Port); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ws/chat", s.serveChat)
	mux.HandleFunc("GET /v/file/", s.serveFile)
	s.http = &http.Server{Handler: mux, ReadHeaderTimeout: stepTimeout, ConnState: func(_ net.Conn, now http.ConnState) {
		if now == http.StateNew {
			s.update(func(st *State) { st.Dials++ })
		}
	}}
	go func() { _ = s.http.Serve(s.listen) }()
	return s, nil
}

func listenLocal(port int) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

// Close stops listening, drops the clients and waits until they are gone.
func (s *Server) Close() {
	_ = s.http.Close()
	s.lock.Lock()
	s.stop()
	s.lock.Unlock()
	s.busy.Wait()
}

// URL is the address a client connects to.
func (s *Server) URL() string { return "ws://" + s.listen.Addr().String() + "/ws/chat" }

// RootKey is the root key a client must trust.
func (s *Server) RootKey() [32]byte { return s.root.Public() }

// State returns a copy of the current state.
func (s *Server) State() State {
	s.lock.Lock()
	defer s.lock.Unlock()
	out := s.state
	out.Sent, out.Delivered, out.Retried = slices.Clone(out.Sent), slices.Clone(out.Delivered), slices.Clone(out.Retried)
	out.Received, out.Reached = slices.Clone(out.Received), slices.Clone(out.Reached)
	out.Unread, out.Twice = slices.Clone(out.Unread), slices.Clone(out.Twice)
	out.Parts, out.Kinds = slices.Clone(out.Parts), slices.Clone(out.Kinds)
	return out
}

func (s *Server) update(change func(*State)) {
	s.lock.Lock()
	defer s.lock.Unlock()
	change(&s.state)
}

func (s *Server) setPhase(phase string) {
	s.opts.Log.Info("phase", "phase", phase)
	s.update(func(st *State) { st.Phase = phase })
}

func (s *Server) newID() string {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.lastID++
	return fmt.Sprintf("FAKE%06d", s.lastID)
}

func (s *Server) serveChat(w http.ResponseWriter, r *http.Request) {
	s.lock.Lock()
	if s.ctx.Err() != nil {
		s.lock.Unlock()
		return
	}
	s.busy.Add(1)
	s.lock.Unlock()
	defer s.busy.Done()
	// Clients say they come from web.whatsapp.com. A web page in a browser cannot say that.
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{"web.whatsapp.com"}})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(socket.FrameMaxSize)
	err = s.talk(s.ctx, ws)
	s.opts.Log.Info("client gone", "reason", err)
	s.update(func(st *State) {
		if err != nil && websocket.CloseStatus(err) == -1 {
			st.LastError = err.Error()
		}
	})
}

func (s *Server) talk(ctx context.Context, ws *websocket.Conn) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	step, stop := context.WithTimeout(ctx, stepTimeout)
	defer stop()
	s.lock.Lock()
	chain := s.chain
	s.lock.Unlock()
	conn, payload, noise, err := acceptNoise(step, &frames{ws: ws}, s.static, chain)
	if err != nil {
		return err
	}
	if payload.GetDevicePairingData() != nil {
		return s.pair(ctx, conn, payload.GetDevicePairingData(), noise)
	}
	return s.login(ctx, conn, payload, noise)
}

// --- linking ---

func checkRegistration(data *waWa6.ClientPayload_DevicePairingRegistrationData) (*linkedDevice, error) {
	if len(data.GetERegid()) != 4 || !slices.Equal(data.GetEKeytype(), []byte{ecc.DjbType}) ||
		len(data.GetEIdent()) != 32 || len(data.GetESkeyID()) != 3 || len(data.GetESkeyVal()) != 32 ||
		len(data.GetESkeySig()) != 64 || len(data.GetBuildHash()) != 16 {
		return nil, errors.New("the registration has a field of the wrong size")
	}
	d := &linkedDevice{identity: [32]byte(data.GetEIdent()), registration: binary.BigEndian.Uint32(data.GetERegid())}
	var err error
	d.signed, err = d.checkSigned(data.GetESkeyID(), data.GetESkeyVal(), data.GetESkeySig())
	return d, err
}

func (d *linkedDevice) checkSigned(id, pub, signature []byte) (*keys.PreKey, error) {
	if len(id) != 3 || len(pub) != 32 || len(signature) != 64 {
		return nil, errors.New("the signed prekey has a field of the wrong size")
	}
	message := append([]byte{ecc.DjbType}, pub...)
	if !ecc.VerifySignature(ecc.NewDjbECPublicKey(d.identity), message, [64]byte(signature)) {
		return nil, errors.New("the signature of the signed prekey is wrong")
	}
	sig := [64]byte(signature)
	key := [32]byte(pub)
	return &keys.PreKey{KeyPair: keys.KeyPair{Pub: &key}, KeyID: threeBytes(id), Signature: &sig}, nil
}

func threeBytes(b []byte) uint32 { return uint32(b[0])<<16 | uint32(b[1])<<8 | uint32(b[2]) }

func (s *Server) pair(ctx context.Context, conn *noiseConn, data *waWa6.ClientPayload_DevicePairingRegistrationData, noise [32]byte) error {
	device, err := checkRegistration(data)
	if err != nil {
		return err
	}
	device.noise = noise

	me := &pairing{scans: make(chan scan), says: make(chan waBinary.Node)}
	count := s.codeCount()
	refs := make([]string, count)
	children := make([]waBinary.Node, count)
	for i := range refs {
		refs[i] = fmt.Sprintf("2@fake-%s-%x", s.newID(), *keys.NewKeyPair().Pub)
		children[i] = waBinary.Node{Tag: "ref", Content: []byte(refs[i])}
	}
	askID := s.newID()
	err = conn.WriteNode(ctx, waBinary.Node{
		Tag:     "iq",
		Attrs:   waBinary.Attrs{"from": types.ServerJID, "type": "set", "id": askID, "xmlns": "md"},
		Content: []waBinary.Node{{Tag: "pair-device", Content: children}},
	})
	if err != nil {
		return err
	}

	// One goroutine reads, so that a scan can arrive while we wait for nodes.
	nodes, broken := make(chan *waBinary.Node), make(chan error, 1)
	go func() {
		for {
			node, err := conn.ReadNode(ctx)
			if err != nil {
				broken <- err
				return
			}
			select {
			case nodes <- node:
			case <-ctx.Done():
				return
			}
		}
	}()

	var waiting *scan // the scan being answered
	var signID string
	var details []byte
	finish := func(err error) error {
		s.lock.Lock()
		if s.pairing == me {
			s.pairing = nil
			if err != nil {
				s.state.Phase = "waiting"
			}
		}
		s.lock.Unlock()
		if waiting != nil {
			waiting.done <- err
		}
		return err
	}
	var timeout <-chan time.Time
	for {
		select {
		case err = <-broken:
			return finish(fmt.Errorf("while linking: %w", err))
		case <-timeout:
			return finish(errors.New("the client did not answer pair-success"))
		case node := <-me.says:
			if err = conn.WriteNode(ctx, node); err != nil {
				return finish(err)
			}
		case request := <-me.scans:
			if waiting != nil {
				request.done <- errors.New("this QR code was already scanned")
				continue
			}
			if !slices.Contains(refs, request.qr.ref) {
				request.done <- errors.New("this QR code is not valid any more")
				continue
			} else if request.qr.noise != noise || request.qr.identity != device.identity {
				request.done <- errors.New("the QR code holds other keys than the client that shows it")
				continue
			}
			if node, other := s.otherAnswer(); other {
				request.done <- nil
				if err = conn.WriteNode(ctx, node); err != nil {
					return finish(err)
				}
				continue
			}
			var signed []byte
			if signed, details, err = s.phone.sign(request.qr, time.Now()); err != nil {
				return finish(err)
			}
			waiting, signID = &request, s.newID()
			timeout = time.After(stepTimeout)
			s.setPhase("scanned")
			if err = conn.WriteNode(ctx, pairSuccess(signID, signed)); err != nil {
				return finish(err)
			}
		case node := <-nodes:
			id, _ := node.Attrs["id"].(string)
			kind, _ := node.Attrs["type"].(string)
			switch {
			case node.Tag == "iq" && id == askID && kind == "result":
				s.lock.Lock()
				s.pairing = me
				s.lock.Unlock()
				s.setPhase("qr")
			case node.Tag == "iq" && id == signID && signID != "":
				if kind != "result" {
					return finish(fmt.Errorf("the client refused to link: %s", node.String()))
				}
				answer := node.GetChildByTag("pair-device-sign", "device-identity")
				encoded, _ := answer.Content.([]byte)
				if err = s.phone.checkDevice(encoded, details, device.identity); err != nil {
					return finish(err)
				}
				s.lock.Lock()
				s.linked = device
				s.lock.Unlock()
				s.setPhase("linked")
				err = conn.WriteNode(ctx, waBinary.Node{Tag: "stream:error", Attrs: waBinary.Attrs{"code": "515"}})
				_ = finish(nil)
				if err != nil {
					return err
				}
				// The client hangs up and logs in on a new connection. Keep
				// reading until then, or its goodbye gets no answer.
				hangup := time.After(stepTimeout)
				for {
					select {
					case <-nodes:
					case <-broken:
						return nil
					case <-hangup:
						return nil
					}
				}
			default:
				if err = s.answerPing(ctx, conn, node); err != nil {
					return finish(err)
				}
			}
		}
	}
}

func pairSuccess(id string, signed []byte) waBinary.Node {
	return waBinary.Node{
		Tag: "iq",
		Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "set", "id": id, "xmlns": "md",
			"t": time.Now().Unix()},
		Content: []waBinary.Node{{Tag: "pair-success", Content: []waBinary.Node{
			{Tag: "device-identity", Content: signed},
			{Tag: "biz", Attrs: waBinary.Attrs{"name": ""}},
			{Tag: "device", Attrs: waBinary.Attrs{"jid": devicePN, "lid": deviceLID}},
			{Tag: "platform", Attrs: waBinary.Attrs{"name": "android"}},
		}}},
	}
}

// Scan plays the phone's camera: it reads a QR text and links the client that
// shows it. It returns when the client has confirmed, or with the reason why
// not.
func (s *Server) Scan(text string) error {
	qr, err := parseQR(text)
	if err != nil {
		return err
	}
	s.lock.Lock()
	target, linked := s.pairing, s.linked != nil
	s.lock.Unlock()
	if target == nil {
		if linked {
			return errors.New("a client is linked already")
		}
		return errors.New("no client is waiting to be linked")
	}
	request := scan{qr: qr, done: make(chan error, 1)}
	select {
	case target.scans <- request:
		return <-request.done
	case <-time.After(stepTimeout):
		return errors.New("the client went away")
	}
}

// AnswerScans says what the client hears about the next scans, one for each,
// instead of being linked.
func (s *Server) AnswerScans(nodes ...waBinary.Node) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.answers = append(s.answers, nodes...)
}

// GiveCodes says how many codes a client gets from now on. The fewer, the
// sooner their time is over.
func (s *Server) GiveCodes(n int) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.codes = n
}

func (s *Server) codeCount() int {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.codes == 0 {
		return qrRefs
	}
	return s.codes
}

func (s *Server) otherAnswer() (waBinary.Node, bool) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if len(s.answers) == 0 {
		return waBinary.Node{}, false
	}
	node := s.answers[0]
	s.answers = s.answers[1:]
	return node, true
}

// SayWhileLinking sends this to the client that shows its QR codes.
func (s *Server) SayWhileLinking(node waBinary.Node) error {
	s.lock.Lock()
	target := s.pairing
	s.lock.Unlock()
	if target == nil {
		return errors.New("no client is waiting to be linked")
	}
	select {
	case target.says <- node:
		return nil
	case <-time.After(stepTimeout):
		return errors.New("the client went away")
	}
}

// --- logged in ---

// SetClock makes the server's clock run ahead, or behind when it is negative:
// its time at the login and the days of its certificate.
func (s *Server) SetClock(ahead time.Duration) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.clock = ahead
	var err error
	s.chain, err = s.signer.Chain(*s.static.Pub, time.Now().Add(ahead))
	return err
}

// Silence is an answer for RefuseLogins: the line ends without a word.
var Silence = waBinary.Attrs{"silence": "1"}

// RefuseLogins gives each of the next logins one of these answers: the
// attributes of a failure, none to let the client in and end the line, or
// Silence.
func (s *Server) RefuseLogins(answers ...waBinary.Attrs) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.noLogin = append(s.noLogin, answers...)
}

func sayNo(ctx context.Context, conn *noiseConn, answer waBinary.Attrs, clock time.Duration) error {
	if answer["silence"] != nil {
		return errors.New("login without an answer, as the test wants it")
	}
	n := waBinary.Node{Tag: "failure", Attrs: answer}
	if len(answer) == 0 {
		n = waBinary.Node{Tag: "success", Attrs: waBinary.Attrs{"t": time.Now().Add(clock).Unix(), "lid": deviceLID}}
	}
	if err := conn.WriteNode(ctx, n); err != nil {
		return err
	}
	if len(answer) > 0 {
		wait, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, _ = conn.ReadNode(wait)
	}
	return errors.New("login refused, as the test wants it")
}

func (s *Server) login(ctx context.Context, conn *noiseConn, payload *waWa6.ClientPayload, noise [32]byte) error {
	s.lock.Lock()
	device := s.linked
	s.lock.Unlock()
	if device == nil || device.noise != noise ||
		strconv.FormatUint(payload.GetUsername(), 10) != devicePN.User || payload.GetDevice() != uint32(devicePN.Device) {
		_ = conn.WriteNode(ctx, waBinary.Node{Tag: "failure", Attrs: waBinary.Attrs{"reason": "401"}})
		// Let the client hang up: whatsmeow forgets what it has not handled yet when the line goes dead.
		wait, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_, _ = conn.ReadNode(wait)
		return errors.New("login refused: this is not the linked device")
	}
	s.lock.Lock()
	var no []waBinary.Attrs
	if len(s.noLogin) > 0 {
		no, s.noLogin = s.noLogin[:1], s.noLogin[1:]
	}
	clock := s.clock
	if no == nil {
		s.online = conn
	}
	s.lock.Unlock()
	if no != nil {
		return sayNo(ctx, conn, no[0], clock)
	}
	defer func() {
		s.lock.Lock()
		mine := s.online == conn
		if mine {
			s.online = nil
			s.state.Phase = "closed"
		}
		s.lock.Unlock()
	}()
	err := conn.WriteNode(ctx, waBinary.Node{Tag: "success", Attrs: waBinary.Attrs{
		"t": time.Now().Add(clock).Unix(), "lid": deviceLID, "location": "fake"}})
	if err != nil {
		return err
	}
	for {
		node, err := conn.ReadNode(ctx)
		if err != nil {
			return err
		}
		s.opts.Log.Debug("from client", "node", node.String())
		if err = s.handle(ctx, conn, device, node); err != nil {
			return err
		}
	}
}

func (s *Server) handle(ctx context.Context, conn *noiseConn, device *linkedDevice, node *waBinary.Node) error {
	id, _ := node.Attrs["id"].(string)
	kind, _ := node.Attrs["type"].(string)
	s.note(node)
	switch node.Tag {
	case "iq":
		space, _ := node.Attrs["xmlns"].(string)
		switch {
		case space == "usync":
			return conn.WriteNode(ctx, result(id, s.listDevices(node)))
		case space == "encrypt" && kind == "get" && node.GetChildByTag("key").Tag == "key":
			list, err := s.giveKeys(node.GetChildByTag("key"))
			if err != nil {
				return err
			}
			return conn.WriteNode(ctx, result(id, list))
		case space == "encrypt" && kind == "get":
			return conn.WriteNode(ctx, result(id, waBinary.Node{Tag: "count", Attrs: waBinary.Attrs{"value": s.State().PreKeys}}))
		case space == "encrypt" && kind == "set":
			if err := s.takePreKeys(device, node); err != nil {
				return err
			}
			return conn.WriteNode(ctx, result(id))
		case space == "passive":
			if err := conn.WriteNode(ctx, result(id)); err != nil {
				return err
			}
			return s.startSending(ctx, conn)
		case space == "w:m" && kind == "set":
			return conn.WriteNode(ctx, result(id, s.mediaHosts()))
		case space == "w:g2" && kind == "get":
			if err := conn.WriteNode(ctx, s.aboutGroups(id, node)); err != nil {
				return err
			}
			s.update(func(st *State) { st.GroupsTold++ })
		case space == "w:g2" && kind == "set":
			if answer := s.order(id, node); answer != nil {
				return conn.WriteNode(ctx, *answer)
			}
		case space == "w:sync:app:state" && kind == "set":
			return s.answerState(ctx, conn, id, node)
		case space == "md" && kind == "set":
			return s.logOut(ctx, conn, node)
		default:
			return s.answerPing(ctx, conn, node)
		}
	case "message":
		return s.takeMessage(ctx, conn, node)
	case "receipt":
		if kind == "server-error" {
			again := s.uploadAgain
			if node.Attrs["category"] != "peer" {
				again = func(id string, node *waBinary.Node) error { return s.uploadFile(ctx, id, node) }
			}
			if err := again(id, node); err != nil {
				return err
			}
		}
		if kind != "hist_sync" {
			s.confirmed(id)
		}
		s.update(func(st *State) {
			switch kind {
			case "retry":
				st.Retried = append(st.Retried, id)
			case "hist_sync":
				st.Parts = append(st.Parts, id)
			case "server-error":
			default:
				st.Delivered = append(st.Delivered, id)
			}
		})
		if err := conn.WriteNode(ctx, waBinary.Node{Tag: "ack", Attrs: waBinary.Attrs{
			"class": "receipt", "id": id, "from": node.Attrs["to"]}}); err != nil || kind != "retry" {
			return err
		}
		return s.writeAgain(ctx, node)
	}
	if node.Tag == "ack" {
		s.confirmed(id)
	}
	return nil // presence and the like need no answer
}

// note remembers what kind of thing the client says.
func (s *Server) note(node *waBinary.Node) {
	what := node.Tag
	for _, name := range []string{"type", "xmlns"} {
		if value, ok := node.Attrs[name].(string); ok {
			what += " " + value
		}
	}
	s.update(func(st *State) {
		if !slices.Contains(st.Kinds, what) {
			st.Kinds = append(st.Kinds, what)
		}
	})
}

// confirmed notes that the client has a message. A client confirms with a
// receipt or, when it has none to give, with an ack.
func (s *Server) confirmed(id string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	delete(s.open, id)
}

// wait keeps a node until the client confirms it. The caller holds the lock.
func (s *Server) wait(node waBinary.Node) {
	if s.open == nil {
		s.open = make(map[string]bool)
	}
	s.open[node.Attrs["id"].(string)] = true
	s.waiting = append(s.waiting, node)
}

// deliver sends a node now or, when nobody is there, at the next login. A
// line that breaks at this moment is no error: the node waits like any other.
// The caller holds the lock.
func (s *Server) deliver(ctx context.Context, node waBinary.Node) {
	s.wait(node)
	if s.online != nil && s.state.Phase == "ready" {
		_ = s.online.WriteNode(ctx, node)
	}
}

// inFlight is how many nodes are sent before the client has confirmed some.
const inFlight = 5000

// startSending sends what has come in while the client was away, or what it
// did not confirm the last time. Meanwhile the client is heard.
func (s *Server) startSending(ctx context.Context, conn *noiseConn) error {
	s.lock.Lock()
	s.waiting = slices.DeleteFunc(s.waiting, func(n waBinary.Node) bool { return !s.open[n.Attrs["id"].(string)] })
	nodes := make([]waBinary.Node, 0, len(s.waiting)+2)
	count := strconv.Itoa(len(s.waiting))
	nodes = append(nodes, ib("offline_preview", count))
	for i, node := range s.waiting {
		node.Attrs = maps.Clone(node.Attrs)
		node.Attrs["offline"] = strconv.Itoa(i)
		nodes = append(nodes, node)
	}
	nodes = append(nodes, ib("offline", count))
	s.state.Phase = "ready"
	s.lock.Unlock()
	s.busy.Go(func() {
		for i, node := range nodes {
			// Whoever answers the client needs the same line. With everything in it at once,
			// both sides would write and nobody would read.
			for ctx.Err() == nil && s.Waiting()-(len(nodes)-i) > inFlight {
				time.Sleep(time.Millisecond)
			}
			if conn.WriteNode(ctx, node) != nil {
				return // the reader sees the broken line too
			}
		}
	})
	return nil
}

func ib(tag, count string) waBinary.Node {
	return waBinary.Node{Tag: "ib", Attrs: waBinary.Attrs{"from": types.ServerJID},
		Content: []waBinary.Node{{Tag: tag, Attrs: waBinary.Attrs{"count": count}}}}
}

// logOut ends the link because the client asks for it.
func (s *Server) logOut(ctx context.Context, conn *noiseConn, node *waBinary.Node) error {
	id, _ := node.Attrs["id"].(string)
	child := node.GetChildByTag("remove-companion-device")
	if jid, _ := child.Attrs["jid"].(types.JID); jid != devicePN {
		return fmt.Errorf("the client wants to unlink %v", child.Attrs["jid"])
	}
	s.lock.Lock()
	mute := s.mute
	if !mute {
		s.forget()
	}
	s.lock.Unlock()
	if mute {
		return nil
	}
	return conn.WriteNode(ctx, result(id))
}

// Mute makes the server ignore that a client unlinks itself.
func (s *Server) Mute() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.mute = true
}

// forget removes the linked device. The caller holds the lock.
func (s *Server) forget() {
	s.linked, s.online, s.waiting = nil, nil, nil
	s.state.Phase, s.state.PreKeys = "waiting", 0
	// The next linked device has the same address and another identity key.
	for _, c := range s.contacts {
		c.forget(deviceLID.SignalAddress())
	}
}

// Unlink has the phone remove the linked device.
func (s *Server) Unlink() error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.linked == nil {
		return errors.New("no client is linked")
	}
	conn := s.online
	s.forget()
	if conn == nil {
		return nil // it hears of it at the next login
	}
	return conn.WriteNode(ctx, waBinary.Node{
		Tag: "stream:error", Attrs: waBinary.Attrs{"code": "401"},
		Content: []waBinary.Node{{Tag: "conflict", Attrs: waBinary.Attrs{"type": "device_removed"}}},
	})
}

// Restart asks the client to come again on a new connection.
func (s *Server) Restart() error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.online == nil {
		return errors.New("no client is there")
	}
	return s.online.WriteNode(ctx, waBinary.Node{Tag: "stream:error", Attrs: waBinary.Attrs{"code": "515"}})
}

// Replace tells the client that another one uses its link now.
func (s *Server) Replace() error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.online == nil {
		return errors.New("no client is there")
	}
	return s.online.WriteNode(ctx, waBinary.Node{Tag: "stream:error", Content: []waBinary.Node{{Tag: "conflict", Attrs: waBinary.Attrs{"type": "replaced"}}}})
}

// UsePreKeys plays many strangers who each take a one-time key, until only
// left remain, and tells the client.
func (s *Server) UsePreKeys(left int) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	id := s.newID()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.online == nil || s.state.Phase != "ready" {
		return fmt.Errorf("no client is ready (phase %s)", s.state.Phase)
	}
	if left < 0 || left > len(s.linked.once) {
		return fmt.Errorf("there are only %d prekeys", len(s.linked.once))
	}
	s.linked.once = s.linked.once[len(s.linked.once)-left:]
	s.state.PreKeys = left
	return s.online.WriteNode(ctx, waBinary.Node{
		Tag: "notification", Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "encrypt", "id": id, "t": time.Now().Unix()},
		Content: []waBinary.Node{{Tag: "count", Attrs: waBinary.Attrs{"value": left}}},
	})
}

// answerPing answers every other question with an empty result.
func (s *Server) answerPing(ctx context.Context, conn *noiseConn, node *waBinary.Node) error {
	id, _ := node.Attrs["id"].(string)
	kind, _ := node.Attrs["type"].(string)
	if node.Tag != "iq" || (kind != "get" && kind != "set") {
		return nil
	}
	return conn.WriteNode(ctx, result(id))
}

func result(id string, children ...waBinary.Node) waBinary.Node {
	node := waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "result", "id": id}}
	if len(children) > 0 {
		node.Content = children
	}
	return node
}

func (s *Server) takePreKeys(device *linkedDevice, node *waBinary.Node) error {
	bytesOf := func(tags ...string) []byte {
		child := node.GetChildByTag(tags...)
		data, _ := child.Content.([]byte)
		return data
	}
	if !slices.Equal(bytesOf("identity"), device.identity[:]) {
		return errors.New("the prekeys come with another identity key")
	} else if !slices.Equal(bytesOf("type"), []byte{ecc.DjbType}) {
		return errors.New("the prekeys have an unknown key type")
	} else if reg := bytesOf("registration"); len(reg) != 4 || binary.BigEndian.Uint32(reg) != device.registration {
		return errors.New("the prekeys come with another registration id")
	}
	signed, err := device.checkSigned(bytesOf("skey", "id"), bytesOf("skey", "value"), bytesOf("skey", "signature"))
	if err != nil {
		return err
	}
	list := node.GetChildByTag("list")
	var once []*keys.PreKey
	for _, child := range list.GetChildren() {
		idNode, valueNode := child.GetChildByTag("id"), child.GetChildByTag("value")
		id, _ := idNode.Content.([]byte)
		value, _ := valueNode.Content.([]byte)
		if child.Tag != "key" || len(id) != 3 || len(value) != 32 {
			return errors.New("a prekey is malformed")
		}
		pub := [32]byte(value)
		once = append(once, &keys.PreKey{KeyPair: keys.KeyPair{Pub: &pub}, KeyID: threeBytes(id)})
	}
	if len(once) == 0 || len(once) > maxUploadKeys {
		return fmt.Errorf("%d prekeys uploaded", len(once))
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	device.signed = signed
	device.once = append(device.once, once...)
	s.state.PreKeys = len(device.once)
	return nil
}

// SendText has Mina write a text message to the linked device. When it is
// away, the message waits for it.
func (s *Server) SendText(text string) error { return s.Send(&waE2E.Message{Conversation: &text}) }

// Send has Mina write any message.
func (s *Server) Send(message *waE2E.Message) error { return s.send(s.mina, message, nil) }

// ByNumber makes the server name senders by their phone number alone, as
// it does for people whose LID it does not tell.
func (s *Server) ByNumber(on bool) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.byNumber = on
}

// SendFromPhone has the person write to Mina on the phone, which tells its
// linked devices.
func (s *Server) SendFromPhone(message *waE2E.Message) error {
	to := minaLID.String()
	return s.send(s.me, &waE2E.Message{DeviceSentMessage: &waE2E.DeviceSentMessage{DestinationJID: &to, Message: message}},
		waBinary.Attrs{"recipient": minaLID, "peer_recipient_pn": minaPN})
}

func (s *Server) send(from *contact, message *waE2E.Message, more waBinary.Attrs) error {
	return s.sendWith(from, message, more, nil)
}

// meet starts a session of a device with the client, if there is none. It
// needs the lock.
func (s *Server) meet(ctx context.Context, from *contact) error {
	if from.session {
		return nil
	}
	device := s.linked
	if len(device.once) == 0 {
		return errors.New("the client has uploaded no prekeys")
	}
	one := device.once[0]
	device.once = device.once[1:]
	s.state.PreKeys = len(device.once)
	return from.startSession(ctx, deviceLID.SignalAddress(), prekey.NewBundle(device.registration, uint32(deviceLID.Device),
		optional.NewOptionalUint32(one.KeyID), device.signed.KeyID,
		ecc.NewDjbECPublicKey(*one.Pub), ecc.NewDjbECPublicKey(*device.signed.Pub), *device.signed.Signature,
		identity.NewKey(ecc.NewDjbECPublicKey(device.identity))))
}

// sendWith sends a message, which may announce a file.
func (s *Server) sendWith(from *contact, message *waE2E.Message, more waBinary.Attrs, file *historyFile) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.linked == nil {
		return fmt.Errorf("no client is linked (phase %s)", s.state.Phase)
	}
	if err := s.meet(ctx, from); err != nil {
		return err
	}
	body, kind, err := from.encrypt(ctx, deviceLID.SignalAddress(), message)
	if err != nil {
		return err
	}
	if s.opts.Fault == ChangedMessage {
		body[len(body)-12] ^= 1 // in the encrypted text, before the 8 bytes of MAC
	}
	times := 1
	if s.opts.Fault == RepeatedMessage {
		times = 2
	}
	for range times {
		s.lastID++
		id := fmt.Sprintf("FAKE%06d", s.lastID)
		if file != nil {
			s.announced[id] = file
		}
		attrs := waBinary.Attrs{"from": from.lid, "sender_pn": from.pn, "id": id, "type": "text",
			"t": time.Now().Unix(), "notify": from.name}
		if s.byNumber {
			attrs["from"] = from.pn
			delete(attrs, "sender_pn")
		}
		maps.Copy(attrs, more)
		parts := []waBinary.Node{{Tag: "enc", Attrs: waBinary.Attrs{"v": "2", "type": kind}, Content: body}}
		if from.proof != nil && kind == "pkmsg" {
			proof, err := from.proofNode(true)
			if err != nil {
				return err
			}
			parts = append(parts, proof)
		}
		node := waBinary.Node{Tag: "message", Attrs: attrs, Content: parts}
		if s.again != nil && from == s.mina {
			s.again[id] = message
		}
		s.state.Sent = append(s.state.Sent, id)
		s.deliver(ctx, node)
	}
	return nil
}

// SendReceipt has Mina tell that our messages have arrived (kind "") or were
// read. With ofMine the person has read Mina's messages on the phone.
func (s *Server) SendReceipt(kind string, ofMine bool, ids ...string) error {
	if ofMine {
		return s.receipt(waBinary.Attrs{"from": s.me.lid, "recipient": minaLID}, kind, ids)
	}
	return s.receipt(waBinary.Attrs{"from": minaLID}, kind, ids)
}

// SendGroupReceipt has a member of the group tell the same.
func (s *Server) SendGroupReceipt(person int, kind string, ids ...string) error {
	return s.receipt(waBinary.Attrs{"from": groupJID, "participant": memberLID(person)}, kind, ids)
}

// SendCrowdReceipt has a member of the first group of AddCrowds tell the same.
func (s *Server) SendCrowdReceipt(person int, kind string, ids ...string) error {
	return s.receipt(waBinary.Attrs{"from": crowdJID(0), "participant": crowdMember(person)}, kind, ids)
}

func (s *Server) receipt(attrs waBinary.Attrs, kind string, ids []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.online == nil || s.state.Phase != "ready" {
		return fmt.Errorf("no client is ready (phase %s)", s.state.Phase)
	}
	attrs["id"], attrs["t"] = ids[0], time.Now().Unix()
	if kind != "" {
		attrs["type"] = kind
	}
	var items []waBinary.Node
	for _, id := range ids[1:] {
		items = append(items, waBinary.Node{Tag: "item", Attrs: waBinary.Attrs{"id": id}})
	}
	node := waBinary.Node{Tag: "receipt", Attrs: attrs}
	if len(items) > 0 {
		node.Content = []waBinary.Node{{Tag: "list", Content: items}}
	}
	return s.online.WriteNode(ctx, node)
}

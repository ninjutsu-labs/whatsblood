package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash"
	"strconv"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate/lthash"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waServerSync"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/cbcutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"
)

// StateTrouble is what goes wrong with an answer about the state of the chats.
type StateTrouble string

// The kinds of trouble.
const (
	StateChanged StateTrouble = "changed" // one bit of an entry is changed
	StateMissing StateTrouble = "missing" // an entry of the whole collection is left out
	StateSum     StateTrouble = "sum"     // the sum over all entries is wrong, and the patch is signed all the same
	StateOld     StateTrouble = "old"     // the last patch comes once more, under the next number
	StateRepeat  StateTrouble = "repeat"  // all patches come, the known ones too
	StateGap     StateTrouble = "gap"     // the first new patch is left out
	StateWhole   StateTrouble = "whole"   // the whole collection, to a question for changes
	StateBehind  StateTrouble = "behind"  // the whole collection, without what came after it
	StateRefused StateTrouble = "refused" // an error instead of an answer
	StateEndless StateTrouble = "endless" // "there is more", but nothing new
)

// patchesAtOnce is how many patches fit in one answer.
const patchesAtOnce = 3

// stateKey is a key that the phone shares with the devices of the account.
type stateKey struct {
	id, data                            []byte
	index, cipher, value, whole, signed []byte
}

func newStateKey(number byte) *stateKey {
	k := &stateKey{id: []byte{0, 0, 0, 0, 0, number}, data: make([]byte, 32)}
	_, _ = rand.Read(k.data) // it never fails
	all := hkdfutil.SHA256(k.data, nil, []byte("WhatsApp Mutation Keys"), 160)
	k.index, k.cipher, k.value, k.whole, k.signed = all[:32], all[32:64], all[64:96], all[96:128], all[128:]
	return k
}

// collection is one of the five parts of the state, as the server has it.
type collection struct {
	version  uint64
	sum      [128]byte
	records  map[string]*waServerSync.SyncdRecord // by the signature of the index
	patches  []*waServerSync.SyncdPatch
	whole    *waServerSync.SyncdSnapshot // at some version, once there is one
	wholeRef *waServerSync.ExternalBlobReference
}

// StateEntry is one thing that the phone sets, or takes back.
type StateEntry struct {
	Index  []string
	Value  *waSyncAction.SyncActionValue
	Remove bool
	// An entry that the phone has not signed, in one of two ways. The sums are right.
	BadSeal, BadIndex bool
}

func macOf(alg func() hash.Hash, key []byte, parts ...[]byte) []byte {
	h := hmac.New(alg, key)
	for _, part := range parts {
		h.Write(part)
	}
	return h.Sum(nil)
}

func bigEndian(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

func (k *stateKey) seal(e StateEntry, at time.Time) (*waServerSync.SyncdMutation, error) {
	index, err := json.Marshal(e.Index)
	if err != nil {
		return nil, err
	}
	if e.Value == nil {
		e.Value = &waSyncAction.SyncActionValue{}
	}
	e.Value.Timestamp = proto.Int64(at.UnixMilli())
	plain, err := proto.Marshal(&waSyncAction.SyncActionData{Index: index, Value: e.Value, Padding: []byte{}, Version: proto.Int32(2)})
	if err != nil {
		return nil, err
	}
	body, err := cbcutil.Encrypt(k.cipher, nil, plain)
	if err != nil {
		return nil, err
	}
	what := waServerSync.SyncdMutation_SET
	if e.Remove {
		what = waServerSync.SyncdMutation_REMOVE
	}
	mac := macOf(sha512.New, k.value, []byte{byte(what) + 1}, k.id, body, bigEndian(uint64(len(k.id)+1)))[:32]
	place := macOf(sha256.New, k.index, index)
	if e.BadSeal {
		mac[0] ^= 1
	}
	if e.BadIndex {
		place[0] ^= 1
	}
	return &waServerSync.SyncdMutation{Operation: &what, Record: &waServerSync.SyncdRecord{
		Index: &waServerSync.SyncdIndex{Blob: place},
		Value: &waServerSync.SyncdValue{Blob: append(body, mac...)}, KeyID: &waServerSync.KeyId{ID: k.id}}}, nil
}

func sealOf(r *waServerSync.SyncdRecord) []byte {
	blob := r.GetValue().GetBlob()
	return blob[len(blob)-32:]
}

// collectionOf needs the lock.
func (s *Server) collectionOf(name string) *collection {
	if s.chatState == nil {
		s.chatState = make(map[string]*collection)
	}
	c := s.chatState[name]
	if c == nil {
		c = &collection{records: make(map[string]*waServerSync.SyncdRecord)}
		s.chatState[name] = c
	}
	return c
}

// NewStateKey has the phone make a key. All that it changes from now on is
// under this one. ShareStateKeys gives it to the client.
func (s *Server) NewStateKey() {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.stateKeys = append(s.stateKeys, newStateKey(byte(len(s.stateKeys)+1)))
}

// ShareStateKeys has the phone send all its keys to the linked device.
func (s *Server) ShareStateKeys() error {
	s.lock.Lock()
	share := &waE2E.AppStateSyncKeyShare{}
	for _, k := range s.stateKeys {
		share.Keys = append(share.Keys, &waE2E.AppStateSyncKey{KeyID: &waE2E.AppStateSyncKeyId{KeyID: k.id},
			KeyData: &waE2E.AppStateSyncKeyData{KeyData: k.data, Timestamp: proto.Int64(time.Now().UnixMilli()),
				Fingerprint: &waE2E.AppStateSyncKeyFingerprint{RawID: proto.Uint32(1), CurrentIndex: proto.Uint32(0)}}})
	}
	s.lock.Unlock()
	return s.send(s.me, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_SHARE.Enum(), AppStateSyncKeyShare: share}}, waBinary.Attrs{"category": "peer"})
}

// askPhone is a question that only the phone hears. It needs the lock.
func (s *Server) askPhone(ctx context.Context, enc *waBinary.Node) error {
	message, err := s.me.decrypt(ctx, deviceLID.SignalAddress(), enc)
	if err != nil {
		return err
	}
	ask := message.GetProtocolMessage()
	if ask.GetType() != waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_REQUEST {
		return fmt.Errorf("the phone does not understand %v", ask)
	}
	for _, id := range ask.GetAppStateSyncKeyRequest().GetKeyIDs() {
		s.state.KeysAsked = append(s.state.KeysAsked, fmt.Sprintf("%x", id.GetKeyID()))
	}
	return nil
}

// ChangeState has the phone write one patch into a collection. With outside
// its entries lie in a file. Nobody is told: see TellState.
func (s *Server) ChangeState(name string, at time.Time, outside bool, entries ...StateEntry) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	if len(s.stateKeys) == 0 {
		s.stateKeys = append(s.stateKeys, newStateKey(1))
	}
	key := s.stateKeys[len(s.stateKeys)-1]
	c := s.collectionOf(name)
	var all []*waServerSync.SyncdMutation
	var added, gone [][]byte
	for _, e := range entries {
		m, err := key.seal(e, at)
		if err != nil {
			return err
		}
		all = append(all, m)
		index := string(m.Record.Index.Blob)
		if old := c.records[index]; old != nil {
			gone = append(gone, sealOf(old))
		}
		if e.Remove {
			delete(c.records, index)
		} else {
			added = append(added, sealOf(m.Record))
			c.records[index] = m.Record
		}
	}
	lthash.WAPatchIntegrity.SubtractThenAddInPlace(c.sum[:], gone, added)
	c.version++
	patch := &waServerSync.SyncdPatch{Mutations: all, KeyID: &waServerSync.KeyId{ID: key.id},
		SnapshotMAC: macOf(sha256.New, key.whole, c.sum[:], bigEndian(c.version), []byte(name))}
	sign(patch, key, name, c.version)
	if outside {
		ref, err := s.stateFile(&waServerSync.SyncdMutations{Mutations: all})
		if err != nil {
			return err
		}
		patch.Mutations, patch.ExternalMutations = nil, ref
	}
	c.patches = append(c.patches, patch)
	return nil
}

func sign(p *waServerSync.SyncdPatch, key *stateKey, name string, version uint64) {
	parts := [][]byte{p.SnapshotMAC}
	for _, m := range p.Mutations {
		parts = append(parts, sealOf(m.Record))
	}
	p.PatchMAC = macOf(sha256.New, key.signed, append(parts, bigEndian(version), []byte(name))...)
	p.Version = &waServerSync.SyncdVersion{Version: &version}
}

// stateFile puts something on the media server. It needs the lock.
func (s *Server) stateFile(inside proto.Message) (*waServerSync.ExternalBlobReference, error) {
	plain, err := proto.Marshal(inside)
	if err != nil {
		return nil, err
	}
	file, err := seal(plain, whatsmeow.MediaAppState)
	if err != nil {
		return nil, err
	}
	file.path = s.store("md-app-state", file.encHash, file.data)
	return &waServerSync.ExternalBlobReference{MediaKey: file.key, DirectPath: &file.path, FileSHA256: file.hash,
		FileEncSHA256: file.encHash, FileSizeBytes: &file.size}, nil
}

// Snapshot has the server put the whole collection together, as it is now. A
// client that knows nothing yet gets this, and the patches after it.
func (s *Server) Snapshot(name string) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	c := s.collectionOf(name)
	key := s.stateKeys[len(s.stateKeys)-1]
	version := c.version
	c.whole = &waServerSync.SyncdSnapshot{Version: &waServerSync.SyncdVersion{Version: &version}, KeyID: &waServerSync.KeyId{ID: key.id},
		Mac: macOf(sha256.New, key.whole, c.sum[:], bigEndian(version), []byte(name))}
	for _, r := range c.records {
		c.whole.Records = append(c.whole.Records, r)
	}
	var err error
	c.wholeRef, err = s.stateFile(c.whole)
	return err
}

// SpoilState makes the next answers go wrong, each in its way.
func (s *Server) SpoilState(all ...StateTrouble) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.stateTroubles = append(s.stateTroubles, all...)
}

// TellState tells the client that these collections have changed.
func (s *Server) TellState(names ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), stepTimeout)
	defer cancel()
	s.lock.Lock()
	defer s.lock.Unlock()
	s.lastID++
	node := waBinary.Node{Tag: "notification", Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "server_sync",
		"id": fmt.Sprintf("NOTE%06d", s.lastID), "t": time.Now().Unix()}}
	var inside []waBinary.Node
	for _, name := range names {
		inside = append(inside, waBinary.Node{Tag: "collection", Attrs: waBinary.Attrs{"name": name, "version": s.collectionOf(name).version}})
	}
	node.Content = inside
	s.wait(node)
	if s.online == nil || s.state.Phase != "ready" {
		return nil
	}
	return s.online.WriteNode(ctx, node)
}

// answerState answers a question for what is new in some collections. A patch
// from the client would be in the question too: nobody takes one here.
func (s *Server) answerState(ctx context.Context, conn *noiseConn, id string, node *waBinary.Node) error {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.state.StateAsked++
	var trouble StateTrouble
	if len(s.stateTroubles) > 0 {
		trouble, s.stateTroubles = s.stateTroubles[0], s.stateTroubles[1:]
	}
	if trouble == StateRefused {
		return conn.WriteNode(ctx, waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"from": types.ServerJID, "type": "error", "id": id},
			Content: []waBinary.Node{{Tag: "error", Attrs: waBinary.Attrs{"code": "500", "text": "internal"}}}})
	}
	sync := node.GetChildByTag("sync")
	var out []waBinary.Node
	for _, q := range sync.GetChildren() {
		if _, inside := q.GetOptionalChildByTag("patch"); inside || q.Tag != "collection" {
			return fmt.Errorf("the client wants to change the state of the chats: a %s in it", q.Tag)
		}
		one, err := s.answerCollection(&q, trouble)
		if err != nil {
			return err
		}
		out = append(out, one)
	}
	return conn.WriteNode(ctx, result(id, waBinary.Node{Tag: "sync", Content: out}))
}

func (s *Server) answerCollection(q *waBinary.Node, trouble StateTrouble) (waBinary.Node, error) {
	name, _ := q.Attrs["name"].(string)
	text, _ := q.Attrs["version"].(string)
	from, _ := strconv.ParseUint(text, 10, 64)
	c := s.collectionOf(name)
	out := waBinary.Node{Tag: "collection", Attrs: waBinary.Attrs{"name": name, "version": c.version}}
	var inside []waBinary.Node
	if (q.Attrs["return_snapshot"] == "true" || trouble == StateWhole) && c.whole != nil {
		ref := c.wholeRef
		if trouble == StateMissing {
			less := proto.Clone(c.whole).(*waServerSync.SyncdSnapshot)
			less.Records = less.Records[1:]
			var err error
			if ref, err = s.stateFile(less); err != nil {
				return out, err
			}
		}
		data, err := proto.Marshal(ref)
		if err != nil {
			return out, err
		}
		inside = append(inside, waBinary.Node{Tag: "snapshot", Content: data})
		from = c.whole.GetVersion().GetVersion()
	}
	switch trouble {
	case StateRepeat:
		from = 0
	case StateGap:
		from++
	}
	patches := c.patches[min(from, uint64(len(c.patches))):]
	if len(patches) > patchesAtOnce {
		patches = patches[:patchesAtOnce]
		out.Attrs["has_more_patches"] = "true"
	}
	if trouble == StateBehind {
		patches = nil
		delete(out.Attrs, "has_more_patches")
	}
	if trouble == StateEndless {
		patches = nil
		out.Attrs["has_more_patches"] = "true"
	}
	var nodes []waBinary.Node
	for _, p := range patches {
		p = proto.Clone(p).(*waServerSync.SyncdPatch)
		if trouble == StateChanged && len(p.Mutations) > 0 {
			p.Mutations[0].Record.Value.Blob[20] ^= 1
		}
		if trouble == StateSum {
			p.SnapshotMAC = make([]byte, 32)
			sign(p, s.stateKeys[len(s.stateKeys)-1], name, p.GetVersion().GetVersion())
		}
		if trouble == StateOld {
			next := p.GetVersion().GetVersion()
			p = proto.Clone(c.patches[0]).(*waServerSync.SyncdPatch)
			p.Version.Version = &next
		}
		data, err := proto.Marshal(p)
		if err != nil {
			return out, err
		}
		nodes = append(nodes, waBinary.Node{Tag: "patch", Content: data})
	}
	if len(nodes) > 0 {
		inside = append(inside, waBinary.Node{Tag: "patches", Content: nodes})
	}
	if len(inside) > 0 {
		out.Content = inside
	}
	return out, nil
}

// --- what a person does on the phone ---

func contactEntry(who, lid types.JID, name string) StateEntry {
	return StateEntry{Index: []string{"contact", who.String()}, Value: &waSyncAction.SyncActionValue{
		ContactAction: &waSyncAction.ContactAction{FullName: &name, LidJID: proto.String(lid.String())}}}
}

func pinEntry(chat types.JID, on bool) StateEntry {
	return StateEntry{Index: []string{"pin_v1", chat.String()}, Value: &waSyncAction.SyncActionValue{PinAction: &waSyncAction.PinAction{Pinned: &on}}}
}

// muteEntry mutes until a time in seconds, -1 for always. 0 ends it.
func muteEntry(chat types.JID, until int64) StateEntry {
	on := until != 0
	if until > 0 {
		until *= 1000
	}
	return StateEntry{Index: []string{"mute", chat.String()}, Value: &waSyncAction.SyncActionValue{
		MuteAction: &waSyncAction.MuteAction{Muted: &on, MuteEndTimestamp: &until}}}
}

func archiveEntry(chat types.JID, on bool) StateEntry {
	return StateEntry{Index: []string{"archive", chat.String()}, Value: &waSyncAction.SyncActionValue{
		ArchiveChatAction: &waSyncAction.ArchiveChatAction{Archived: &on}}}
}

func markEntry(chat types.JID, read bool) StateEntry {
	return StateEntry{Index: []string{"markChatAsRead", chat.String()}, Value: &waSyncAction.SyncActionValue{
		MarkChatAsReadAction: &waSyncAction.MarkChatAsReadAction{Read: &read}}}
}

func forMeEntry(chat types.JID, id string) StateEntry {
	return StateEntry{Index: []string{"deleteMessageForMe", chat.String(), id, "0", "0"}, Value: &waSyncAction.SyncActionValue{
		DeleteMessageForMeAction: &waSyncAction.DeleteMessageForMeAction{DeleteMedia: proto.Bool(false)}}}
}

func clearEntry(chat types.JID, until time.Time, stars bool) StateEntry {
	word := "1"
	if stars {
		word = "0"
	}
	return StateEntry{Index: []string{"clearChat", chat.String(), word, "0"}, Value: &waSyncAction.SyncActionValue{
		ClearChatAction: &waSyncAction.ClearChatAction{MessageRange: &waSyncAction.SyncActionMessageRange{LastMessageTimestamp: proto.Int64(until.Unix())}}}}
}

func deleteChatEntry(chat types.JID, until time.Time) StateEntry {
	return StateEntry{Index: []string{"deleteChat", chat.String(), "0"}, Value: &waSyncAction.SyncActionValue{
		DeleteChatAction: &waSyncAction.DeleteChatAction{MessageRange: &waSyncAction.SyncActionMessageRange{LastMessageTimestamp: proto.Int64(until.Unix())}}}}
}

func unarchiveEntry(on bool) StateEntry {
	return StateEntry{Index: []string{"setting_unarchiveChats"}, Value: &waSyncAction.SyncActionValue{
		UnarchiveChatsSetting: &waSyncAction.UnarchiveChatsSetting{UnarchiveChats: &on}}}
}

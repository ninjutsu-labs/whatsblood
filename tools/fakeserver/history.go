package main

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	mathrand "math/rand/v2"
	"net/http"
	"strconv"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waMmsRetry"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/cbcutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"
)

// Trouble is what goes wrong with a file when a client fetches it.
type Trouble string

// The kinds of trouble.
const (
	FileGone   Trouble = "gone"   // the server does not have it any more
	FileBroken Trouble = "broken" // one bit of it is changed
	FileForged Trouble = "forged" // only the signature at its end is changed
	FileShort  Trouble = "short"  // the line breaks in the middle
	FileStuck  Trouble = "stuck"  // the line stays open, and nothing more comes
	ServerBusy Trouble = "busy"   // the server wants to be asked later
)

// historyFile is one part of the history: what the phone tells, and the file.
type historyFile struct {
	notice *waE2E.HistorySyncNotification
	data   []byte
}

// SpoilFiles makes the next downloads go wrong, each in its way.
func (s *Server) SpoilFiles(all ...Trouble) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.troubles = append(s.troubles, all...)
}

// SendHistory has the phone give the linked device a part of its history: as
// a file, or inside the message as it does with a small first part.
func (s *Server) SendHistory(part *waHistorySync.HistorySync, inside bool) error {
	plain, err := proto.Marshal(part)
	if err != nil {
		return err
	}
	var packed bytes.Buffer
	z := zlib.NewWriter(&packed)
	if _, err = z.Write(plain); err != nil {
		return err
	}
	if err = z.Close(); err != nil {
		return err
	}
	file := &historyFile{notice: &waE2E.HistorySyncNotification{
		SyncType:   waE2E.HistorySyncType(part.GetSyncType()).Enum(),
		ChunkOrder: part.ChunkOrder, Progress: part.Progress,
	}}
	if inside {
		file.notice.InitialHistBootstrapInlinePayload = packed.Bytes()
		return s.announce(file)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key) // it never fails
	all := hkdfutil.SHA256(key, nil, []byte("WhatsApp History Keys"), 112)
	if file.data, err = cbcutil.Encrypt(all[16:48], all[:16], packed.Bytes()); err != nil {
		return err
	}
	mac := hmac.New(sha256.New, all[48:80])
	mac.Write(all[:16])
	mac.Write(file.data)
	file.data = append(file.data, mac.Sum(nil)[:10]...)
	hash, encHash := sha256.Sum256(packed.Bytes()), sha256.Sum256(file.data)
	file.notice.FileSHA256, file.notice.FileEncSHA256, file.notice.MediaKey = hash[:], encHash[:], key
	file.notice.FileLength = proto.Uint64(uint64(packed.Len()))
	return s.announce(file)
}

// announce uploads the file under a new path and tells the device.
func (s *Server) announce(file *historyFile) error {
	s.lock.Lock()
	if s.files == nil {
		s.files, s.announced = make(map[string]*historyFile), make(map[string]*historyFile)
	}
	if file.data != nil {
		path := fmt.Sprintf("/v/history/%d", len(s.files))
		s.files[path] = file
		file.notice.DirectPath = proto.String(path + "?ccb=1")
	}
	s.lock.Unlock()
	return s.sendWith(s.me, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Type: waE2E.ProtocolMessage_HISTORY_SYNC_NOTIFICATION.Enum(), HistorySyncNotification: file.notice,
	}}, waBinary.Attrs{"category": "peer"}, file)
}

// serveFile is the media server.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request) {
	s.lock.Lock()
	file := s.files[r.URL.Path]
	trouble := Trouble("")
	if len(s.troubles) > 0 {
		trouble, s.troubles = s.troubles[0], s.troubles[1:]
	}
	s.state.Fetched++
	s.lock.Unlock()
	query := r.URL.Query()
	if file == nil || query.Get("mms-type") != "md-msg-hist" || query.Get("hash") != base64.URLEncoding.EncodeToString(file.notice.GetFileEncSHA256()) {
		http.Error(w, "no such file", http.StatusNotFound)
		return
	}
	data := file.data
	switch trouble {
	case FileGone:
		http.Error(w, "gone", http.StatusGone)
		return
	case ServerBusy:
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	case FileBroken:
		data = bytes.Clone(data)
		data[len(data)/2] ^= 1
	case FileForged:
		data = bytes.Clone(data)
		data[len(data)-1] ^= 1
	case FileShort, FileStuck:
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data[:len(data)/2])
		_ = http.NewResponseController(w).Flush()
		if trouble == FileStuck {
			select {
			case <-r.Context().Done():
			case <-s.ctx.Done():
			}
		}
		panic(http.ErrAbortHandler)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (s *Server) mediaHosts() waBinary.Node {
	return waBinary.Node{Tag: "media_conn", Attrs: waBinary.Attrs{"auth": "made-up", "ttl": "300", "auth_ttl": "21600", "max_buckets": "12"},
		Content: []waBinary.Node{{Tag: "host", Attrs: waBinary.Attrs{"hostname": s.listen.Addr().String()}}}}
}

// uploadAgain is what the phone does when a client cannot read a file. The
// client has to show that it knows the key.
func (s *Server) uploadAgain(id string, node *waBinary.Node) error {
	s.lock.Lock()
	file := s.announced[id]
	s.lock.Unlock()
	if file == nil || node.Attrs["category"] != "peer" {
		return fmt.Errorf("the client asks for the file of %s again", id)
	}
	text, _ := node.GetChildByTag("encrypt", "enc_p").Content.([]byte)
	iv, _ := node.GetChildByTag("encrypt", "enc_iv").Content.([]byte)
	block, err := aes.NewCipher(hkdfutil.SHA256(file.notice.GetMediaKey(), nil, []byte("WhatsApp Media Retry Notification"), 32))
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	if len(iv) != gcm.NonceSize() {
		return errors.New("the request for a file has no nonce")
	}
	plain, err := gcm.Open(nil, iv, text, []byte(id))
	if err != nil {
		return fmt.Errorf("the request for a file: %w", err)
	}
	var asked waMmsRetry.ServerErrorReceipt
	if err = proto.Unmarshal(plain, &asked); err != nil || asked.GetStanzaID() != id {
		return fmt.Errorf("the request for a file names %q, %w", asked.GetStanzaID(), err)
	}
	s.busy.Go(func() {
		if err := s.announce(&historyFile{notice: proto.CloneOf(file.notice), data: file.data}); err != nil {
			s.opts.Log.Error("cannot upload again", "error", err)
		}
	})
	return nil
}

// Past is a made-up history: message i says "old i" and was written at second
// start+i. Group chats are among the chats, and everything is as the phone
// sends it, the newest message of a chat first.
type Past struct {
	Count, Chats int
	Start        int64
}

// chatOf tells in which chat message i is. Few chats have most of the messages.
func (p Past) chatOf(i int) int {
	random := mathrand.New(mathrand.NewPCG(3, uint64(i)))
	return min(random.IntN(p.Chats), random.IntN(p.Chats))
}

// every fifth chat is a group.
func (p Past) jid(chat int) types.JID {
	if chat%5 == 4 {
		return types.JID{User: fmt.Sprintf("12036300000%07d", chat), Server: types.GroupServer}
	}
	return p.person(chat)
}

func (p Past) person(i int) types.JID {
	return types.JID{User: fmt.Sprintf("3%014d", i), Server: types.HiddenUserServer}
}

func (p Past) number(i int) types.JID {
	return types.JID{User: fmt.Sprintf("155503%05d", i), Server: types.DefaultUserServer}
}

// Part makes the part of this kind with the messages from..to. It tells of
// all people and chats, so that parts can come in any order.
func (p Past) Part(kind waHistorySync.HistorySync_HistorySyncType, order uint32, progress uint32, from, to int) *waHistorySync.HistorySync {
	out := &waHistorySync.HistorySync{SyncType: kind.Enum(), ChunkOrder: &order, Progress: &progress}
	chats := make(map[int]*waHistorySync.Conversation)
	for i := to - 1; i >= from; i-- {
		n := p.chatOf(i)
		chat := chats[n]
		if chat == nil {
			chat = &waHistorySync.Conversation{ID: proto.String(p.jid(n).String()), UnreadCount: proto.Uint32(uint32(n % 3))}
			if p.jid(n).Server == types.GroupServer {
				chat.Name = proto.String(fmt.Sprintf("Group %d", n))
			} else {
				chat.PnJID = proto.String(p.number(n).String())
				out.Pushnames = append(out.Pushnames, &waHistorySync.Pushname{ID: chat.PnJID, Pushname: proto.String(fmt.Sprintf("Person %d", n))})
				out.PhoneNumberToLidMappings = append(out.PhoneNumberToLidMappings, &waHistorySync.PhoneNumberToLIDMapping{PnJID: chat.PnJID, LidJID: chat.ID})
			}
			chats[n] = chat
			out.Conversations = append(out.Conversations, chat)
		}
		info := &waWeb.WebMessageInfo{
			Key:              &waCommon.MessageKey{RemoteJID: chat.ID, FromMe: proto.Bool(i%4 == 0), ID: proto.String(fmt.Sprintf("OLD%07d", i))},
			Message:          &waE2E.Message{Conversation: proto.String(fmt.Sprintf("old %d", i))},
			MessageTimestamp: proto.Uint64(uint64(p.Start) + uint64(i)),
		}
		if i%4 == 0 {
			info.Status = waWeb.WebMessageInfo_READ.Enum()
		} else if p.jid(n).Server == types.GroupServer {
			info.Participant = proto.String(p.person(i % p.Chats).String())
		}
		chat.Messages = append(chat.Messages, &waHistorySync.HistorySyncMsg{Message: info, MsgOrderID: proto.Uint64(uint64(i))})
	}
	return out
}

// SendPast has the phone send all of it, in so many parts: first the newest
// part inside of a message, when it is small, then the others as files.
func (s *Server) SendPast(p Past, parts int) error {
	for k := range parts {
		from, to := p.Count*(parts-1-k)/parts, p.Count*(parts-k)/parts
		kind := waHistorySync.HistorySync_FULL
		if k == 0 {
			kind = waHistorySync.HistorySync_INITIAL_BOOTSTRAP
		}
		part := p.Part(kind, uint32(k), uint32(100*(k+1)/parts), from, to)
		if err := s.SendHistory(part, k == 0 && to-from <= 1000); err != nil {
			return err
		}
	}
	return nil
}

package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waMmsRetry"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/cbcutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"
)

// stored is a file on the media server, encrypted.
type stored struct {
	word string // what the client has to call its kind
	hash []byte
	data []byte
}

// upload is what somebody knows about a file that they have uploaded.
type upload struct {
	path                     string
	key, hash, encHash, data []byte
	size                     uint64
	word                     string
}

var mediaWords = map[whatsmeow.MediaType]string{whatsmeow.MediaImage: "image", whatsmeow.MediaVideo: "video",
	whatsmeow.MediaAudio: "audio", whatsmeow.MediaDocument: "document"}

// seal encrypts a file as WhatsApp does.
func seal(plain []byte, kind whatsmeow.MediaType) (*upload, error) {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // it never fails
	all := hkdfutil.SHA256(key, nil, []byte(kind), 112)
	data, err := cbcutil.Encrypt(all[16:48], all[:16], plain)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, all[48:80])
	mac.Write(all[:16])
	mac.Write(data)
	data = append(data, mac.Sum(nil)[:10]...)
	hash, encHash := sha256.Sum256(plain), sha256.Sum256(data)
	return &upload{key: key, hash: hash[:], encHash: encHash[:], data: data, size: uint64(len(plain)), word: mediaWords[kind]}, nil
}

// store puts a file on the media server, under a path of its own. It needs the lock.
func (s *Server) store(word string, hash, data []byte) string {
	if s.files == nil {
		s.files = make(map[string]*stored)
	}
	path := fmt.Sprintf("/v/file/%d", len(s.files))
	s.files[path] = &stored{word: word, hash: hash, data: data}
	return path + "?ccb=1"
}

// Upload encrypts a file and puts it on the media server. The phone keeps it
// too, and can upload it again.
func (s *Server) Upload(plain []byte, kind whatsmeow.MediaType) (*upload, error) {
	file, err := seal(plain, kind)
	if err != nil {
		return nil, err
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	file.path = s.store(file.word, file.encHash, file.data)
	s.kept = append(s.kept, file)
	return file, nil
}

// Image is the message for a picture that was uploaded.
func (f *upload) Image(caption string) *waE2E.Message {
	return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Mimetype: proto.String("image/jpeg"), Caption: &caption,
		FileSHA256: f.hash, FileLength: &f.size, Width: proto.Uint32(640), Height: proto.Uint32(480), MediaKey: f.key,
		FileEncSHA256: f.encHash, DirectPath: &f.path, JPEGThumbnail: []byte("small")}}
}

// Document is the message for any file.
func (f *upload) Document(name string) *waE2E.Message {
	return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{Mimetype: proto.String("application/pdf"), FileName: &name,
		FileSHA256: f.hash, FileLength: &f.size, MediaKey: f.key, FileEncSHA256: f.encHash, DirectPath: &f.path}}
}

// Forget deletes all files on the media server. The phone still has them.
func (s *Server) Forget() {
	s.lock.Lock()
	defer s.lock.Unlock()
	clear(s.files)
}

// openRequest is how the phone reads that a client wants a file again. The
// client has to show that it knows the key.
func openRequest(id string, key []byte, node *waBinary.Node) error {
	gcm, err := retryCipher(key)
	if err != nil {
		return err
	}
	text, _ := node.GetChildByTag("encrypt", "enc_p").Content.([]byte)
	iv, _ := node.GetChildByTag("encrypt", "enc_iv").Content.([]byte)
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
	return nil
}

func retryCipher(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(hkdfutil.SHA256(key, nil, []byte("WhatsApp Media Retry Notification"), 32))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// uploadFile is what the phone does when a client misses the file of a message.
func (s *Server) uploadFile(ctx context.Context, id string, node *waBinary.Node) error {
	about, ok := node.GetOptionalChildByTag("rmr")
	if !ok || node.Attrs["to"] != s.me.pn.ToNonAD() {
		return fmt.Errorf("the client asks nobody for the file of %s", id)
	}
	chat, _ := about.Attrs["jid"].(types.JID)
	if chat.IsEmpty() {
		return fmt.Errorf("the client does not say in which chat %s is", id)
	}
	s.lock.Lock()
	defer s.lock.Unlock()
	for _, file := range s.kept {
		if openRequest(id, file.key, node) != nil {
			continue
		}
		path := s.store(file.word, file.encHash, file.data)
		plain, err := proto.Marshal(&waMmsRetry.MediaRetryNotification{StanzaID: &id, DirectPath: &path,
			Result: waMmsRetry.MediaRetryNotification_SUCCESS.Enum()})
		if err != nil {
			return err
		}
		gcm, err := retryCipher(file.key)
		if err != nil {
			return err
		}
		iv := make([]byte, gcm.NonceSize())
		_, _ = rand.Read(iv) // it never fails
		answer := waBinary.Node{Tag: "notification", Attrs: waBinary.Attrs{"from": s.me.pn.ToNonAD(), "type": "mediaretry", "id": id, "t": time.Now().Unix()},
			Content: []waBinary.Node{{Tag: "encrypt", Content: []waBinary.Node{{Tag: "enc_p", Content: gcm.Seal(nil, iv, plain, []byte(id))},
				{Tag: "enc_iv", Content: iv}}}, about}}
		if s.online == nil {
			return nil
		}
		return s.online.WriteNode(ctx, answer)
	}
	return fmt.Errorf("the phone has no file for %s", id)
}

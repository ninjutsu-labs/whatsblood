package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"image"
	_ "image/png" // screenshots are PNG files
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/liyue201/goqr"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waE2E"
)

const maxControlBody = 32 << 20

// Ten years in seconds.
const maxAhead = 10 * 366 * 24 * 3600

// readQRImage finds the QR code in a PNG picture and returns its text.
func readQRImage(data []byte) (string, error) {
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	found, err := goqr.Recognize(picture)
	if err != nil || len(found) == 0 {
		return "", errors.New("there is no readable QR code in the picture")
	}
	return string(found[0].Payload), nil
}

// controlHandler lets a test script play the person with the phone.
func controlHandler(s *Server) http.Handler {
	mux := http.NewServeMux()
	post := func(path string, do func(body []byte) error) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			// A browser always sends this, a test script never does: web pages must not use the phone.
			if r.Header.Get("Origin") != "" {
				http.Error(w, "web pages are not allowed here", http.StatusForbidden)
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxControlBody))
			if err == nil {
				err = do(body)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			_, _ = io.WriteString(w, "ok\n")
		})
	}
	post("/scan", func(body []byte) error { return s.Scan(string(bytes.TrimSpace(body))) })
	post("/scan-image", func(body []byte) error {
		text, err := readQRImage(body)
		if err != nil {
			return err
		}
		return s.Scan(text)
	})
	// The next scan does not link.
	post("/ask-passkey", func([]byte) error { s.AnswerScans(s.passkeyRequest()); return nil })
	post("/phone-cannot-link", func([]byte) error { s.AnswerScans(phoneTooOld()); return nil })
	post("/new-codes", func([]byte) error { return s.SayWhileLinking(s.newCodesRequest()) })
	post("/community", func([]byte) error { s.StartCommunity(); return nil })
	post("/unlink", func([]byte) error { return s.Unlink() })
	post("/use-prekeys", func(body []byte) error {
		left, err := strconv.Atoi(string(bytes.TrimSpace(body)))
		if err != nil {
			return err
		}
		return s.UsePreKeys(left)
	})
	post("/send-from-phone", func(body []byte) error {
		text := string(body)
		return s.SendFromPhone(&waE2E.Message{Conversation: &text})
	})
	post("/send", func(body []byte) error { return s.SendText(string(body)) })
	// One object of attributes for each of the next logins. An empty one lets the client in and ends the line.
	post("/refuse-login", func(body []byte) error {
		var answers []waBinary.Attrs
		if err := json.Unmarshal(body, &answers); err != nil {
			return err
		}
		s.RefuseLogins(answers...)
		return nil
	})
	// How many seconds the clock of the server is ahead.
	post("/clock", func(body []byte) error {
		ahead, err := strconv.Atoi(string(bytes.TrimSpace(body)))
		if err != nil {
			return err
		}
		if ahead < -maxAhead || ahead > maxAhead {
			return errors.New("at most ten years")
		}
		return s.SetClock(time.Duration(ahead) * time.Second)
	})
	post("/past", func(body []byte) error {
		var ask struct{ Count, Chats, Parts int }
		if err := json.Unmarshal(body, &ask); err != nil {
			return err
		}
		if err := few(ask.Count, ask.Chats); err != nil || ask.Parts < 1 || ask.Parts > 100 {
			return cmp.Or(err, errors.New("between 1 and 100 parts"))
		}
		return s.SendPast(Past{Count: ask.Count, Chats: ask.Chats, Start: time.Now().Unix() - int64(ask.Count)*60}, ask.Parts)
	})
	// Only while the client is away.
	post("/pile-up", func(body []byte) error {
		var ask struct{ Count, Chats int }
		if err := json.Unmarshal(body, &ask); err != nil {
			return err
		}
		if err := few(ask.Count, ask.Chats); err != nil {
			return err
		}
		_, err := s.PileUp(ask.Count, ask.Chats, time.Now().Unix()-int64(ask.Count))
		return err
	})
	post("/restart", func([]byte) error { return s.Restart() })
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.State())
	})
	return mux
}

// few keeps a wrong number in a script from filling the memory.
func few(count, chats int) error {
	if count < 1 || count > 500_000 || chats < 1 || chats > 5_000 {
		return errors.New("between 1 and 500000 messages in 1 to 5000 chats")
	}
	return nil
}

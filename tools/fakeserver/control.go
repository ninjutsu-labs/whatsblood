package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	_ "image/png" // screenshots are PNG files
	"io"
	"net/http"
	"strconv"

	"github.com/liyue201/goqr"

	"go.mau.fi/whatsmeow/proto/waE2E"
)

const maxControlBody = 32 << 20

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
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.State())
	})
	return mux
}

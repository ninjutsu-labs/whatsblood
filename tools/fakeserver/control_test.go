package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

func post(t *testing.T, address string, body []byte) (int, string) {
	t.Helper()
	answer, err := http.Post(address, "application/octet-stream", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	text, err := io.ReadAll(answer.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer.StatusCode, strings.TrimSpace(string(text))
}

// The whole way, as a script does it: picture of the QR code, then a message.
func TestControlScansPictureAndSends(t *testing.T) {
	s := startServer(t, NoFault)
	control := httptest.NewServer(controlHandler(s))
	t.Cleanup(control.Close)
	m := newMeow(t, s)
	qr := showQR(t, s, m)

	matrix, err := qrcode.NewQRCodeWriter().Encode(qr, gozxing.BarcodeFormat_QR_CODE, 400, 400, nil)
	if err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err = png.Encode(&picture, matrix); err != nil {
		t.Fatal(err)
	}
	if code, text := post(t, control.URL+"/scan-image", []byte("not a picture")); code != http.StatusConflict {
		t.Errorf("a broken picture gives %d %q", code, text)
	}
	if code, text := post(t, control.URL+"/scan-image", picture.Bytes()); code != http.StatusOK {
		t.Fatalf("scan gives %d %q", code, text)
	}
	receive(t, "the login", m.ready)
	waitFor(t, s, "the ready phase", inPhase("ready"))
	if code, text := post(t, control.URL+"/send", []byte("through the control port")); code != http.StatusOK {
		t.Fatalf("send gives %d %q", code, text)
	}
	if got := receive(t, "the message", m.messages); got != "Mina: through the control port" {
		t.Errorf("got %q", got)
	}
	waitFor(t, s, "the receipt", func(st State) bool { return len(st.Delivered) == 1 })
	answer, err := http.Get(control.URL + "/state")
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	var st State
	if err = json.NewDecoder(answer.Body).Decode(&st); err != nil || st.Phase != "ready" || len(st.Delivered) != 1 {
		t.Errorf("state is %+v, error %v", st, err)
	}
	if code, text := post(t, control.URL+"/scan", []byte(qr)); code != http.StatusConflict || text != "a client is linked already" {
		t.Errorf("a second scan gives %d %q", code, text)
	}
}

func TestCommandListensOnLoopbackOnlyAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- run(ctx, nil, in, io.Discard) }()
	var line ready
	if err := json.NewDecoder(out).Decode(&line); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{line.WS, line.Control} {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() != "127.0.0.1" {
			t.Errorf("listens on %q (%v), want 127.0.0.1", address, err)
		}
	}
	if len(line.RootKey) != 64 {
		t.Errorf("root key %q is not 64 hex digits", line.RootKey)
	}
	cancel()
	if err := receive(t, "the command to stop", done); err != nil {
		t.Error(err)
	}
}

func TestCommandRefusesBadStart(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := strconv.Itoa(taken.Addr().(*net.TCPAddr).Port)
	wantError(t, run(t.Context(), []string{"-port", port}, io.Discard, io.Discard), port)
	wantError(t, run(t.Context(), []string{"-control-port", port}, io.Discard, io.Discard), port)
	wantError(t, run(t.Context(), []string{"-fault", "sulk"}, io.Discard, io.Discard), "unknown fault")
}

func TestWebPagesAreRefused(t *testing.T) {
	s := startServer(t, NoFault)
	control := httptest.NewServer(controlHandler(s))
	t.Cleanup(control.Close)
	for _, path := range []string{"/send", "/scan", "/scan-image"} {
		request, err := http.NewRequest(http.MethodPost, control.URL+path, strings.NewReader("hello"))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", "https://example.org")
		answer, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = answer.Body.Close()
		if answer.StatusCode != http.StatusForbidden {
			t.Errorf("%s from a web page gives %d", path, answer.StatusCode)
		}
	}
	for origin, want := range map[string]bool{"https://example.org": false, "https://web.whatsapp.com": true} {
		ws, _, err := websocket.Dial(t.Context(), s.URL(), &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
		if (err == nil) != want {
			t.Errorf("a websocket from %s: %v", origin, err)
		}
		if err == nil {
			_ = ws.CloseNow()
		}
	}
}

// What a script may ask for has limits, and a wrong number says so.
func TestControlTakesOrdersWithinLimits(t *testing.T) {
	s := startServer(t, NoFault)
	control := httptest.NewServer(controlHandler(s))
	t.Cleanup(control.Close)
	linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	waitFor(t, s, "the ready phase", inPhase("ready"))
	for _, order := range []struct {
		path, body string
		want       int
	}{
		{"/refuse-login", "405", http.StatusConflict},
		{"/refuse-login", "[]", http.StatusOK},
		{"/clock", "soon", http.StatusConflict},
		{"/clock", "9999999999999", http.StatusConflict},
		{"/clock", "-9999999999999", http.StatusConflict},
		{"/clock", "60", http.StatusOK},
		{"/past", `{"count": 0, "chats": 1, "parts": 1}`, http.StatusConflict},
		{"/past", `{"count": 500001, "chats": 1, "parts": 1}`, http.StatusConflict},
		{"/past", `{"count": 10, "chats": 5001, "parts": 1}`, http.StatusConflict},
		{"/past", `{"count": 10, "chats": 2, "parts": 101}`, http.StatusConflict},
		{"/past", `{"count": 10, "chats": 2, "parts": 1}`, http.StatusOK},
		{"/pile-up", `{"count": 0, "chats": 1}`, http.StatusConflict},
		// The client is there, so nothing can wait for it.
		{"/pile-up", `{"count": 3, "chats": 1}`, http.StatusConflict},
		{"/restart", "", http.StatusOK},
	} {
		if code, text := post(t, control.URL+order.path, []byte(order.body)); code != order.want {
			t.Errorf("%s with %q gives %d %q", order.path, order.body, code, text)
		}
	}
}

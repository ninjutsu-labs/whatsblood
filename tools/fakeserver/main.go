// Command fakeserver plays WhatsApp's server, a phone and one contact, for
// tests without an account. It listens on 127.0.0.1 only.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
)

// ready is the line the command prints when both ports are open.
type ready struct {
	WS      string `json:"ws"`
	Control string `json:"control"`
	RootKey string `json:"root_key"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakeserver:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("fakeserver", flag.ContinueOnError)
	flags.SetOutput(stderr)
	port := flags.Int("port", 0, "port for the WhatsApp client, 0 picks a free one")
	controlPort := flags.Int("control-port", 0, "port for the test script, 0 picks a free one")
	fault := flags.String("fault", "", "misbehave: wrong-root, changed-message or repeated-message")
	what := flags.String("print", "", "print Blood code and stop: signal, nodes, qr or proto-vectors (test data), tokens, or proto")
	verbose := flags.Bool("v", false, "log every node the client sends")
	if err := flags.Parse(args); err != nil {
		return err
	}
	switch *what {
	case "":
	case "signal":
		return writeSignalVectors(ctx, stdout)
	case "nodes":
		return writeNodeVectors(stdout)
	case "qr":
		return writeQRVectors(stdout)
	case "tokens":
		return writeTokens(stdout)
	case "proto":
		return writeProto(stdout, wanted)
	case "proto-vectors":
		return writeProtoVectors(stdout, wanted)
	default:
		return fmt.Errorf("nothing called %q to print", *what)
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	s, err := NewServer(Options{Port: *port, Fault: Fault(*fault),
		Log: slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))})
	if err != nil {
		return err
	}
	defer s.Close()
	listen, err := listenLocal(*controlPort)
	if err != nil {
		return err
	}
	control := &http.Server{Handler: controlHandler(s), ReadHeaderTimeout: stepTimeout}
	broken := make(chan error, 1)
	go func() { broken <- control.Serve(listen) }()
	defer func() { _ = control.Close() }()

	root := s.RootKey()
	err = json.NewEncoder(stdout).Encode(ready{
		WS: s.URL(), Control: "http://" + listen.Addr().String(), RootKey: hex.EncodeToString(root[:])})
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return nil
	case err = <-broken:
		return err
	}
}

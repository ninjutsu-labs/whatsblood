package main

import (
	"bytes"
	"context"
	"crypto/cipher"
	"errors"
	"fmt"
	"sync"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/socket"
)

// errBadFrame means a frame did not decrypt: it was changed, repeated or left
// out. The server ends the connection then, as the counters no longer match.
var errBadFrame = errors.New("frame refused")

// frames cuts the websocket's byte stream into length-prefixed frames. A frame
// may be spread over several websocket messages, and one may hold several.
type frames struct {
	ws  *websocket.Conn
	buf []byte
}

func (f *frames) need(ctx context.Context, n int) error {
	for len(f.buf) < n {
		kind, data, err := f.ws.Read(ctx)
		if err != nil {
			return err
		} else if kind != websocket.MessageBinary {
			return fmt.Errorf("unexpected websocket message type %v", kind)
		}
		f.buf = append(f.buf, data...)
	}
	return nil
}

func (f *frames) readHeader(ctx context.Context) error {
	size := len(socket.WAConnHeader)
	if err := f.need(ctx, size); err != nil {
		return err
	}
	if !bytes.Equal(f.buf[:size], socket.WAConnHeader) {
		return fmt.Errorf("unknown connection header %x", f.buf[:size])
	}
	f.buf = f.buf[size:]
	return nil
}

func (f *frames) readFrame(ctx context.Context) ([]byte, error) {
	if err := f.need(ctx, socket.FrameLengthSize); err != nil {
		return nil, err
	}
	size := socket.FrameLengthSize + int(f.buf[0])<<16 + int(f.buf[1])<<8 + int(f.buf[2])
	if err := f.need(ctx, size); err != nil {
		return nil, err
	}
	frame := bytes.Clone(f.buf[socket.FrameLengthSize:size])
	f.buf = f.buf[size:]
	return frame, nil
}

func appendFrame(out, data []byte) []byte {
	out = append(out, byte(len(data)>>16), byte(len(data)>>8), byte(len(data)))
	return append(out, data...)
}

func (f *frames) writeFrame(ctx context.Context, data []byte) error {
	if len(data) >= socket.FrameMaxSize {
		return socket.ErrFrameTooLarge
	}
	return f.ws.Write(ctx, websocket.MessageBinary, appendFrame(nil, data))
}

func (f *frames) readProto(ctx context.Context, m proto.Message) error {
	data, err := f.readFrame(ctx)
	if err != nil {
		return err
	}
	return proto.Unmarshal(data, m)
}

func (f *frames) writeProto(ctx context.Context, m proto.Message) error {
	data, err := proto.Marshal(m)
	if err != nil {
		return err
	}
	return f.writeFrame(ctx, data)
}

// noiseConn carries encrypted nodes after the handshake. One goroutine reads;
// any may write.
type noiseConn struct {
	frames       *frames
	read, write  cipher.AEAD
	readCounter  uint32
	writeLock    sync.Mutex
	writeCounter uint32
}

// ReadNode returns the client's next node, or errBadFrame.
func (c *noiseConn) ReadNode(ctx context.Context) (*waBinary.Node, error) {
	frame, err := c.frames.readFrame(ctx)
	if err != nil {
		return nil, err
	}
	plain, err := c.read.Open(nil, noiseIV(c.readCounter), frame, nil)
	if err != nil || len(plain) == 0 {
		return nil, errBadFrame
	}
	c.readCounter++
	data, err := waBinary.Unpack(plain)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errBadFrame, err)
	}
	return waBinary.Unmarshal(data)
}

// seal encrypts nodes, in order, into frames.
func (c *noiseConn) seal(nodes ...waBinary.Node) ([][]byte, error) {
	var out [][]byte
	for _, node := range nodes {
		data, err := waBinary.Marshal(node)
		if err != nil {
			return nil, err
		}
		out = append(out, c.write.Seal(nil, noiseIV(c.writeCounter), data, nil))
		c.writeCounter++
	}
	return out, nil
}

// WriteNode encrypts and sends one node.
func (c *noiseConn) WriteNode(ctx context.Context, node waBinary.Node) error {
	c.writeLock.Lock()
	defer c.writeLock.Unlock()
	sealed, err := c.seal(node)
	if err != nil {
		return err
	}
	return c.frames.writeFrame(ctx, sealed[0])
}

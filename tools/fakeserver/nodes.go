package main

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/binary/token"
	"go.mau.fi/whatsmeow/types"
)

// writeTokens prints whatsmeow's token lists for libs/wb_protocol.
func writeTokens(w io.Writer) error {
	code := map[string]int{}
	var double []string
	for dict, tokens := range token.DoubleByteTokens {
		if len(tokens) != 256 {
			return fmt.Errorf("dictionary %d has %d tokens, not 256", dict, len(tokens))
		}
		for i, text := range tokens {
			double = append(double, text)
			code[text] = 256 + dict*256 + i
		}
	}
	for i, text := range token.SingleByteTokens {
		code[text] = i
	}
	delete(code, "")
	sorted := slices.SortedFunc(maps.Keys(code), func(a, b string) int { return cmp.Compare(a, b) })

	fmt.Fprint(w, `// Copyright (c) 2021 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// The lists are from whatsmeow, binary/token/token.go at commit 64f7de68a738.
// Made by `+"`go run . -print tokens`"+` in tools/fakeserver. Do not edit.
//
// One entry looks like a Google API key. It is no secret of ours: it is a word in WhatsApp's own list,
// the same for everybody, and nodes are misread without it.

/// Words that WhatsApp's node format writes as one or two bytes, version 3 of the lists.
namespace wb_protocol

`)
	list := func(name string, tokens []string) {
		fmt.Fprintf(w, "priv const %s: [str; %d] = [\n", name, len(tokens))
		for row := range slices.Chunk(tokens, 8) {
			quoted := make([]string, len(row))
			for i, text := range row {
				quoted[i] = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `$$`).Replace(text) + `"`
			}
			fmt.Fprintf(w, "    %s,\n", strings.Join(quoted, ", "))
		}
		fmt.Fprint(w, "]\n\n")
	}
	list("SINGLE_TOKENS", token.SingleByteTokens[:])
	list("DOUBLE_TOKENS", double)
	fmt.Fprintf(w, "/// All tokens in alphabetical order, to search in: below 256 a single one, from there on double ones.\n")
	fmt.Fprintf(w, "priv const SORTED_TOKENS: [u16; %d] = [\n", len(sorted))
	for row := range slices.Chunk(sorted, 16) {
		codes := make([]string, len(row))
		for i, text := range row {
			codes[i] = fmt.Sprint(code[text])
		}
		fmt.Fprintf(w, "    %s,\n", strings.Join(codes, ", "))
	}
	_, err := fmt.Fprintln(w, "]")
	return err
}

// nodeText writes a node the way libs/wb_protocol does, attributes sorted.
func nodeText(n waBinary.Node) string {
	out := "<" + n.Tag
	for _, key := range slices.Sorted(maps.Keys(n.Attrs)) {
		value := n.Attrs[key]
		if jid, ok := value.(types.JID); ok {
			value = fmt.Sprintf("%s:%d.%d.%d@%s", jid.User, jid.Device, jid.RawAgent, jid.Integrator, jid.Server)
		}
		out += fmt.Sprintf(" %s='%v'", key, value)
	}
	switch content := n.Content.(type) {
	case []byte:
		out += fmt.Sprintf(">%x</%s>", content, n.Tag)
	case []waBinary.Node:
		out += ">"
		for _, child := range content {
			out += nodeText(child)
		}
		out += "</" + n.Tag + ">"
	default:
		out += "/>"
	}
	return out
}

// writeNodeVectors has whatsmeow encode nodes of every kind.
func writeNodeVectors(w io.Writer) error {
	many := make([]waBinary.Node, 300)
	for i := range many {
		many[i] = waBinary.Node{Tag: "ref"}
	}
	group := types.JID{User: "15550100002-1400000000", Server: types.GroupServer}
	nodes := []waBinary.Node{
		{Tag: "success"},
		{Tag: "iq", Attrs: waBinary.Attrs{"to": types.ServerJID, "type": "get", "id": "FAKE1", "xmlns": "encrypt"},
			Content: []waBinary.Node{{Tag: "count"}}},
		{Tag: "message", Attrs: waBinary.Attrs{"from": minaLID, "participant": minaPN, "to": group, "t": "1735689600"},
			Content: []waBinary.Node{{Tag: "enc", Attrs: waBinary.Attrs{"v": "2", "type": "pkmsg"}, Content: stream("enc", 40)}}},
		{Tag: "device", Attrs: waBinary.Attrs{"jid": devicePN, "lid": deviceLID}},
		{Tag: "hosted", Attrs: waBinary.Attrs{"a": types.JID{User: "1", Device: 99, Server: types.HostedServer},
			"b": types.JID{User: "2", Device: 1, Server: types.HostedLIDServer}}},
		{Tag: "other", Attrs: waBinary.Attrs{"a": types.JID{User: "55", Device: 300, Server: types.MessengerServer},
			"b": types.JID{User: "66", Device: 7, Integrator: 513, Server: types.InteropServer}}},
		{Tag: "packed", Attrs: waBinary.Attrs{"odd": "123", "even": "12.3-4", "hex": "3EB0C7", "oddhex": "3EB0C", "no": "3eb0c7",
			"long": strings.Repeat("7", 127), "longer": strings.Repeat("7", 128)}},
		{Tag: "words", Attrs: waBinary.Attrs{"read-self": "ptt_playback_speed_enabled", "umlaut": "Grüße 👋"}},
		{Tag: "bytes", Content: []byte{}},
		{Tag: "bytes", Content: stream("255", 255)},
		{Tag: "bytes", Content: stream("256", 256)},
		{Tag: "list", Content: many},
	}
	fmt.Fprint(w, "// Made by `go run . -print nodes` in tools/fakeserver. Do not edit.\nnamespace wb_protocol\n\n")
	fmt.Fprintf(w, "/// A node as text, and as whatsmeow writes it. The last one is compressed.\npriv const NODE_VECTORS: [[str; 2]; %d] = [\n", len(nodes)+1)
	var last []byte
	for _, node := range nodes {
		data, err := waBinary.Marshal(node)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "    [\"%s\", \"%x\"],\n", nodeText(node), data)
		last = data
	}
	var packed bytes.Buffer
	packer := zlib.NewWriter(&packed)
	if _, err := packer.Write(last[1:]); err != nil {
		return err
	} else if err = packer.Close(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "    [\"%s\", \"02%x\"],\n]\n", nodeText(nodes[len(nodes)-1]), packed.Bytes())
	return err
}

// What the real server says while linking, as whatsmeow reads it. Nobody of us
// has seen it say so.

func (s *Server) whileLinking(kind, child string, content any) waBinary.Node {
	return waBinary.Node{
		Tag:     "notification",
		Attrs:   waBinary.Attrs{"from": types.ServerJID, "type": kind, "id": s.newID(), "t": time.Now().Unix()},
		Content: []waBinary.Node{{Tag: child, Content: content}},
	}
}

func (s *Server) passkeyRequest() waBinary.Node {
	return s.whileLinking("passkey_prologue_request", "passkey_request_options", []byte(`{"challenge":"AAAA","rpId":"example.org"}`))
}

func (s *Server) newCodesRequest() waBinary.Node {
	return s.whileLinking("companion_reg_refresh", "pair-device-rotate-qr", nil)
}

func phoneTooOld() waBinary.Node {
	return waBinary.Node{Tag: "ib", Attrs: waBinary.Attrs{"from": types.ServerJID}, Content: []waBinary.Node{{Tag: "downgrade_webclient"}}}
}

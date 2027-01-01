package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	_ "go.mau.fi/whatsmeow/proto/waCommonParameterised"
)

// The committed files are exactly what the tool writes, so nobody edits them by hand.
func TestSchemaIsCurrent(t *testing.T) {
	for file, write := range map[string]func(*bytes.Buffer) error{
		"whatsapp.proto":        func(b *bytes.Buffer) error { return writeProto(b, wanted) },
		"../schema_tests.blood": func(b *bytes.Buffer) error { return writeProtoVectors(b, wanted) },
	} {
		var got bytes.Buffer
		if err := write(&got); err != nil {
			t.Fatal(file, err)
		}
		have, err := os.ReadFile("../../libs/wb_protocol/schema/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(have, got.Bytes()) {
			t.Errorf("%s is not what the tool writes now", file)
		}
	}
}

func TestPickRefusesMistakes(t *testing.T) {
	const key = "WACommon.MessageKey: remoteJID"
	for name, c := range map[string]struct{ list, want string }{
		"unknown message": {"WACommon.Nobody: ID", "no message WACommon.Nobody"},
		"unknown field":   {"WACommon.MessageKey: nothing", "has no field nothing"},
		"type not picked": {"WAWebProtobufsE2E.ReactionMessage: key", "needs WACommon.MessageKey"},
		"twice":           {key + "\n" + key, "twice"},
		"same short name": {key + "\nWACommonParameterised.MessageKey: remoteJID", "two messages called MessageKey"},
		"parent missing":  {"WACompanionReg.DeviceProps.AppVersion: primary", "needs its parent"},
		"no fields":       {"WACommon.MessageKey", "needs a colon"},
	} {
		t.Run(name, func(t *testing.T) {
			err := writeProto(&bytes.Buffer{}, c.list)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// What proto3 does differently has to be written out.
func TestPickKeepsTheWireFormat(t *testing.T) {
	var b bytes.Buffer
	err := writeProto(&b, "WACompanionReg.DeviceProps: platformType\nWAWebProtobufsE2E.ContextInfo: mentionedJID\nWAWebProtobufsE2E.AppStateSyncKeyFingerprint: deviceIndexes rawID")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"optional int32 platformType = 3;", "repeated string mentionedJID = 15;",
		"optional uint32 rawID = 1;", "repeated uint32 deviceIndexes = 3",
	} {
		if !strings.Contains(b.String(), line) {
			t.Errorf("no %q in\n%s", line, b.String())
		}
	}
}

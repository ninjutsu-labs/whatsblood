package main

import (
	_ "embed"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	// Each of these registers its message types.
	_ "go.mau.fi/whatsmeow/proto/waAdv"
	_ "go.mau.fi/whatsmeow/proto/waCert"
	_ "go.mau.fi/whatsmeow/proto/waCommon"
	_ "go.mau.fi/whatsmeow/proto/waCompanionReg"
	_ "go.mau.fi/whatsmeow/proto/waE2E"
	_ "go.mau.fi/whatsmeow/proto/waHistorySync"
	_ "go.mau.fi/whatsmeow/proto/waMmsRetry"
	_ "go.mau.fi/whatsmeow/proto/waServerSync"
	_ "go.mau.fi/whatsmeow/proto/waSyncAction"
	_ "go.mau.fi/whatsmeow/proto/waWa6"
	_ "go.mau.fi/whatsmeow/proto/waWeb"
)

//go:embed wanted.txt
var wanted string

// picked is one message type with the fields we use, sorted by number.
type picked struct {
	protoreflect.MessageDescriptor
	fields []protoreflect.FieldDescriptor
}

// pick reads a list like wanted.txt: a full message name, a colon, and field names.
func pick(list string) ([]picked, error) {
	var all []picked
	known := map[protoreflect.FullName]bool{}
	short := map[protoreflect.Name]bool{}
	for line := range strings.Lines(list) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, names, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("%q needs a colon", line)
		}
		found, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
		if err != nil {
			return nil, fmt.Errorf("whatsmeow has no message %s: %w", name, err)
		}
		message, ok := found.(protoreflect.MessageDescriptor)
		if !ok {
			return nil, fmt.Errorf("whatsmeow has no message %s, it is something else", name)
		}
		if known[message.FullName()] {
			return nil, fmt.Errorf("%s is there twice", name)
		}
		known[message.FullName()] = true
		if parent, nested := message.Parent().(protoreflect.MessageDescriptor); nested {
			if !known[parent.FullName()] {
				return nil, fmt.Errorf("%s needs its parent above it", name)
			}
		} else if short[message.Name()] {
			return nil, fmt.Errorf("two messages called %s", message.Name())
		} else {
			short[message.Name()] = true
		}
		one := picked{MessageDescriptor: message}
		for _, field := range strings.Fields(names) {
			f := message.Fields().ByName(protoreflect.Name(field))
			if f == nil {
				return nil, fmt.Errorf("%s has no field %s", name, field)
			}
			if slices.Contains(one.fields, f) {
				return nil, fmt.Errorf("%s has %s twice", name, field)
			}
			one.fields = append(one.fields, f)
		}
		slices.SortFunc(one.fields, func(a, b protoreflect.FieldDescriptor) int { return int(a.Number() - b.Number()) })
		all = append(all, one)
	}
	for _, m := range all {
		for _, f := range m.fields {
			if f.Message() != nil && !known[f.Message().FullName()] {
				return nil, fmt.Errorf("%s.%s needs %s", m.FullName(), f.Name(), f.Message().FullName())
			}
		}
	}
	return all, nil
}

// localName is the name without the package, which is how our one file calls a message.
func localName(m protoreflect.MessageDescriptor) string {
	return strings.TrimPrefix(string(m.FullName()), string(m.ParentFile().Package())+".")
}

// writeProto prints the picked messages as one proto3 file. Every field keeps its number and its
// meaning on the wire: "not there" stays different from 0, and unknown enum values survive.
func writeProto(w io.Writer, list string) error {
	all, err := pick(list)
	if err != nil {
		return err
	}
	fmt.Fprint(w, `// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// The parts we use of whatsmeow's proto/ folder at commit 64f7de68a738, changed from proto2 to
// proto3. Made by `+"`go run . -print proto`"+` in tools/fakeserver from wanted.txt. Do not edit.
syntax = "proto3";
package wb_protocol.schema;
`)
	for _, m := range all {
		if _, nested := m.Parent().(protoreflect.MessageDescriptor); !nested {
			fmt.Fprintln(w)
			writeMessage(w, all, m, "")
		}
	}
	return nil
}

func writeMessage(w io.Writer, all []picked, m picked, indent string) {
	fmt.Fprintf(w, "%smessage %s {\n", indent, m.Name())
	for _, child := range all {
		if child.Parent().FullName() == m.FullName() {
			writeMessage(w, all, child, indent+"  ")
		}
	}
	for _, f := range m.fields {
		kind := f.Kind().String()
		switch {
		case f.Message() != nil:
			kind = localName(f.Message())
		case f.Enum() != nil:
			kind = "int32"
		}
		label, option := "optional", ""
		if f.IsList() {
			label = "repeated"
			// proto3 packs numbers by itself, proto2 does not.
			if f.Message() == nil && f.Kind() != protoreflect.StringKind && f.Kind() != protoreflect.BytesKind && !f.IsPacked() {
				option = " [packed = false]"
			}
		}
		fmt.Fprintf(w, "%s  %s %s %s = %d%s;\n", indent, label, kind, f.Name(), f.Number(), option)
	}
	fmt.Fprintf(w, "%s}\n", indent)
}

// writeProtoVectors prints a Blood test for every picked message: what whatsmeow writes, Blood must
// read and write again without losing a byte, although it throws away fields that it does not know.
// A number read and written in the same wrong way would pass that, so the numbers are compared too.
func writeProtoVectors(w io.Writer, list string) error {
	all, err := pick(list)
	if err != nil {
		return err
	}
	fields := map[protoreflect.FullName][]protoreflect.FieldDescriptor{}
	for _, m := range all {
		fields[m.FullName()] = m.fields
	}
	fmt.Fprint(w, "// Made by `go run . -print proto-vectors` in tools/fakeserver. Do not edit.\nnamespace wb_protocol\n")
	for _, m := range all {
		kind, err := protoregistry.GlobalTypes.FindMessageByName(m.FullName())
		if err != nil {
			return err
		}
		name := strings.ReplaceAll(localName(m), ".", "_")
		fmt.Fprintf(w, "\ntest \"%s is the same on both sides\" {\n", name)
		for _, full := range []bool{true, false} {
			message := kind.New()
			fill(message, fields, full, 2)
			// Some required fields are not picked.
			data, err := proto.MarshalOptions{Deterministic: true, AllowPartial: true}.Marshal(message.Interface())
			if err != nil {
				return err
			}
			which := "zero"
			if full {
				which = "full"
			}
			fmt.Fprintf(w, "    let %s = schema.%s.decode(unhex(\"%x\"), proto.Options { discard_unknown: true })?\n", which, name, data)
			fmt.Fprintf(w, "    assert %s.encode().eq(unhex(\"%x\"))\n", which, data)
			for _, f := range m.fields {
				if number := literal(f, sample(f, full)); number != "" && !f.IsList() {
					fmt.Fprintf(w, "    assert %s.%s == .Some(%s)\n", which, fieldName(f), number)
				}
			}
		}
		fmt.Fprintln(w, "}")
	}
	return nil
}

// fieldName is the field's name in Blood, where some words are taken.
func fieldName(f protoreflect.FieldDescriptor) string {
	if f.Name() == "type" {
		return "r#type"
	}
	return string(f.Name())
}

// literal is a number or a yes or no as Blood code, and nothing for the other kinds.
func literal(f protoreflect.FieldDescriptor, v protoreflect.Value) string {
	switch f.Kind() {
	case protoreflect.StringKind, protoreflect.BytesKind, protoreflect.MessageKind:
		return ""
	case protoreflect.DoubleKind:
		return strconv.FormatFloat(v.Float(), 'f', 2, 64)
	}
	return v.String()
}

// fill sets every picked field, to a telling value or to zero, and goes `depth` messages down.
func fill(m protoreflect.Message, fields map[protoreflect.FullName][]protoreflect.FieldDescriptor, full bool, depth int) {
	for _, f := range fields[m.Descriptor().FullName()] {
		if f.Message() != nil && depth == 0 {
			continue
		}
		if f.IsList() {
			list := m.Mutable(f).List()
			for range 2 {
				if f.Message() != nil {
					one := list.NewElement()
					fill(one.Message(), fields, full, depth-1)
					list.Append(one)
				} else {
					list.Append(sample(f, full))
				}
			}
		} else if f.Message() != nil {
			fill(m.Mutable(f).Message(), fields, full, depth-1)
		} else {
			m.Set(f, sample(f, full))
		}
	}
}

// sample is a value that tells when a number is cut off or a sign is lost, or zero.
func sample(f protoreflect.FieldDescriptor, full bool) protoreflect.Value {
	n := int64(0)
	if full {
		n = int64(f.Number())
	}
	switch f.Kind() {
	case protoreflect.MessageKind:
		return protoreflect.Value{}
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(full)
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(protoreflect.EnumNumber(n * 1000))
	case protoreflect.StringKind:
		return protoreflect.ValueOfString(strings.Repeat("ä", int(n%4)))
	case protoreflect.BytesKind:
		return protoreflect.ValueOfBytes(stream(string(f.FullName()), int(n%5)))
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return protoreflect.ValueOfInt32(int32(-n))
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return protoreflect.ValueOfInt64(-n << 40)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return protoreflect.ValueOfUint32(uint32(n) << 24)
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return protoreflect.ValueOfUint64(uint64(n) << 50)
	case protoreflect.DoubleKind:
		return protoreflect.ValueOfFloat64(float64(-n) * 1.25)
	default:
		panic("no sample for " + f.Kind().String())
	}
}

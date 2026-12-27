// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// asyncAPIFile is the AsyncAPI document of a catalog, in its schema folder.
const asyncAPIFile = "koecode.asyncapi.yaml"

// The AsyncAPI document is written by hand except for its generated sections:
// the lists that name every message. Each one sits between two comment lines,
//
//	# koegen:begin <section> [channel]
//	# koegen:end
//
// and koegen rewrites what is between them, at the indentation of the begin
// line. The sections are:
//
//	channel-messages            the messages of a channel (channels.<ch>.messages)
//	send-messages <channel>     what the engine sends on <channel> (operations.<op>.messages)
//	receive-messages <channel>  what the engine receives on <channel>
//	component-messages          every message of components.messages
const (
	beginMarker = "# koegen:begin "
	endMarker   = "# koegen:end"
)

// asyncChannels are the channels every AsyncAPI document describes: the
// WebSocket over TCP and the one over the Unix socket.
var asyncChannels = []string{"websocketTcp", "websocketUnix"}

// rpcEnvelope are the frames of the rpc envelope. They carry the rpc
// correlation id, and the hand-written rpc operations list them (with the
// reply), so the generated send and receive lists leave them out.
var rpcEnvelope = []string{"rpc", "rpc_result"}

// generateAsyncAPI writes the catalog's AsyncAPI document with its generated
// sections up to date.
func generateAsyncAPI(m *Model) (output, error) {
	b, err := AsyncAPI(m)
	if err != nil {
		return output{}, err
	}
	return output{files: map[string][]byte{schemaFolder + "/" + asyncAPIFile: b}}, nil
}

// AsyncAPI reads the AsyncAPI document of the schema m was loaded from and
// returns it with its generated sections rewritten from m. It fails when a
// marker is wrong or when the result does not describe every message on
// both channels, in the operations of its direction.
func AsyncAPI(m *Model) ([]byte, error) {
	path := filepath.Join(m.Dir, asyncAPIFile)
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out, err := spliceAsyncAPI(m, src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if errs := checkAsyncAPI(m, out); len(errs) > 0 {
		return nil, fmt.Errorf("%s (after generation):\n  %s", path, strings.Join(errs, "\n  "))
	}
	return out, nil
}

// CheckSchema runs every check koegen makes on the catalog in dir, without
// generating code: the loader (conventions and metaschema) and the AsyncAPI
// document, whose generated sections must be up to date. The schema tests
// call it, so that the rules live in one place.
func CheckSchema(dir string) (*Model, error) {
	m, err := Load(dir)
	if err != nil {
		return nil, err
	}
	want, err := AsyncAPI(m)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, asyncAPIFile)
	got, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(got, want) {
		return nil, fmt.Errorf("%s: the generated sections are out of date; run `go run ./cmd/koegen`", path)
	}
	return m, nil
}

// spliceAsyncAPI replaces the content of every generated section of src.
func spliceAsyncAPI(m *Model, src []byte) ([]byte, error) {
	lines := strings.SplitAfter(string(src), "\n")
	var out strings.Builder
	sections := 0
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, endMarker) {
			return nil, fmt.Errorf("line %d: %s without %s", i+1, endMarker, strings.TrimSpace(beginMarker))
		}
		spec, ok := strings.CutPrefix(trimmed, beginMarker)
		if !ok {
			out.WriteString(line)
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		body, err := asyncSection(m, strings.Fields(spec))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		out.WriteString(line)
		end := -1
		for j := i + 1; j < len(lines); j++ {
			t := strings.TrimSpace(lines[j])
			if strings.HasPrefix(t, beginMarker) {
				return nil, fmt.Errorf("line %d: section %q is not closed before line %d", i+1, spec, j+1)
			}
			if t == endMarker {
				end = j
				break
			}
		}
		if end < 0 {
			return nil, fmt.Errorf("line %d: section %q has no %s", i+1, spec, endMarker)
		}
		for _, l := range body {
			out.WriteString(indent + l + "\n")
		}
		out.WriteString(lines[end])
		i = end
		sections++
	}
	if sections == 0 {
		return nil, fmt.Errorf("no generated section (%s<section>)", beginMarker)
	}
	return []byte(out.String()), nil
}

// asyncSection is the content of one generated section, without indentation.
func asyncSection(m *Model, spec []string) ([]string, error) {
	if len(spec) == 0 {
		return nil, fmt.Errorf("generated section without a name")
	}
	name, args := spec[0], spec[1:]
	wantArgs := map[string]int{"channel-messages": 0, "component-messages": 0, "send-messages": 1, "receive-messages": 1}
	n, known := wantArgs[name]
	switch {
	case !known:
		return nil, fmt.Errorf("unknown generated section %q (channel-messages, send-messages, receive-messages, component-messages)", name)
	case len(args) != n:
		return nil, fmt.Errorf("generated section %q takes %d argument(s), got %d", name, n, len(args))
	case n == 1 && !slices.Contains(asyncChannels, args[0]):
		return nil, fmt.Errorf("generated section %q: unknown channel %q (%s)", name, args[0], strings.Join(asyncChannels, ", "))
	}
	var out []string
	switch name {
	case "channel-messages":
		for _, msg := range m.Messages {
			out = append(out, msg.Type+":", "  $ref: '#/components/messages/"+msg.Type+"'")
		}
	case "send-messages", "receive-messages":
		for _, msg := range m.Messages {
			if slices.Contains(rpcEnvelope, msg.Type) {
				continue
			}
			send := msg.Direction == "s2c" || msg.Direction == "both"
			receive := msg.Direction == "c2s" || msg.Direction == "both"
			if (name == "send-messages" && send) || (name == "receive-messages" && receive) {
				out = append(out, "- $ref: '#/channels/"+args[0]+"/messages/"+msg.Type+"'")
			}
		}
	case "component-messages":
		for _, msg := range m.Messages {
			out = append(out, componentMessage(m, msg)...)
		}
	}
	return out, nil
}

// componentMessage is the entry of a message in components.messages: its
// documentation, payload schema and extensions, all taken from its file.
func componentMessage(m *Model, msg *Message) []string {
	out := []string{
		msg.Type + ":",
		"  name: " + msg.Type,
		"  title: " + msg.Type,
		"  summary: " + yamlQuote(firstSentence(msg.Description)),
		"  description: " + yamlQuote(msg.Description),
		"  tags:",
		"    - name: " + msg.Area,
	}
	if slices.Contains(rpcEnvelope, msg.Type) {
		out = append(out, "  correlationId:", "    $ref: '#/components/correlationIds/rpcId'")
	}
	out = append(out,
		"  payload:",
		`    schemaFormat: "application/schema+json;version=draft-2020-12"`,
		"    schema:",
		"      $ref: 'messages/"+msg.Type+".json'",
	)
	out = append(out, "  x-kind: "+msg.Kind, "  x-direction: "+msg.Direction)
	out = append(out, "  x-area: "+msg.Area)
	if msg.Capability != "" {
		out = append(out, "  x-capability: "+msg.Capability)
	}
	return out
}

// yamlQuote writes s as a YAML double-quoted scalar: a JSON string is one.
func yamlQuote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(err) // A string always encodes.
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// checkAsyncAPI checks a whole AsyncAPI document against the catalog: version
// 3.0.0, every message in components.messages with its payload, on every
// channel, and in a send operation (s2c, both) and a receive operation (c2s,
// both) of each channel, as a message or as a reply.
func checkAsyncAPI(m *Model, b []byte) []string {
	type ref struct {
		Ref string `yaml:"$ref"`
	}
	var doc struct {
		AsyncAPI string `yaml:"asyncapi"`
		Channels map[string]struct {
			Messages map[string]ref
		}
		Operations map[string]struct {
			Action   string
			Channel  ref
			Messages []ref
			Reply    *struct{ Messages []ref }
		}
		Components struct {
			Messages map[string]struct {
				Payload struct{ Schema ref }
			}
		}
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return []string{err.Error()}
	}
	var errs []string
	errorf := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	if doc.AsyncAPI != "3.0.0" {
		errorf("asyncapi: %q, want 3.0.0", doc.AsyncAPI)
	}
	if len(doc.Components.Messages) != len(m.Messages) {
		errorf("components.messages: %d messages, messages/ has %d", len(doc.Components.Messages), len(m.Messages))
	}
	for _, msg := range m.Messages {
		c, ok := doc.Components.Messages[msg.Type]
		switch {
		case !ok:
			errorf("components.messages: %s is missing", msg.Type)
		case c.Payload.Schema.Ref != msg.File:
			errorf("components.messages.%s: payload $ref %q, want %q", msg.Type, c.Payload.Schema.Ref, msg.File)
		}
	}
	for _, ch := range asyncChannels {
		c, ok := doc.Channels[ch]
		if !ok {
			errorf("channels: %s is missing", ch)
			continue
		}
		if len(c.Messages) != len(m.Messages) {
			errorf("channels.%s: %d messages, messages/ has %d", ch, len(c.Messages), len(m.Messages))
		}
		sent, received := map[string]bool{}, map[string]bool{}
		for _, opName := range sortedKeys(doc.Operations) {
			op := doc.Operations[opName]
			if op.Channel.Ref != "#/channels/"+ch {
				continue
			}
			mark := func(refs []ref, set map[string]bool) {
				for _, r := range refs {
					name, ok := strings.CutPrefix(r.Ref, "#/channels/"+ch+"/messages/")
					if !ok {
						errorf("operations.%s: message $ref %q is outside channel %s", opName, r.Ref, ch)
						continue
					}
					set[name] = true
				}
			}
			out, in := sent, received
			if op.Action == "receive" {
				out, in = received, sent
			}
			mark(op.Messages, out)
			if op.Reply != nil {
				mark(op.Reply.Messages, in)
			}
		}
		for _, msg := range m.Messages {
			if c.Messages[msg.Type].Ref != "#/components/messages/"+msg.Type {
				errorf("channels.%s: %s is missing or misreferenced", ch, msg.Type)
			}
			wantSent := msg.Direction == "s2c" || msg.Direction == "both"
			wantReceived := msg.Direction == "c2s" || msg.Direction == "both"
			if sent[msg.Type] != wantSent || received[msg.Type] != wantReceived {
				errorf("channel %s: %s (%s) is sent=%v received=%v by the operations", ch, msg.Type, msg.Direction, sent[msg.Type], received[msg.Type])
			}
		}
	}
	return errs
}

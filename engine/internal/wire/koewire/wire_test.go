// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"bytes"
	"encoding/hex"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

// mp encodes a raw frame map as MessagePack, keeping each Go value's type
// (string → str, []byte → bin, float64 → float64, int → int).
func mp(t *testing.T, m map[string]any) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := msgpack.NewEncoder(&buf)
	enc.SetSortMapKeys(true)
	if err := enc.Encode(m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func wantDecodeError(t *testing.T, b []byte, field, msg string) {
	t.Helper()
	f, err := Decode(b)
	var de *DecodeError
	if !errors.As(err, &de) {
		t.Fatalf("want a DecodeError, got frame %v, err %v", f, err)
	}
	if _, ok := f.Msg.(*Unknown); !ok {
		t.Fatalf("a frame that fails to decode is returned as Unknown, got %T", f.Msg)
	}
	if !strings.Contains(err.Error(), field) || !strings.Contains(err.Error(), msg) {
		t.Fatalf("error %q does not name %q / %q", err, field, msg)
	}
}

func TestStrictRules(t *testing.T) {
	sid := "6f9619ff-8b86-d011-b42d-00c04fc964ff"
	ok := map[string]any{"type": "resync_complete", "last_seq": 7, "replayed": 0, "gap": false}
	if f, err := Decode(mp(t, ok)); err != nil || f.Msg.(*ResyncComplete).LastSeq != 7 {
		t.Fatalf("valid frame: %v %v", f, err)
	}
	cases := []struct {
		name, field, msg string
		frame            map[string]any
	}{
		{"bool as int", "gap", "want boolean", map[string]any{"type": "resync_complete", "last_seq": 7, "replayed": 0, "gap": 0}},
		{"int as bool", "replayed", "want integer", map[string]any{"type": "resync_complete", "last_seq": 7, "replayed": true, "gap": false}},
		{"int as float", "last_seq", "want integer", map[string]any{"type": "resync_complete", "last_seq": 7.0, "replayed": 0, "gap": false}},
		{"null field", "replayed", "null is not allowed", map[string]any{"type": "resync_complete", "last_seq": 7, "replayed": nil, "gap": false}},
		{"missing required", "gap", "required field missing", map[string]any{"type": "resync_complete", "last_seq": 7, "replayed": 0}},
		{"str as bin", "data", "want bytes", map[string]any{"type": "terminal.out", "session_id": sid, "slot": "agent", "data": "ls"}},
		{"bin as str", "slot", "want string", map[string]any{"type": "terminal.out", "session_id": sid, "slot": []byte("agent"), "data": []byte("ls")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantDecodeError(t, mp(t, tc.frame), tc.field, tc.msg)
		})
	}
	removed := map[string]any{"type": "project.removed", "seq": 1, "project_id": sid}
	if f, err := Decode(mp(t, removed)); err != nil || *f.Seq != 1 {
		t.Fatalf("valid seq: %v %v", f, err)
	}
	for _, seq := range []any{nil, 0, 1.0, true, "1"} {
		frame := map[string]any{"type": "project.removed", "seq": seq, "project_id": sid}
		if _, err := Decode(mp(t, frame)); err == nil {
			t.Errorf("seq %#v: decoded, want an error", seq)
		}
	}
	// JSON: bin is base64, integers are integer literals.
	if f, err := Decode([]byte(`{"type":"terminal.out","session_id":"` + sid + `","slot":"agent","data":"bHM="}`)); err != nil || string(f.Msg.(*TerminalOut).Data) != "ls" {
		t.Fatalf("json bin: %v %v", f, err)
	}
	wantDecodeError(t, []byte(`{"type":"resync","last_seq":1.5}`), "last_seq", "want integer")
	wantDecodeError(t, []byte(`{"type":"resync","last_seq":null}`), "last_seq", "null is not allowed")
}

func TestUnknownIsKept(t *testing.T) {
	f, err := Decode(mp(t, map[string]any{"type": "future.upsert", "seq": 3, "future": map[string]any{"id": "x"}}))
	if err != nil {
		t.Fatal(err)
	}
	u, ok := f.Msg.(*Unknown)
	if !ok || u.Type != "future.upsert" || f.Seq == nil || *f.Seq != 3 {
		t.Fatalf("got %#v", f)
	}
	// Unknown fields are ignored and unknown enum values are kept.
	f, err = Decode(mp(t, map[string]any{"type": "close", "code": "too_tired", "message": "bye", "extra": 1}))
	if err != nil {
		t.Fatal(err)
	}
	c := f.Msg.(*Close)
	if c.Code != "too_tired" || c.Code.Known() {
		t.Fatalf("got %#v", c)
	}
}

func TestSessionPatchRoundTrip(t *testing.T) {
	working, tool := SessionActivityWorking, "Edit"
	in := NewFrame(&SessionPatch{
		SessionID: "6f9619ff-8b86-d011-b42d-00c04fc964ff", Rev: 9,
		Changes: SessionChanges{Activity: &working, CurrentTool: &tool, ActiveSubagentIDs: []string{}},
		Unset:   []string{"pending_permission"},
	}).WithSeq(12)
	for _, enc := range []func(Frame) ([]byte, error){Encode, EncodeJSON} {
		b, err := enc(in)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		p := out.Msg.(*SessionPatch)
		if *out.Seq != 12 || p.Rev != 9 || *p.Changes.Activity != working || p.Changes.ActiveSubagentIDs == nil || p.Changes.Status != nil {
			t.Fatalf("round trip: %#v", p)
		}
	}
}

// TestRPCDescriptors: every method of the schema has its descriptor, by
// name, and it says what Methods says.
func TestRPCDescriptors(t *testing.T) {
	if len(rpcByName) != len(Methods) {
		t.Fatalf("%d descriptors for %d methods", len(rpcByName), len(Methods))
	}
	for name, info := range Methods {
		m, ok := RPCMethodByName(name)
		if !ok {
			t.Errorf("%s: no descriptor", name)
			continue
		}
		if m.Name() != name || !reflect.DeepEqual(m.Info(), info) {
			t.Errorf("%s: descriptor %s with %+v, want %+v", name, m.Name(), m.Info(), info)
		}
	}
	if _, ok := RPCMethodByName("nope.nope"); ok {
		t.Error("a method the schema does not list has a descriptor")
	}
}

// TestRPCNewCallFrame: NewCall writes the frame the per-method New<X>Call
// wrote (the bytes below are those of the generated code before the
// descriptors), and nil params leave params out, as a call without them.
func TestRPCNewCallFrame(t *testing.T) {
	const (
		wantJSON    = `{"id":"c7","method":"session.send","params":{"message_id":"4d2c7a10-0f3b-4e2a-9c1d-7e8f9a0b1c2d","session_id":"6f9619ff-8b86-d011-b42d-00c04fc964ff","text":"hola"},"type":"rpc"}`
		wantMsgpack = "84a26964a26337a66d6574686f64ac73657373696f6e2e73656e64a6706172616d7383aa6d6573736167655f6964d92434643263376131302d306633622d346532612d396331642d376538663961306231633264aa73657373696f6e5f6964d92436663936313966662d386238362d643031312d623432642d303063303466633936346666a474657874a4686f6c61a474797065a3727063"
	)
	call := RPCSessionSend.NewCall("c7", &SessionSendParams{SessionID: "6f9619ff-8b86-d011-b42d-00c04fc964ff", MessageID: "4d2c7a10-0f3b-4e2a-9c1d-7e8f9a0b1c2d", Text: "hola"})
	j, err := EncodeJSON(NewFrame(call))
	if err != nil || string(j) != wantJSON {
		t.Fatalf("JSON %s (%v), want %s", j, err, wantJSON)
	}
	b, err := Encode(NewFrame(call))
	if err != nil || hex.EncodeToString(b) != wantMsgpack {
		t.Fatalf("MessagePack %x (%v), want %s", b, err, wantMsgpack)
	}
	for params, want := range map[*EnginePingParams]string{
		nil:                 `{"id":"c8","method":"engine.ping","type":"rpc"}`,
		&EnginePingParams{}: `{"id":"c8","method":"engine.ping","params":{},"type":"rpc"}`,
	} {
		if j, _ := EncodeJSON(NewFrame(RPCEnginePing.NewCall("c8", params))); string(j) != want {
			t.Errorf("params %v: %s, want %s", params, j, want)
		}
	}
	if j, _ := EncodeJSON(NewFrame(RPCSessionSend.NewResult("c7", &SessionSendResult{}))); string(j) != `{"id":"c7","result":{"item_id":""},"type":"rpc_result"}` {
		t.Errorf("result %s", j)
	}
	if r := RPCSessionSend.NewResult("c7", nil); r.Result == nil || len(r.Result) != 0 {
		t.Errorf("nil result %v, want an empty one", r.Result)
	}
}

func TestRPCDescriptorParse(t *testing.T) {
	call := RPCSessionSend.NewCall("1", &SessionSendParams{SessionID: "6f9619ff-8b86-d011-b42d-00c04fc964ff", MessageID: "4d2c7a10-0f3b-4e2a-9c1d-7e8f9a0b1c2d", Text: "hola"})
	if p, err := RPCSessionSend.ParseParams(call); err != nil || p.Text != "hola" {
		t.Fatalf("ParseParams: %v %v", p, err)
	}
	m, _ := RPCMethodByName(MethodSessionSend)
	if p, err := m.ParseParamsAny(call); err != nil || p.(*SessionSendParams).Text != "hola" {
		t.Fatalf("ParseParamsAny: %v %v", p, err)
	}
	if p, err := m.ParseParamsAny(&RPC{ID: "2", Method: MethodSessionSend}); p != nil || err == nil {
		t.Fatalf("missing required params: %v %v", p, err)
	}
	if _, err := RPCEnginePing.ParseParams(&RPC{ID: "3", Method: MethodEnginePing}); err != nil {
		t.Fatalf("absent params of a method without required ones: %v", err)
	}
	res, err := RPCSessionSend.ParseResult(NewRPCError("1", RPCErrorCodeUnavailable, "not running"))
	if re, ok := errors.AsType[*RPCError](err); res != nil || !ok || re.Code != RPCErrorCodeUnavailable {
		t.Fatalf("error result: %v %v", res, err)
	}
	if res, err := m.ParseResultAny(&RPCResult{ID: "1", Result: map[string]any{"item_id": "i1"}}); err != nil || res.(*SessionSendResult).ItemID != "i1" {
		t.Fatalf("ParseResultAny: %v %v", res, err)
	}
	if res, err := m.ParseResultAny(NewRPCError("1", RPCErrorCodeUnavailable, "not running")); res != nil || err == nil {
		t.Fatalf("ParseResultAny of an error: %v %v", res, err)
	}
}

func TestRPCEncodeParams(t *testing.T) {
	m, _ := RPCMethodByName(MethodEnginePing)
	for _, v := range []any{nil, (*EnginePingParams)(nil)} {
		if pm, err := m.EncodeParams(v); pm != nil || err != nil {
			t.Errorf("%#v: %v %v, want no params", v, pm, err)
		}
	}
	if pm, err := m.EncodeParams(&EnginePingParams{}); pm == nil || err != nil {
		t.Errorf("empty params: %v %v", pm, err)
	}
	for _, v := range []any{EnginePingParams{}, &EngineInfoParams{}, map[string]any{}} {
		if _, err := m.EncodeParams(v); err == nil || !strings.Contains(err.Error(), "engine.ping takes *koewire.EnginePingParams") {
			t.Errorf("%#v: %v, want an error", v, err)
		}
	}
}

func TestMessageInfo(t *testing.T) {
	if info, _ := LookupMessage(TypeChatUpsert); info.Kind != KindEvent || info.Ephemeral {
		t.Fatalf("chat.upsert info %+v", info)
	}
	if info, _ := LookupMessage(TypeTerminalOut); info.Kind != KindStream || !info.Ephemeral {
		t.Fatalf("terminal.out info %+v", info)
	}
}

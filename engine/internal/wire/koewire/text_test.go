// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// errorDetail decodes a fixture rpc_result@<variant> from its .msgpack and
// its .json, checks they agree, and returns its error.
func errorDetail(t *testing.T, variant string) *RPCError {
	t.Helper()
	var errs [2]*RPCError
	for i, ext := range []string{".msgpack", ".json"} {
		b, err := os.ReadFile(filepath.Join(fixturesDir, "rpc_result@"+variant+ext))
		if err != nil {
			t.Fatal(err)
		}
		f := decodeFixture(t, variant+ext, b, "rpc_result")
		res, ok := f.Msg.(*RPCResult)
		if !ok || res.Error == nil {
			t.Fatalf("%s%s: not an error answer: %#v", variant, ext, f.Msg)
		}
		errs[i] = res.Error
	}
	if !reflect.DeepEqual(errs[0], errs[1]) {
		t.Fatalf("%s: msgpack and json differ:\nmsgpack: %#v\njson:    %#v", variant, errs[0], errs[1])
	}
	return errs[0]
}

// TestTextDetail: an RpcError's detail with string and int arguments.
func TestTextDetail(t *testing.T) {
	e := errorDetail(t, "error_detail")
	if e.Code != RPCErrorCodeUnavailable || e.Detail == nil {
		t.Fatalf("error %#v", e)
	}
	d := *e.Detail
	if d.Code != "agent_start_timeout" || d.Text != "Codex did not start within 30 s." {
		t.Fatalf("detail %#v", d)
	}
	if s, ok := argString(d, "agent"); !ok || s != "Codex" {
		t.Errorf("agent = %q, %v", s, ok)
	}
	if n, ok := argInt(d, "seconds"); !ok || n != 30 {
		t.Errorf("seconds = %d, %v", n, ok)
	}
	if len(d.Args) != 2 {
		t.Errorf("args %v, want exactly agent and seconds", d.Args)
	}
	// A kind other than the one asked for is not an error, only not there.
	if _, ok := argInt(d, "agent"); ok {
		t.Error("agent read as an int")
	}
	if _, ok := argText(d, "seconds"); ok {
		t.Error("seconds read as a Text")
	}
}

// TestTextNested: text and text_list arguments keep their own code, args and
// text, and the list its order.
func TestTextNested(t *testing.T) {
	d := errorDetail(t, "error_detail_nested").Detail
	if d == nil || d.Code != "sample_missing" {
		t.Fatalf("detail %#v", d)
	}
	item, ok := argText(*d, "item")
	if !ok || !reflect.DeepEqual(item, Text{Code: "sample_design", Text: "Design"}) {
		t.Errorf("item = %#v, %v", item, ok)
	}
	if item.Args != nil {
		t.Errorf("item args %#v: absent args stay absent", item.Args)
	}
	missing, ok := argTextList(*d, "missing")
	if !ok || len(missing) != 2 {
		t.Fatalf("missing = %#v, %v", missing, ok)
	}
	if missing[0].Code != "sample_requirements" || missing[0].Text != "Requirements" {
		t.Errorf("missing[0] = %#v", missing[0])
	}
	second := missing[1]
	if second.Code != "sample_group" || second.Text != "Entries of group #1" {
		t.Errorf("missing[1] = %#v", second)
	}
	if n, ok := argInt(second, "group"); !ok || n != 1 {
		t.Errorf("missing[1].group = %d, %v", n, ok)
	}
	if inner, ok := argText(second, "item"); !ok || inner.Code != "sample_breakdown" || inner.Text != "Entries" {
		t.Errorf("missing[1].item = %#v, %v", inner, ok)
	}

	// Built in Go, the same Text encodes to the same args.
	built := Text{
		Code: d.Code,
		Args: map[string]any{
			"item": Text{Code: "sample_design", Text: "Design"}.Value(),
			"missing": TextListValue([]Text{
				{Code: "sample_requirements", Text: "Requirements"},
				{Code: "sample_group", Args: map[string]any{
					"item":  Text{Code: "sample_breakdown", Text: "Entries"}.Value(),
					"group": int64(1),
				}, Text: "Entries of group #1"},
			}),
		},
		Text: d.Text,
	}
	if !reflect.DeepEqual(built.Value(), d.Value()) {
		t.Errorf("built in Go:\n%#v\ndecoded:\n%#v", built.Value(), d.Value())
	}
}

// TestTextUnknownCode: a code no catalog has decodes as it came, nested
// unknown codes too, and text is the fallback to show.
func TestTextUnknownCode(t *testing.T) {
	d := errorDetail(t, "error_detail_unknown").Detail
	if d == nil {
		t.Fatal("no detail")
	}
	if d.Code != "update_error_from_a_newer_engine" ||
		d.Text != "Update 9.1.0 failed 3 times: a reason this client does not know" {
		t.Fatalf("detail %#v", d)
	}
	want := map[string]any{
		"version":  "9.1.0",
		"attempts": int64(3),
		"since":    int64(1763030400000),
		"reason":   map[string]any{"code": "update_reason_not_known_either", "text": "a reason this client does not know"},
	}
	if !reflect.DeepEqual(d.Args, want) {
		t.Errorf("args %#v, want %#v", d.Args, want)
	}
	if r, ok := argText(*d, "reason"); !ok || r.Text != "a reason this client does not know" {
		t.Errorf("reason = %#v, %v", r, ok)
	}
}

// TestRPCErrorWithoutDetail: detail is optional.
func TestRPCErrorWithoutDetail(t *testing.T) {
	if e := errorDetail(t, "error"); e.Detail != nil {
		t.Fatalf("detail %#v on rpc_result@error", e.Detail)
	}
}

// TestTextJSONKeepsIntegers: a Text saved as JSON (a plan's reasons) reads
// back with its integer arguments as int64, nested ones too, so it goes on
// the wire as it was built.
func TestTextJSONKeepsIntegers(t *testing.T) {
	inner := Text{Code: "plan_agent_failure", Args: map[string]any{"failure": "stalled"}, Text: "stalled"}
	built := Text{
		Code: "test_nested_question",
		Args: map[string]any{
			"reason": inner.Value(),
			"times":  int64(6),
			"wait":   int64(21_600_000),
			"list":   TextListValue([]Text{{Code: "x", Args: map[string]any{"n": int64(2)}, Text: "x"}}),
		},
		Text: "q",
	}
	b, err := json.Marshal(built)
	if err != nil {
		t.Fatal(err)
	}
	var got Text
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, built) {
		t.Fatalf("read back:\n%#v\nbuilt:\n%#v", got, built)
	}
	if n, ok := argInt(got, "wait"); !ok || n != 21_600_000 {
		t.Errorf("wait %v %v", n, ok)
	}
	var none Text
	if err := json.Unmarshal([]byte(`{"code":"c","text":"t"}`), &none); err != nil || !reflect.DeepEqual(none, Text{Code: "c", Text: "t"}) {
		t.Errorf("without args: %#v %v", none, err)
	}
}

// The readers of a Text's arguments, with the codec's own conversions
// (internal/testutil/texttest is the other packages').

// argString reads the argument name as a string.
func argString(t Text, name string) (string, bool) {
	s, err := convString(nil, t.Args[name])
	return s, err == nil
}

// argInt reads the argument name as an integer (int, duration_ms, time_ms).
func argInt(t Text, name string) (int64, bool) {
	n, err := convInt(nil, t.Args[name])
	return n, err == nil
}

// argText reads the argument name as a nested Text.
func argText(t Text, name string) (Text, bool) {
	return textValue(t.Args[name])
}

// argTextList reads the argument name as a list of Texts, in order.
func argTextList(t Text, name string) ([]Text, bool) {
	arr, ok := t.Args[name].([]any)
	if !ok {
		return nil, false
	}
	out := make([]Text, len(arr))
	for i, e := range arr {
		if out[i], ok = textValue(e); !ok {
			return nil, false
		}
	}
	return out, true
}

// textValue reads a free value (a map, as decoded or as built by Value) as a
// Text.
func textValue(v any) (Text, bool) {
	if v == nil {
		return Text{}, false
	}
	x, err := convStruct[Text, *Text](&decoder{}, v)
	return x, err == nil
}

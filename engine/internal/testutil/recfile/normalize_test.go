// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestNormalizerJSON(t *testing.T) {
	n := NewNormalizer(map[string]string{"019a0000-0000-7000-8000-00000000000A": "{{thread}}", "sess_42": "{{session}}"},
		map[string][]string{"{{dir}}": {"/r/work", "/private/r/work"}, "{{home}}": {"/r"}},
		Rules{
			Volatile: func(key string) bool { return strings.HasSuffix(key, "At") },
			IDKeys:   []string{"processId"},
			Keys:     map[string]string{"slug": "{{slug}}"},
			Texts:    []Rewrite{{RE: regexp.MustCompile(`rollout-\d+`), With: "rollout-0"}},
			Sorted:   []string{"env"},
		})
	n.ID("call_x1")
	raw := `{"thread":"019a0000-0000-7000-8000-00000000000a","session":"sess_42","cwd":"/private/r/work/a","home":"/r/.cfg",` +
		`"ids":["aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee","call_x1","AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE"],"processId":"8123",` +
		`"createdAt":1796855592,"count":3,"slug":"a-b-c","path":"rollout-1234","at":"2026-12-10T06:52:01.123Z",` +
		`"env":[{"name":"B","value":"/r/b"},{"name":"A","value":"1"}],"log":"x/%2Fr%2Fwork/1.log"}`
	got, err := n.JSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"thread":"{{thread}}","session":"{{session}}","cwd":"{{dir}}/a","home":"{{home}}/.cfg",` +
		`"ids":["{{uuid:1}}","{{uuid:2}}","{{uuid:1}}"],"processId":"{{uuid:3}}",` +
		`"createdAt":0,"count":3,"slug":"{{slug}}","path":"rollout-0","at":"{{time}}",` +
		`"env":[{"name":"A","value":"1"},{"name":"B","value":"{{home}}/b"}],"log":"x/{{dir}}/1.log"}`
	if string(got) != want {
		t.Errorf("JSON\n got %s\nwant %s", got, want)
	}
	if errs := Unnormalized(got, "{{thread}}", "{{session}}", "{{dir}}", "{{home}}", "{{slug}}"); len(errs) != 0 {
		t.Errorf("Unnormalized: %v", errs)
	}
}

// TestNormalizerWindowsPaths: a Windows folder is replaced as it is and
// inside an argument that is JSON (its backslashes escaped).
func TestNormalizerWindowsPaths(t *testing.T) {
	n := NewNormalizer(nil, map[string][]string{"{{exe}}": {`C:\w\bin\x.exe`}, "{{dir}}": {`C:\w\p`}}, Rules{})
	raw := `{"cwd":"C:\\w\\p\\a","args":["--mcp-config","{\"command\":\"C:\\\\w\\\\bin\\\\x.exe\"}"]}`
	got, err := n.JSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"cwd":"{{dir}}\\a","args":["--mcp-config","{\"command\":\"{{exe}}\"}"]}`
	if string(got) != want {
		t.Errorf("JSON\n got %s\nwant %s", got, want)
	}
}

func TestUnnormalized(t *testing.T) {
	b := []byte(`{"a":"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee","b":"2026-12-10T06:52:01Z","c":"/var/folders/x","d":"{{other}}","e":"{{other}} {{uuid:2}}"}`)
	got := Unnormalized(b)
	want := []string{"id aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee kept", "time 2026-12-10T06:52:01Z kept", "a path of the machine (/var/folders/) kept", "unknown placeholder {{other}}"}
	if !slices.Equal(got, want) {
		t.Errorf("Unnormalized = %q\nwant %q", got, want)
	}
	if got := Unnormalized([]byte(`{"log":"a%2Fprivate%2Fvar%2Ffolders%2Fx"}`)); len(got) != 1 {
		t.Errorf("an escaped path: %q", got)
	}
}

func TestExpand(t *testing.T) {
	n := 0
	id := NewIDs(func() string { n++; return "id-" + string(rune('a'+n-1)) })
	got := Expand(`{{uuid:3}} {{uuid:12}} {{uuid:3}} {{time}}`, func() string { return "T" }, id)
	if got != "id-a id-b id-a T" {
		t.Errorf("Expand = %q", got)
	}
}

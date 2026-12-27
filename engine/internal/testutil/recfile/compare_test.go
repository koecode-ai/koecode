// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"encoding/json"
	"strings"
	"testing"
)

func lines(ls ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(ls))
	for i, l := range ls {
		out[i] = json.RawMessage(l)
	}
	return out
}

func canonical(t *testing.T, streams []Stream, version string, accepted []Accepted) string {
	t.Helper()
	b, err := Canonical(streams, version, accepted)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A stream in any order compares as a set, wherever its UUID placeholders
// were numbered; an ordered one does not; the version, the platform and
// the accepted differences compare equal.
func TestCanonical(t *testing.T) {
	ordered := func(ls ...string) []Stream { return []Stream{{Name: "s", Lines: lines(ls...)}} }
	anyOrder := func(ls ...string) []Stream { return []Stream{{Name: "p", Lines: lines(ls...), AnyOrder: true}} }
	a := canonical(t, anyOrder(`{"id":"{{uuid:1}}","n":1}`, `{"id":"{{uuid:2}}","n":2}`), "", nil)
	b := canonical(t, anyOrder(`{"n":2,"id":"{{uuid:5}}"}`, `{"id":"{{uuid:3}}","n":1}`), "", nil)
	if a != b || a != "## p (any order)\n{\"id\":\"{{uuid:1}}\",\"n\":1}\n{\"id\":\"{{uuid:2}}\",\"n\":2}\n" {
		t.Errorf("any order:\n%s\n%s", a, b)
	}
	if canonical(t, ordered(`{"n":1}`, `{"n":2}`), "", nil) == canonical(t, ordered(`{"n":2}`, `{"n":1}`), "", nil) {
		t.Error("an ordered stream compares as a set")
	}

	mac := ordered(`{"cliVersion":"1.2.3","platformOs":"macos","userAgent":"x/1.2.3 (Mac OS 26.2.0; arm64) xterm-256color (koecode; 1)","command":"/bin/zsh -lc 'ls'","path":"@github/copilot-darwin-arm64/index.js","totalTokens":7290}`)
	linux := ordered(`{"cliVersion":"1.2.4","platformOs":"linux","userAgent":"x/1.2.4 (Ubuntu 22.4.0; x86_64) unknown (koecode; 1)","command":"/usr/bin/bash -lc 'ls'","path":"@github/copilot-linux-x64/index.js","totalTokens":7156}`)
	if got, want := canonical(t, linux, "1.2.4", nil), canonical(t, mac, "1.2.3", nil); got != want {
		t.Errorf("platforms:\n%s\n%s", got, want)
	}
	if !strings.Contains(canonical(t, mac, "1.2.3", nil), `"cliVersion":"{{version}}"`) {
		t.Errorf("version: %s", canonical(t, mac, "1.2.3", nil))
	}

	drop := []Accepted{{Name: "noise", Edit: func(_ string, l any) bool { return !FieldIs(l, "noise", "method") }}}
	if got, want := canonical(t, ordered(`{"method":"a"}`, `{"method":"noise"}`, `{"method":"b"}`), "", drop), canonical(t, ordered(`{"method":"a"}`, `{"method":"b"}`), "", drop); got != want {
		t.Errorf("accepted:\n%s\n%s", got, want)
	}
	if canonical(t, ordered(`{"method":"a","text":"hello"}`), "", drop) == canonical(t, ordered(`{"method":"a","text":"bye"}`), "", drop) {
		t.Error("a real change compares equal")
	}
}

// RPC streams: the client's messages and lookups first, then each
// stream in the order its first message came, those in any order last.
func TestRPCStreams(t *testing.T) {
	steps := []RPCStep{
		{Client: json.RawMessage(`{"id":1,"method":"a"}`), Server: lines(`{"method":"x"}`, `{"id":1,"result":{}}`)},
		{Client: json.RawMessage(`{"id":2,"method":"b"}`), Lookups: []RPCLookup{{Request: json.RawMessage(`{"q":1}`), Response: json.RawMessage(`{"r":1}`)}}, Server: lines(`{"method":"y"}`)},
	}
	got := RPCStreams(steps, "client", func(m RPCMessage) string {
		if m.Method == "x" {
			return "parallel"
		}
		return "agent"
	}, func(s string) bool { return s == "parallel" })
	var names []string
	for _, s := range got {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "client,agent,parallel" || len(got[0].Lines) != 4 || len(got[1].Lines) != 2 || !got[2].AnyOrder {
		t.Errorf("streams %+v", got)
	}
}

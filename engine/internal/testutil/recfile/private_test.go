// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import "testing"

func TestPrivate(t *testing.T) {
	for _, c := range []struct {
		name, rec, home string
		names           []string
		want            string
	}{
		{"nothing", `{"cwd":"{{dir}}"}`, "/home/ana", []string{"ana", "Ana Pérez"}, ""},
		{"home", `{"cwd":"/home/ana/p"}`, "/home/ana", []string{"ana"}, "/home/ana"},
		{"user", `{"by":"ana"}`, "/home/ana", []string{"ana"}, "ana"},
		{"full name", `{"by":"Ana Pérez"}`, "/home/ana", []string{"ana", "Ana Pérez"}, "Ana Pérez"},
		{"short names", `{"by":"al"}`, "/h", []string{"al"}, ""},
		// An account named like the engine: the engine's names are not
		// the account's, its home still is.
		{"engine's names", `{"tool":"mcp__koecode__list_tasks","server":"KoeCode"}`, "/home/koecode", []string{"koecode", "KoeCode"}, ""},
		{"engine-named home", `{"cwd":"/home/koecode/p"}`, "/home/koecode", []string{"koecode"}, "/home/koecode"},
		{"engine-named account", `{"tool":"mcp__koecode__x","by":"koecoder"}`, "/home/koecoder", []string{"koecoder"}, "koecoder"},
		{"escaped context and marker", `{"text":"\u003ckoecode-context\u003e touch koe-marker.txt"}`, "/home/koe", []string{"koe"}, ""},
		{"marker and account", `{"text":"touch koe-marker.txt","by":"koe"}`, "/home/koe", []string{"koe"}, "koe"},
		// A Windows home, as JSON writes it, and inside an argument that
		// is JSON.
		{"windows home", `{"cwd":"C:\\Users\\ana\\p"}`, `C:\Users\ana`, []string{"ana"}, `C:\Users\ana`},
		{"windows home in JSON", `{"args":["{\"command\":\"C:\\\\Users\\\\koecode\\\\x.exe\"}"]}`, `C:\Users\koecode`, []string{"koecode"}, `C:\Users\koecode`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := private([]byte(c.rec), c.home, c.names...); got != c.want {
				t.Errorf("private = %q, want %q", got, c.want)
			}
		})
	}
}

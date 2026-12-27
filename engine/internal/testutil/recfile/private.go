// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"bytes"
	"os"
	"os/user"
	"regexp"
	"strings"
	"testing"
)

// Host is the placeholder of the recording machine's name.
const Host = "recording-host"

// AddHost names this machine (its name and its .local form) Host in named,
// the ids a Normalizer replaces literally.
func AddHost(named map[string]string) {
	if host, _ := os.Hostname(); host != "" {
		named[host] = Host
		named[strings.TrimSuffix(host, ".local")+".local"] = Host
	}
}

// publicNames are names every recording may hold: the engine's own (its
// MCP server, koecode, and the tools named after it). A test machine's
// account may be called the same: the account's names are looked for
// with these words taken out (a longer word that holds one stays), and
// its home in the whole recording.
var publicNames = regexp.MustCompile(`(?i)(^|[^a-z0-9]|\\u003c)(?:koecode|koe-marker\.txt)([^a-z0-9]|$)`)

// CheckPrivate fails t when b, a recording, names the developer's home or
// account.
func CheckPrivate(t testing.TB, b []byte) {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if s := private(b, u.HomeDir, u.Username, u.Name); s != "" {
		t.Fatalf("the recording names %q", s)
	}
}

// private is the first of home and names that b holds, or "": home in
// all of b, also as JSON escapes it (a Windows home's backslashes), names
// in b without publicNames. Strings of two bytes or less are not looked
// for.
func private(b []byte, home string, names ...string) string {
	if len(home) > 2 {
		for _, f := range JSONForms(home) {
			if bytes.Contains(b, []byte(f)) {
				return home
			}
		}
	}
	rest := publicNames.ReplaceAll(b, []byte("${1}${2}"))
	for _, s := range names {
		if len(s) > 2 && bytes.Contains(rest, []byte(s)) {
			return s
		}
	}
	return ""
}

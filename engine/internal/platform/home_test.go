// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

func TestExpandHome(t *testing.T) {
	home := t.TempDir()
	// The variable os.UserHomeDir reads: HOME on Unix, USERPROFILE on
	// Windows.
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cases := map[string]string{
		"~":                       home,
		"~/":                      home,
		"~/a/b":                   filepath.Join(home, "a", "b"),
		"/abs/~/x":                "/abs/~/x",
		"rel/x":                   "rel/x",
		"":                        "",
		"~nadie-que-exista-123/x": "~nadie-que-exista-123/x",
	}
	// ~name needs the user in the user database, which a container running
	// as an unknown uid (scripts/ci-linux.sh) does not have.
	if me, err := user.Current(); err == nil {
		// Windows' user name is «MACHINE\name»; the account is found by
		// its name alone.
		name := me.Username[strings.LastIndexByte(me.Username, '\\')+1:]
		cases["~"+name+"/x"] = filepath.Join(me.HomeDir, "x")
	} else {
		t.Logf("~name not checked: %v", err)
	}
	for in, want := range cases {
		if got := ExpandHome(in); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

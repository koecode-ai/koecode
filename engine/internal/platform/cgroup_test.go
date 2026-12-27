// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectCgroups(t *testing.T) {
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	svc := []byte("0::/user.slice/user-1000.slice/user@1000.service/app.slice/koecode.service\n")
	scope := []byte("0::/user.slice/user-1000.slice/user@1000.service/app.slice/vte-spawn-1.scope\n")
	cases := []struct {
		name                 string
		self                 []byte
		cg2, write, delegate func(string) bool
		want                 string
	}{
		{"delegated service", svc, yes, yes, no, "/user.slice/user-1000.slice/user@1000.service/app.slice/koecode.service"},
		{"scope marked delegated", scope, yes, yes, yes, "/user.slice/user-1000.slice/user@1000.service/app.slice/vte-spawn-1.scope"},
		{"scope not delegated", scope, yes, yes, no, ""},
		{"not writable", svc, yes, no, yes, ""},
		{"cgroup v1", svc, no, yes, yes, ""},
		{"root (container)", []byte("0::/\n"), yes, yes, yes, ""},
		{"no unified line", []byte("1:name=systemd:/x\n"), yes, yes, yes, ""},
	}
	for _, c := range cases {
		got := detectCgroupsIn(c.self, "/sys/fs/cgroup", c.cg2, c.write, c.delegate)
		switch {
		case c.want == "" && got != nil:
			t.Errorf("%s: got %+v, want none", c.name, got)
		case c.want != "" && (got == nil || got.Path != c.want || got.Dir != filepath.Join("/sys/fs/cgroup", c.want)):
			t.Errorf("%s: got %+v, want %s", c.name, got, c.want)
		}
	}
}

func TestCgroupChildDir(t *testing.T) {
	base := t.TempDir()
	cg := &Cgroups{Path: "/koecode.service", Dir: base}
	dir, err := cg.ChildDir("session-ABC")
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(base, "session-ABC") {
		t.Fatalf("dir %s", dir)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("not created: %v", err)
	}
	// Again: the existing cgroup is reused.
	if _, err := cg.ChildDir("session-ABC"); err != nil {
		t.Fatal(err)
	}
	if got := CgroupChild("/koecode.service/session-ABC", cg.Path); got != "session-ABC" {
		t.Errorf("the child cgroup is not recognised: %q", got)
	}
	for _, bad := range []string{"", ".", "..", "a/b"} {
		if _, err := cg.ChildDir(bad); err == nil {
			t.Errorf("ChildDir(%q) accepted", bad)
		}
	}
	if err := cg.RemoveChild("session-ABC"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("not removed: %v", err)
	}
	if err := cg.RemoveChild("session-ABC"); err != nil {
		t.Fatalf("removing a missing cgroup: %v", err)
	}
}

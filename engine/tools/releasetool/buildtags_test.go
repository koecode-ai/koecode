// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// buildHello builds a small Go program for darwin/arch with the given tags
// (none when empty) and returns its path.
func buildHello(t *testing.T, dir, arch, tags string) string {
	t.Helper()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module hello\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "hello-"+arch+"-"+strings.ReplaceAll(tags, ",", "+"))
	args := []string{"build", "-trimpath"}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	cmd := exec.Command("go", append(args, "-o", out, ".")...)
	cmd.Dir = src
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=darwin", "GOARCH="+arch, "GOFLAGS=")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build %s: %v\n%s", tags, err, b)
	}
	return out
}

// universal joins two darwin binaries into a universal Mach-O, as lipo
// does: a fat header, then each slice aligned to 2^14.
func universal(t *testing.T, out string, slices map[macho.Cpu]string) {
	t.Helper()
	const align = 14
	type arch struct {
		cpu  macho.Cpu
		data []byte
	}
	var arches []arch
	for _, cpu := range []macho.Cpu{macho.CpuAmd64, macho.CpuArm64} {
		data, err := os.ReadFile(slices[cpu])
		if err != nil {
			t.Fatal(err)
		}
		arches = append(arches, arch{cpu, data})
	}
	var head bytes.Buffer
	be := func(v uint32) { _ = binary.Write(&head, binary.BigEndian, v) }
	be(macho.MagicFat)
	be(uint32(len(arches)))
	offset := uint32(1 << align)
	var body bytes.Buffer
	for _, a := range arches {
		sub := uint32(0)
		if a.cpu == macho.CpuAmd64 {
			sub = 3 // CPU_SUBTYPE_X86_64_ALL
		}
		be(uint32(a.cpu))
		be(sub)
		be(offset)
		be(uint32(len(a.data)))
		be(align)
		body.Write(a.data)
		size := uint32(len(a.data))
		pad := (size+(1<<align)-1)&^((1<<align)-1) - size
		body.Write(make([]byte, pad))
		offset += size + pad
	}
	file := append(head.Bytes(), make([]byte, (1<<align)-head.Len())...)
	file = append(file, body.Bytes()...)
	if err := os.WriteFile(out, file, 0o755); err != nil {
		t.Fatal(err)
	}
}

// A binary built with any koecode_test* tag is refused, in either slice of
// a universal binary (where `go version -m` reads only the first), unless
// that tag is allowed; a release build passes, and so does a tag that is
// not a test tag.
func TestBuildTags(t *testing.T) {
	if testing.Short() {
		t.Skip("builds Go programs")
	}
	dir := t.TempDir()
	release := buildHello(t, dir, "arm64", "")
	releaseAmd64 := buildHello(t, dir, "amd64", "")
	testkey := buildHello(t, dir, "amd64", "koecode_testkey")
	testapp := buildHello(t, dir, "arm64", "netgo,koecode_testapp")
	other := buildHello(t, dir, "arm64", "netgo")
	fatRelease := filepath.Join(dir, "fat-release")
	universal(t, fatRelease, map[macho.Cpu]string{macho.CpuAmd64: releaseAmd64, macho.CpuArm64: release})
	// The test slice is the second one: amd64 comes first, as lipo writes it.
	fatTest := filepath.Join(dir, "fat-test")
	universal(t, fatTest, map[macho.Cpu]string{macho.CpuAmd64: releaseAmd64, macho.CpuArm64: testapp})
	notGo := filepath.Join(dir, "not-go")
	if err := os.WriteFile(notGo, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		file    string
		allow   []string
		refused string // a part of the error; "" when accepted
	}{
		{release, nil, ""},
		{other, nil, ""},
		{fatRelease, nil, ""},
		{testkey, nil, "koecode_testkey makes a test build"},
		{testapp, nil, "koecode_testapp makes a test build"},
		{fatTest, nil, "(CpuArm64) was built with -tags netgo,koecode_testapp"},
		{testkey, []string{"koecode_testkey"}, ""},
		{testapp, []string{"koecode_testkey"}, "koecode_testapp makes a test build"},
		{notGo, nil, "has no Go build information"},
	} {
		err := CheckBuildTags(c.file, c.allow)
		name := filepath.Base(c.file)
		switch {
		case c.refused == "" && err != nil:
			t.Errorf("%s, allow %v: refused: %v", name, c.allow, err)
		case c.refused != "" && err == nil:
			t.Errorf("%s, allow %v: accepted, want refused", name, c.allow)
		case c.refused != "" && !strings.Contains(err.Error(), c.refused):
			t.Errorf("%s, allow %v: %v; want it to say %q", name, c.allow, err, c.refused)
		}
	}

	// The command: -allow is repeatable, and it stops at the first refused
	// binary.
	var out, errOut bytes.Buffer
	if err := run([]string{"buildtags", "-allow", "koecode_testkey", "-allow", "koecode_testapp", testkey, testapp, fatTest}, noEnv, &out, &errOut); err != nil {
		t.Fatalf("buildtags with both tags allowed: %v", err)
	}
	if got := strings.Count(out.String(), "ok "); got != 3 {
		t.Fatalf("buildtags printed %q, want 3 ok lines", out.String())
	}
	out.Reset()
	if err := run([]string{"buildtags", release, testkey}, noEnv, &out, &errOut); err == nil || !strings.Contains(err.Error(), "koecode_testkey") {
		t.Fatalf("buildtags on a koecode_testkey build: %v", err)
	}
	if err := run([]string{"buildtags"}, noEnv, &out, &errOut); err == nil {
		t.Fatal("buildtags with no binary succeeded")
	}
}

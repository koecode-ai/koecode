// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// packaging/manifest.md: where an artifact URL may point.
func TestArtifactResolve(t *testing.T) {
	https, _ := url.Parse("https://get.koecode.ai/stable.json")
	http, _ := url.Parse("http://127.0.0.1:8099/stable.json")
	cases := []struct {
		m    *url.URL
		ref  string
		want string // "" = refused
	}{
		{https, "releases/0.4.0/koecode-linux-amd64", "https://get.koecode.ai/releases/0.4.0/koecode-linux-amd64"},
		{https, "https://cdn.example/x", "https://cdn.example/x"},
		{https, "http://cdn.example/x", ""},
		{http, "http://127.0.0.1:8099/x", "http://127.0.0.1:8099/x"},
		{http, "releases/x", "http://127.0.0.1:8099/releases/x"},
		{https, "/releases/x", ""},
		{https, "releases/../../etc/passwd", ""},
		{https, "//evil.example/x", ""},
		{https, "file:///etc/passwd", ""},
		{https, "releases/x?y=1", ""},
		{https, "releases\\x", ""},
	}
	for _, c := range cases {
		got, err := Artifact{URL: c.ref}.Resolve(c.m)
		if c.want == "" {
			if err == nil {
				t.Errorf("%s: accepted as %s", c.ref, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %s, %v; want %s", c.ref, got, err, c.want)
		}
	}
}

// BuildManifest describes the binaries it finds, lists the missing ones and
// refuses an empty one.
func TestBuildManifest(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "koecode-linux-amd64"), []byte("abc"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	b, err := BuildManifest(dist, "v1.2.3", now, Binaries)
	if err != nil {
		t.Fatal(err)
	}
	want := Artifact{
		URL:    "releases/v1.2.3/koecode-linux-amd64",
		Size:   3,
		SHA256: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
	}
	m := b.Manifest
	if m.Schema != Schema || m.Version != "v1.2.3" || m.Published != "2026-01-02T02:04:05Z" ||
		len(m.Platforms) != 1 || m.Platforms["linux-amd64"] != want {
		t.Fatalf("manifest: %+v", m)
	}
	if len(b.Files) != 1 || b.Files[0].Name != "koecode-linux-amd64" ||
		strings.Join(b.Missing, " ") != "koecode-linux-arm64 koecode-darwin-universal koecode-windows-amd64.exe koecode-windows-arm64.exe" {
		t.Fatalf("files %v, missing %v", b.Files, b.Missing)
	}
	site := t.TempDir()
	if err := b.WriteFiles(site); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(site, "releases", "v1.2.3", "koecode-linux-amd64")); err != nil || string(got) != "abc" {
		t.Fatalf("written binary: %q %v", got, err)
	}

	if err := os.WriteFile(filepath.Join(dist, "koecode-linux-arm64"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildManifest(dist, "v1.2.3", now, Binaries); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("empty binary: %v", err)
	}
}

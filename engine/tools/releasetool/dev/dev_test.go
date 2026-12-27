// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package dev

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/release"
)

// devSite makes a test key and a dist folder of one-architecture builds
// (no universal binary), as test-installer.sh does.
func devSite(t *testing.T) (keyDir, dist string, pub []byte) {
	t.Helper()
	keyDir = filepath.Join(t.TempDir(), "key")
	var out, errOut bytes.Buffer
	if err := Run([]string{"keygen", "-dir", keyDir}, &out, &errOut); err != nil {
		t.Fatalf("keygen: %v %s", err, errOut.String())
	}
	pub, _ = os.ReadFile(filepath.Join(keyDir, "test.pub"))
	if !strings.Contains(out.String(), strings.TrimSpace(string(pub))) {
		t.Fatalf("keygen printed %q", out.String())
	}
	if err := Run([]string{"keygen", "-dir", keyDir}, &out, &errOut); err == nil || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("second keygen: %v", err)
	}
	dist = t.TempDir()
	for _, f := range []string{"koecode-linux-amd64", "koecode-darwin-arm64", "koecode-darwin-amd64"} {
		if err := os.WriteFile(filepath.Join(dist, f), []byte("binary "+f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return keyDir, dist, pub
}

// publishSite runs `dev publish` into a new folder and returns it.
func publishSite(t *testing.T, keyDir, dist string, extra ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "site")
	args := append([]string{"publish", "-key", filepath.Join(keyDir, "test.key"), "-dist", dist,
		"-out", out, "-version", "0.4.0"}, extra...)
	var stdout, stderr bytes.Buffer
	if err := Run(args, &stdout, &stderr); err != nil {
		t.Fatalf("publish %v: %v %s", extra, err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "no binary for linux-arm64") {
		t.Fatalf("publish did not say linux-arm64 is left out: %q", stderr.String())
	}
	return out
}

func TestPublish(t *testing.T) {
	keyDir, dist, pubFile := devSite(t)
	pub, err := release.ParsePublicKey(string(pubFile))
	if err != nil {
		t.Fatal(err)
	}
	read := func(site string) (*release.Manifest, error) {
		body, _ := os.ReadFile(filepath.Join(site, "stable.json"))
		sig, _ := os.ReadFile(filepath.Join(site, "stable.json.sig"))
		if err := release.Verify(pub, body, sig); err != nil {
			return nil, err
		}
		return release.Parse(body)
	}
	binarySum := func(site, file string) string {
		data, _ := os.ReadFile(filepath.Join(site, "releases", "0.4.0", file))
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}

	site := publishSite(t, keyDir, dist)
	m, err := read(site)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "0.4.0" || len(m.Platforms) != 3 {
		t.Fatalf("manifest: %+v", m)
	}
	for p, file := range map[string]string{"linux-amd64": "koecode-linux-amd64", "darwin-arm64": "koecode-darwin-arm64", "darwin-amd64": "koecode-darwin-amd64"} {
		a := m.Platforms[p]
		if a.URL != "releases/0.4.0/"+file || a.SHA256 != binarySum(site, file) || a.Size != int64(len("binary "+file)) {
			t.Fatalf("%s: %+v", p, a)
		}
	}

	if m, err := read(publishSite(t, keyDir, dist, "-base", "http://127.0.0.1:1/")); err != nil ||
		m.Platforms["linux-amd64"].URL != "http://127.0.0.1:1/releases/0.4.0/koecode-linux-amd64" {
		t.Fatalf("-base: %+v %v", m, err)
	}

	for tamper, check := range map[string]func(site string) bool{
		"signature": func(site string) bool { _, err := read(site); return errors.Is(err, release.ErrBadSignature) },
		"wrongkey":  func(site string) bool { _, err := read(site); return errors.Is(err, release.ErrBadSignature) },
		"json": func(site string) bool {
			_, err := read(site)
			return err != nil && !errors.Is(err, release.ErrBadSignature)
		},
		"channel": func(site string) bool { _, err := read(site); return errors.Is(err, release.ErrWrongChannel) },
		"drop=darwin-arm64": func(site string) bool {
			m, err := read(site)
			_, there := m.Platforms["darwin-arm64"]
			return err == nil && !there && len(m.Platforms) == 2
		},
		"size": func(site string) bool {
			m, err := read(site)
			return err == nil && m.Platforms["linux-amd64"].Size == int64(len("binary koecode-linux-amd64"))+1
		},
		"sha256": func(site string) bool {
			m, err := read(site)
			return err == nil && m.Platforms["linux-amd64"].SHA256 != binarySum(site, "koecode-linux-amd64")
		},
		"truncate": func(site string) bool {
			info, err := os.Stat(filepath.Join(site, "releases", "0.4.0", "koecode-linux-amd64"))
			return err == nil && info.Size() == int64(len("binary koecode-linux-amd64"))/2
		},
	} {
		if !check(publishSite(t, keyDir, dist, "-tamper", tamper)) {
			t.Errorf("-tamper %s did not do what it says", tamper)
		}
	}

	var out, errOut bytes.Buffer
	if err := Run([]string{"publish", "-out", t.TempDir(), "-version", "1", "-tamper", "nope", "-key", filepath.Join(keyDir, "test.key")}, &out, &errOut); err == nil {
		t.Fatal("an unknown tamper was accepted")
	}
}

func TestDistVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sizes.txt")
	if err := os.WriteFile(path, []byte("# koecode 0.4.0-beta.1, built 2026-11-17\nrest\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := distVersion(path); err != nil || v != "0.4.0-beta.1" {
		t.Fatalf("%q %v", v, err)
	}
	if err := os.WriteFile(path, []byte("nothing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := distVersion(path); err == nil {
		t.Fatal("a file with no version line was read")
	}
}

func TestRunUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := Run(nil, &out, &errOut); err == nil || !strings.Contains(errOut.String(), "keygen") {
		t.Fatalf("no command: %v %q", err, errOut.String())
	}
	if err := Run([]string{"nope"}, &out, &errOut); err == nil {
		t.Fatal("an unknown command was accepted")
	}
	if err := Run([]string{"serve"}, &out, &errOut); err == nil || !strings.Contains(err.Error(), "-dir") {
		t.Fatalf("serve without -dir: %v", err)
	}
}

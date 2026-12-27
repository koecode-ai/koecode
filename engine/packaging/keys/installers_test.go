// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package keys_test

import (
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/release"
)

const (
	sigOK  = "Manifest signature: valid (Ed25519)."
	sigBad = "Verification failed: the manifest signature is not valid"
)

// keyFile is a release.pub with the current key and then the next one.
func keyFile(current, next ed25519.PublicKey) string {
	return "# test release keys\n# current\n" + release.EncodePublicKey(current) +
		"\n# next\n" + release.EncodePublicKey(next) + "\n"
}

// genInstallers runs gen-installers.sh on a key file and returns the
// folder of the installers it wrote, or its output when it fails.
func genInstallers(t *testing.T, keys string) (dir, out string, err error) {
	t.Helper()
	tmp := t.TempDir()
	file := filepath.Join(tmp, "release.pub")
	if err := os.WriteFile(file, []byte(keys), 0o644); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(tmp, "out")
	b, err := exec.Command("sh", "../gen-installers.sh", "--keys", file, "--out", dir).CombinedOutput()
	return dir, string(b), err
}

// testSite serves a channel's manifest and its signature.
type testSite struct {
	mu    sync.Mutex
	files map[string][]byte
	srv   *httptest.Server
}

func newTestSite(t *testing.T) *testSite {
	s := &testSite{files: map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		data, ok := s.files[r.URL.Path]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// sign publishes a stable manifest signed with priv. It lists no platform,
// so the installer stops right after checking the signature, before it
// downloads or installs anything.
func (s *testSite) sign(priv ed25519.PrivateKey) {
	body := []byte(`{"schema":1,"channel":"stable","version":"0.4.0","platforms":{}}` + "\n")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["/stable.json"] = body
	s.files["/stable.json.sig"] = release.Sign(priv, body)
}

// install runs the stable installer of dir against the site and says
// whether it took the manifest's signature as valid.
func (s *testSite) install(t *testing.T, dir string) bool {
	t.Helper()
	cmd := exec.Command("sh", filepath.Join(dir, "install.sh"), "--no-service", "--no-pair")
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"LANG=C",
		"KOECODE_INSTALL_BASE=" + s.srv.URL,
	}
	b, _ := cmd.CombinedOutput()
	out := string(b)
	switch {
	case strings.Contains(out, sigOK):
		return true
	case strings.Contains(out, sigBad):
		return false
	case runtime.GOOS == "darwin":
		// macOS's LibreSSL cannot verify Ed25519 and Homebrew's OpenSSL 3
		// is not here: the installer leaves the check to codesign.
		t.Skipf("no OpenSSL able to verify Ed25519 on this Mac:\n%s", out)
	}
	t.Fatalf("the installer neither accepted nor refused the signature:\n%s", out)
	return false
}

// The installers built from a release.pub of two keys install a manifest
// signed with the current key or with the next one, and refuse a foreign
// key; after a rotation (the next key becomes the current one, with a new
// next key), the installers refuse the old key.
func TestInstallersTrustTheCurrentAndTheNextKey(t *testing.T) {
	aPub, a, _ := ed25519.GenerateKey(nil)
	bPub, b, _ := ed25519.GenerateKey(nil)
	cPub, c, _ := ed25519.GenerateKey(nil)
	_, foreign, _ := ed25519.GenerateKey(nil)
	s := newTestSite(t)

	before, out, err := genInstallers(t, keyFile(aPub, bPub))
	if err != nil {
		t.Fatalf("gen-installers.sh: %v\n%s", err, out)
	}
	after, out, err := genInstallers(t, keyFile(bPub, cPub))
	if err != nil {
		t.Fatalf("gen-installers.sh: %v\n%s", err, out)
	}
	for _, tc := range []struct {
		name      string
		installer string
		signer    ed25519.PrivateKey
		ok        bool
	}{
		{"the current key", before, a, true},
		{"the next key", before, b, true},
		{"a foreign key", before, foreign, false},
		{"rotated: the old key", after, a, false},
		{"rotated: the new current key", after, b, true},
		{"rotated: the new next key", after, c, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.sign(tc.signer)
			if got := s.install(t, tc.installer); got != tc.ok {
				t.Fatalf("signature accepted = %v, want %v", got, tc.ok)
			}
		})
	}
}

// gen-installers.sh takes UNSET or two different keys, nothing else.
func TestGenInstallersWantsTwoKeys(t *testing.T) {
	aPub, _, _ := ed25519.GenerateKey(nil)
	bPub, _, _ := ed25519.GenerateKey(nil)
	cPub, _, _ := ed25519.GenerateKey(nil)
	if dir, out, err := genInstallers(t, "# not yet\nUNSET\n"); err != nil {
		t.Fatalf("UNSET: %v\n%s", err, out)
	} else if data, _ := os.ReadFile(filepath.Join(dir, "install.sh")); !strings.Contains(string(data), "RELEASE_PUBKEYS='UNSET'") {
		t.Fatal("UNSET: the installer does not say UNSET")
	}
	dir, out, err := genInstallers(t, keyFile(aPub, bPub))
	if err != nil {
		t.Fatalf("two keys: %v\n%s", err, out)
	}
	want := "RELEASE_PUBKEYS='" + release.EncodePublicKey(aPub) + " " + release.EncodePublicKey(bPub) + "'"
	if data, _ := os.ReadFile(filepath.Join(dir, "install.sh")); !strings.Contains(string(data), want) {
		t.Errorf("install.sh does not carry both keys (%s)", want)
	}
	for name, keys := range map[string]string{
		"one key":        release.EncodePublicKey(aPub) + "\n",
		"three keys":     keyFile(aPub, bPub) + release.EncodePublicKey(cPub) + "\n",
		"the same key":   keyFile(aPub, aPub),
		"a short key":    release.EncodePublicKey(aPub) + "\nAAAA\n",
		"UNSET and more": "UNSET\n" + release.EncodePublicKey(aPub) + "\n",
		"no key line":    "# nothing\n",
	} {
		if _, out, err := genInstallers(t, keys); err == nil {
			t.Errorf("%s: accepted\n%s", name, out)
		}
	}
}

// curl 8.14 ends with 0 on an HTTP error when --retry is given: the
// installer must still report the failed download, not a bad signature.
func TestInstallerReportsADownloadThatLeftNoFile(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "curl"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil { //nolint:gosec // G306: an executable
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "../install.sh", "--no-service", "--allow-unverified")
	cmd.Env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "LANG=C"}
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "Could not download https://get.koecode.ai/stable.json.") {
		t.Fatalf("err %v, output:\n%s", err, out)
	}
}

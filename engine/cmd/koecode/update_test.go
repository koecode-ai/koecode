// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/packaging/keys"
)

// The command's tests run `koecode update` in the test process against a
// local manifest server with a key made in the test (updateCmdHooks). The
// real binaries, with the key stamped at build time, are tested in
// e2e/update_test.go.

type updateSite struct {
	t    *testing.T
	srv  *httptest.Server
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey

	mu    sync.Mutex
	files map[string][]byte
	paths []string
}

func newUpdateSite(t *testing.T) *updateSite {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &updateSite{t: t, pub: pub, priv: priv, files: map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.URL.Path)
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

// publish signs <channel>.json announcing version, with a fake binary that
// says it.
func (s *updateSite) publish(channel, version string) {
	s.t.Helper()
	bin := fakecli.Engine(s.t, version)
	sum := sha256.Sum256(bin)
	m := release.Manifest{Schema: 1, Channel: channel, Version: version, Platforms: map[string]release.Artifact{
		runtime.GOOS + "-" + runtime.GOARCH: {URL: "releases/" + version + "/koecode", Size: int64(len(bin)), SHA256: hex.EncodeToString(sum[:])},
	}}
	body, err := json.Marshal(m)
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["/releases/"+version+"/koecode"] = bin
	s.files["/"+channel+".json"] = body
	s.files["/"+channel+".json.sig"] = release.Sign(s.priv, body)
}

func (s *updateSite) requested() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

// binaryFetches is how many times the site served a binary.
func (s *updateSite) binaryFetches() int {
	n := 0
	for _, p := range s.requested() {
		if strings.HasPrefix(p, "/releases/") {
			n++
		}
	}
	return n
}

func (s *updateSite) downloadedBinary() bool {
	for _, p := range s.requested() {
		if strings.HasPrefix(p, "/releases/") {
			return true
		}
	}
	return false
}

// updateFixture is an installed fake binary of version, a data directory
// and the hooks of the command pointed at site.
type updateFixture struct {
	exe  string
	data string
	dirs platform.Dirs
}

func newUpdateFixture(t *testing.T, s *updateSite, version string) *updateFixture {
	t.Helper()
	// A short data directory: the engine's socket goes in it.
	f := &updateFixture{exe: filepath.Join(t.TempDir(), "koecode"), data: testutil.SocketDir(t)}
	if err := os.WriteFile(f.exe, fakecli.Engine(t, version), 0o755); err != nil {
		t.Fatal(err)
	}
	dirs, err := platform.DefaultDirs(f.data)
	if err != nil {
		t.Fatal(err)
	}
	f.dirs = dirs
	h := &updateCmdHooks{exe: f.exe, version: version, started: time.Now().Add(-time.Second), key: s.pub,
		getenv: func(k string) string {
			if k == updater.BaseEnv {
				return s.srv.URL
			}
			return ""
		}}
	testHooks.update = h
	t.Cleanup(func() { testHooks.update = nil })
	return f
}

func (f *updateFixture) run(args ...string) (int, string, string) {
	return runCLI(append(append([]string{"update"}, args...), "--data-dir", f.data)...)
}

func (f *updateFixture) installed(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(f.exe)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestUpdateCommandApplies(t *testing.T) {
	s := newUpdateSite(t)
	s.publish("stable", "0.5.0")
	f := newUpdateFixture(t, s, "0.4.0")
	code, out, errOut := f.run()
	if code != 0 {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"Installed version: 0.4.0", "Latest version: 0.5.0", "Engine updated from version 0.4.0 to 0.5.0", "next start"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !bytes.Equal(f.installed(t), fakecli.Engine(t, "0.5.0")) {
		t.Errorf("installed binary is not 0.5.0's")
	}
	m, err := updater.ReadMarker(f.dirs.State)
	if err != nil || m == nil || m.From != "0.4.0" || m.To != "0.5.0" {
		t.Fatalf("marker %+v, %v", m, err)
	}
	ents, _ := os.ReadDir(filepath.Dir(f.exe))
	for _, e := range ents {
		if e.Name() != "koecode" && e.Name() != filepath.Base(m.Previous) {
			t.Errorf("left in the binary's directory: %s", e.Name())
		}
	}
	// The old process again: the binary is no longer its version.
	code, _, errOut = f.run()
	if code != 1 || !strings.Contains(errOut, "an update to version 0.5.0 is already installed") {
		t.Errorf("second update by the old process: code %d, %s", code, errOut)
	}
}

func TestUpdateCommandUpToDateAndCheck(t *testing.T) {
	s := newUpdateSite(t)
	s.publish("stable", "0.4.0")
	f := newUpdateFixture(t, s, "0.4.0")
	code, out, errOut := f.run()
	if code != 0 || !strings.Contains(out, "The engine is up to date") {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if s.downloadedBinary() {
		t.Error("up to date, yet a binary was downloaded")
	}

	s.publish("stable", "0.6.0")
	code, out, errOut = f.run("--check")
	if code != 0 || !strings.Contains(out, "Latest version: 0.6.0") || !strings.Contains(out, "An update from 0.4.0 to 0.6.0 is available") {
		t.Fatalf("check: code %d\n%s%s", code, out, errOut)
	}
	if s.downloadedBinary() || !bytes.Equal(f.installed(t), fakecli.Engine(t, "0.4.0")) {
		t.Error("--check downloaded or changed the binary")
	}
	if m, _ := updater.ReadMarker(f.dirs.State); m != nil {
		t.Errorf("--check wrote a marker: %+v", m)
	}
}

func TestUpdateCommandBadSignature(t *testing.T) {
	s := newUpdateSite(t)
	s.publish("stable", "0.5.0")
	s.mu.Lock()
	s.files["/stable.json"] = bytes.Replace(s.files["/stable.json"], []byte("0.5.0"), []byte("0.5.1"), 1)
	s.mu.Unlock()
	f := newUpdateFixture(t, s, "0.4.0")
	code, _, errOut := f.run()
	if code == 0 || !strings.Contains(errOut, "the manifest's signature is not valid") || !strings.Contains(errOut, "Detail:") {
		t.Fatalf("code %d, %s", code, errOut)
	}
	if !bytes.Equal(f.installed(t), fakecli.Engine(t, "0.4.0")) {
		t.Error("installed binary changed")
	}
}

// TestUpdateCommandSocketNotAnEngine: something listens on the engine's
// socket but does not answer as an engine: `koecode update` asks it and
// fails, downloading nothing; --check runs in the process anyway.
func TestUpdateCommandSocketNotAnEngine(t *testing.T) {
	s := newUpdateSite(t)
	s.publish("stable", "0.5.0")
	f := newUpdateFixture(t, s, "0.4.0")
	if err := f.dirs.Ensure(); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(f.dirs.State, SocketName)
	l, _, err := platform.ListenLocal(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	code, _, errOut := f.run()
	if code != 1 || !strings.Contains(errOut, "no engine is running at") || s.downloadedBinary() {
		t.Fatalf("code %d, %s", code, errOut)
	}
	// --check changes nothing: it runs with the engine running too.
	if code, out, _ := f.run("--check"); code != 0 || !strings.Contains(out, "An update from") {
		t.Fatalf("check: code %d\n%s", code, out)
	}
}

// TestUpdateCommandDisabled: a dev build, with no key.
func TestUpdateCommandDisabled(t *testing.T) {
	s := newUpdateSite(t)
	s.publish("stable", "0.5.0")

	t.Run("dev", func(t *testing.T) {
		f := newUpdateFixture(t, s, "dev")
		testHooks.update.version = "dev"
		code, out, _ := f.run("--check")
		if code != 0 || !strings.Contains(out, "Installed version: dev") || !strings.Contains(out, "this is a development build") {
			t.Fatalf("check: code %d\n%s", code, out)
		}
		code, _, errOut := f.run()
		if code != 1 || !strings.Contains(errOut, "this is a development build") {
			t.Fatalf("update: code %d, %s", code, errOut)
		}
	})
	t.Run("no key", func(t *testing.T) {
		// A build whose key file is UNSET: not configured.
		pub := keys.ReleasePub
		t.Cleanup(func() { keys.ReleasePub = pub })
		keys.ReleasePub = []byte(release.KeyUnset + "\n")
		f := newUpdateFixture(t, s, "0.4.0")
		testHooks.update.key = nil
		code, _, errOut := f.run()
		if code != 1 || !strings.Contains(errOut, "updates are not configured in this binary") {
			t.Fatalf("code %d, %s", code, errOut)
		}
	})
	t.Run("inside the app", func(t *testing.T) {
		f := newUpdateFixture(t, s, "0.4.0")
		app := filepath.Join(t.TempDir(), "KoeCode.app", "Contents", "Resources")
		if err := os.MkdirAll(app, 0o755); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(app, "koecode")
		if err := os.WriteFile(exe, fakecli.Engine(t, "0.4.0"), 0o755); err != nil {
			t.Fatal(err)
		}
		testHooks.update.exe = exe
		code, _, errOut := f.run()
		if code != 1 || !strings.Contains(errOut, "part of a KoeCode desktop app: the desktop app updates this engine") {
			t.Fatalf("code %d, %s", code, errOut)
		}
		if s.downloadedBinary() || !bytes.Equal(mustReadFile(t, exe), fakecli.Engine(t, "0.4.0")) {
			t.Error("the app's engine was updated")
		}
	})
	if len(s.requested()) != 0 {
		t.Errorf("a disabled updater asked the server: %v", s.requested())
	}
}

func mustReadFile(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

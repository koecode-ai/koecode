// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// The end-to-end tests of `koecode update` with the engine stopped: real
// koecode binaries, built with the test key stamped in (-tags
// koecode_testkey, internal/updater/key_testkey.go) and their version,
// update themselves from a local manifest server signed with that key. Every
// refusal leaves the installed binary byte for byte as it was.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testbin"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/enginetest"
)

// exeName is the installed binary's file name.
var exeName = testbin.ExeName("koecode")

// Versions of the binaries the tests build.
const (
	updVersionA = "0.90.0"
	updVersionB = "0.91.0"
)

// updBuilds holds the test key and the binaries built with it, once per
// test binary, in one folder removed when the tests end.
var updBuilds struct {
	mu   sync.Mutex
	dir  string
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
	bins map[string]string
}

// updKeySeed is the seed of the test key pair. It is fixed: the key is
// stamped into the binaries the tests build (ldflags), and a new key per
// run made Go link and cache them again every time (about 0.2 GB of build
// cache a run with nothing changed). Only koecode_testkey builds trust it.
var updKeySeed = []byte("koecode e2e update test key seed")

// updateKey is the test key pair the binaries trust.
func updateKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	updBuilds.mu.Lock()
	defer updBuilds.mu.Unlock()
	if updBuilds.pub == nil {
		priv := ed25519.NewKeyFromSeed(updKeySeed)
		updBuilds.pub, updBuilds.priv = priv.Public().(ed25519.PublicKey), priv
	}
	return updBuilds.pub, updBuilds.priv
}

// buildUpdateBinary builds koecode with version and the test key stamped
// in (and ldflags, such as a shorter watchdog deadline), as the harness's
// is built (-tags e2e: cmd/koecode/wake_e2e.go), once per test
// binary, and returns its path.
func buildUpdateBinary(t *testing.T, version string, ldflags ...string) string {
	t.Helper()
	pub, _ := updateKey(t)
	updBuilds.mu.Lock()
	defer updBuilds.mu.Unlock()
	id := version + " " + strings.Join(ldflags, " ")
	if p, ok := updBuilds.bins[id]; ok {
		return p
	}
	if updBuilds.dir == "" {
		dir, err := os.MkdirTemp("", "koecode-update-e2e-")
		if err != nil {
			t.Fatal(err)
		}
		updBuilds.dir = dir
		updBuilds.bins = map[string]string{}
		afterRun = append(afterRun, func() { os.RemoveAll(dir) })
	}
	out := filepath.Join(updBuilds.dir, testbin.ExeName("koecode-"+strings.NewReplacer("/", "_", " ", "_", "=", "_").Replace(id)))
	flags := append([]string{
		"-X main.version=" + version,
		"-X koecode.ai/engine/internal/updater.testKey=" + release.EncodePublicKey(pub),
	}, ldflags...)
	cmd := exec.Command("go", "build", "-tags", "e2e,koecode_testkey", "-ldflags", strings.Join(flags, " "), "-o", out, "koecode.ai/engine/cmd/koecode")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building koecode %s: %v\n%s", version, err, b)
	}
	updBuilds.bins[id] = out
	return out
}

// updSite is a local get.koecode.ai: path → content, and the paths asked.
type updSite struct {
	t   *testing.T
	srv *httptest.Server

	mu    sync.Mutex
	files map[string][]byte
	paths []string
}

func newUpdSite(t *testing.T) *updSite {
	t.Helper()
	s := &updSite{t: t, files: map[string][]byte{}}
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

// updPublish changes what publish serves, for the refusals.
type updPublish struct {
	declaredChannel string             // the channel inside the manifest, if not the served one
	signer          ed25519.PrivateKey // if not the test key
	afterSign       func([]byte) []byte
	size            int64  // declared, if not the binary's
	sha             string // declared, if not the binary's
}

// publish serves <channel>.json announcing version with bin as this
// system's binary, signed with the test key.
func (s *updSite) publish(channel, version string, bin []byte, o updPublish) {
	s.t.Helper()
	_, priv := updateKey(s.t)
	sum := sha256.Sum256(bin)
	a := release.Artifact{URL: "releases/" + version + "/koecode", Size: int64(len(bin)), SHA256: hex.EncodeToString(sum[:])}
	if o.size != 0 {
		a.Size = o.size
	}
	if o.sha != "" {
		a.SHA256 = o.sha
	}
	declared := channel
	if o.declaredChannel != "" {
		declared = o.declaredChannel
	}
	m := release.Manifest{Schema: 1, Channel: declared, Version: version, Published: "2026-11-13T10:00:00Z",
		Platforms: map[string]release.Artifact{runtime.GOOS + "-" + runtime.GOARCH: a}}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		s.t.Fatal(err)
	}
	body = append(body, '\n')
	if o.signer != nil {
		priv = o.signer
	}
	sig := release.Sign(priv, body)
	if o.afterSign != nil {
		body = o.afterSign(body)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["/releases/"+version+"/koecode"] = bin
	s.files["/"+channel+".json"] = body
	s.files["/"+channel+".json.sig"] = sig
}

func (s *updSite) downloadedBinary() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.paths, func(p string) bool { return strings.HasPrefix(p, "/releases/") })
}

// updInstall is an engine installed as a user would have it: the binary in
// a bin folder of its own and a data folder, against site.
type updInstall struct {
	exe  string
	data string
	home string
	site *updSite
}

// installUpdateBinary copies bin into a fresh bin folder as koecode
// (koecode.exe on Windows: exeName).
func installUpdateBinary(t *testing.T, s *updSite, bin string) *updInstall {
	t.Helper()
	b, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	in := &updInstall{exe: filepath.Join(t.TempDir(), "bin", exeName), data: testutil.SocketDir(t), home: t.TempDir(), site: s}
	if err := os.MkdirAll(filepath.Dir(in.exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return in
}

func (in *updInstall) env() []string {
	return append(enginetest.HomeEnv(in.home),
		"PATH="+os.Getenv("PATH"),
		"TMPDIR="+os.TempDir(),
		updater.BaseEnv+"="+in.site.srv.URL,
	)
}

// run runs the installed koecode with args and the data folder.
func (in *updInstall) run(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmd := exec.Command(in.exe, append(args, "--data-dir", in.data)...)
	cmd.Env = in.env()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		t.Fatalf("koecode %v: %v", args, err)
	}
	return code, out.String(), errb.String()
}

// version is what `koecode version` says the installed binary is.
func (in *updInstall) version(t *testing.T) string {
	t.Helper()
	_, out, _ := in.run(t, "version")
	f := strings.Fields(out)
	if len(f) < 2 || f[0] != "koecode" {
		t.Fatalf("koecode version said %q", out)
	}
	return f[1]
}

func (in *updInstall) binDir(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Dir(in.exe))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		// The engine installs its Windows terminal beside the executable.
		if runtime.GOOS == "windows" && e.IsDir() && strings.HasPrefix(e.Name(), "koecode-conpty-") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func (in *updInstall) marker(t *testing.T) *updater.Marker {
	t.Helper()
	// --data-dir is both the config and the state folder.
	m, err := updater.ReadMarker(in.data)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// unchanged checks the installed binary is want byte for byte, alone in its
// folder, with no marker.
func (in *updInstall) unchanged(t *testing.T, want []byte) {
	t.Helper()
	got, err := os.ReadFile(in.exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("the installed binary changed")
	}
	if names := in.binDir(t); !slices.Equal(names, []string{exeName}) {
		t.Errorf("the bin folder holds %v, want only %s", names, exeName)
	}
	if m := in.marker(t); m != nil {
		t.Errorf("marker written: %+v", m)
	}
}

// TestUpdateApplies: koecode update with the engine stopped installs the
// channel's newer version, and the engine's next start confirms it, in
// under 15 s.
func TestUpdateApplies(t *testing.T) {
	binA, binB := buildUpdateBinary(t, updVersionA), buildUpdateBinary(t, updVersionB)
	bytesB, err := os.ReadFile(binB)
	if err != nil {
		t.Fatal(err)
	}
	s := newUpdSite(t)
	s.publish("stable", updVersionB, bytesB, updPublish{})
	in := installUpdateBinary(t, s, binA)
	if v := in.version(t); v != updVersionA {
		t.Fatalf("installed version %s", v)
	}

	asked := time.Now()
	code, out, errOut := in.run(t, "update")
	if code != 0 {
		t.Fatalf("update: code %d\n%s%s", code, out, errOut)
	}
	t.Logf("koecode update:\n%s", out)
	if want := "Engine updated from version " + updVersionA + " to " + updVersionB; !strings.Contains(out, want) {
		t.Errorf("output lacks %q:\n%s", want, out)
	}
	if v := in.version(t); v != updVersionB {
		t.Fatalf("after updating, koecode version says %s", v)
	}
	// No temporary file: the copy of A, this data folder's own, waits for B
	// to confirm, and the marker names it.
	previous := filepath.Base(updater.PreviousPath(in.exe, in.data))
	if names := in.binDir(t); !slices.Equal(names, []string{exeName, previous}) {
		t.Errorf("the bin folder holds %v, want %s and %s", names, exeName, previous)
	}
	m := in.marker(t)
	if m == nil || m.From != updVersionA || m.To != updVersionB || filepath.Base(m.Previous) != previous {
		t.Fatalf("marker %+v, want the copy %s", m, previous)
	}
	bytesA, err := os.ReadFile(binA)
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(m.Previous); err != nil || !bytes.Equal(kept, bytesA) {
		t.Errorf("the copy is not version %s's binary (%v)", updVersionA, err)
	}

	// The engine's next start is B's trial: it listens and confirms.
	sock := filepath.Join(testutil.SocketDir(t), "e.sock")
	serve := exec.Command(in.exe, append([]string{"serve", "--data-dir", in.data, "--socket", sock, "--listen", "none"}, noDefaultRelay...)...)
	serve.Env = in.env()
	var serveErr bytes.Buffer
	serve.Stdout, serve.Stderr = &serveErr, &serveErr
	if err := serve.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		enginetest.Terminate(serve.Process)
		done := make(chan struct{})
		go func() { _ = serve.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(stopTimeout):
			_ = serve.Process.Kill()
			<-done
		}
	})
	// Confirming removes the marker, then the copy of A.
	testutil.Eventually(t, "B confirms", 15*time.Second, func() bool {
		return in.marker(t) == nil && slices.Equal(in.binDir(t), []string{exeName})
	})
	t.Logf("from koecode update to B confirmed: %s (want under 15 s)", time.Since(asked).Round(10*time.Millisecond))
	if names := in.binDir(t); !slices.Equal(names, []string{exeName}) {
		t.Errorf("after confirming, the bin folder holds %v", names)
	}
	if runtime.GOOS == "windows" {
		dirs, err := filepath.Glob(filepath.Join(filepath.Dir(in.exe), "koecode-conpty-*"))
		if err != nil || len(dirs) != 1 {
			t.Fatalf("ConPTY after signed update: %v (%v)", dirs, err)
		}
		for _, file := range []string{"conpty.dll", "OpenConsole.exe"} {
			if _, err := os.Stat(filepath.Join(dirs[0], file)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Up to date now, with nothing downloaded again.
	code, out, _ = in.run(t, "update", "--check")
	if code != 0 || !strings.Contains(out, "The engine is up to date") {
		t.Errorf("check after updating: code %d\n%s", code, out)
	}
}

// TestUpdateCheck: --check says the versions and that there is an update,
// and downloads and changes nothing.
func TestUpdateCheck(t *testing.T) {
	binA := buildUpdateBinary(t, updVersionA)
	bytesA, err := os.ReadFile(binA)
	if err != nil {
		t.Fatal(err)
	}
	s := newUpdSite(t)
	s.publish("stable", updVersionB, []byte("not downloaded"), updPublish{})
	in := installUpdateBinary(t, s, binA)
	code, out, errOut := in.run(t, "update", "--check")
	if code != 0 {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	t.Logf("koecode update --check:\n%s", out)
	for _, want := range []string{"Installed version: " + updVersionA, "Latest version: " + updVersionB, "An update from " + updVersionA + " to " + updVersionB + " is available"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if s.downloadedBinary() {
		t.Error("--check downloaded the binary")
	}
	in.unchanged(t, bytesA)
}

// TestUpdateRefusals: no manifest with a bad signature, of another channel
// or of a version not newer, and no binary with another hash, size or
// version, replaces the installed binary.
func TestUpdateRefusals(t *testing.T) {
	binA, binB := buildUpdateBinary(t, updVersionA), buildUpdateBinary(t, updVersionB)
	bytesA, err := os.ReadFile(binA)
	if err != nil {
		t.Fatal(err)
	}
	bytesB, err := os.ReadFile(binB)
	if err != nil {
		t.Fatal(err)
	}
	_, otherKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		publish    func(s *updSite)
		code       int
		want       string // in stdout when code is 0, else in stderr
		downloaded bool   // whether the binary may be requested
	}{
		{"other key", func(s *updSite) {
			s.publish("stable", updVersionB, bytesB, updPublish{signer: otherKey})
		}, 1, "the manifest's signature is not valid", false},
		{"byte changed after signing", func(s *updSite) {
			s.publish("stable", updVersionB, bytesB, updPublish{afterSign: func(b []byte) []byte {
				return bytes.Replace(b, []byte(updVersionB), []byte("0.99.0"), 1)
			}})
		}, 1, "the manifest's signature is not valid", false},
		{"other channel", func(s *updSite) {
			s.publish("stable", updVersionB, bytesB, updPublish{declaredChannel: "beta"})
		}, 1, "the manifest received is of another channel", false},
		{"sha256", func(s *updSite) {
			s.publish("stable", updVersionB, bytesB, updPublish{sha: strings.Repeat("0", 64)})
		}, 1, "the downloaded binary's SHA-256 is not the manifest's", true},
		{"size", func(s *updSite) {
			s.publish("stable", updVersionB, bytesB, updPublish{size: int64(len(bytesB)) + 1})
		}, 1, "size is not the manifest's", true},
		{"says another version", func(s *updSite) {
			// A's binary announced as B: it says A when asked.
			s.publish("stable", updVersionB, bytesA, updPublish{})
		}, 1, "does not run or does not say the announced version", true},
		{"does not run", func(s *updSite) {
			s.publish("stable", updVersionB, []byte("#!/bin/sh\nexit 1\n"), updPublish{})
		}, 1, "does not run or does not say the announced version", true},
		{"same version", func(s *updSite) {
			s.publish("stable", updVersionA, bytesA, updPublish{})
		}, 0, "The engine is up to date", false},
		{"older version (replayed manifest)", func(s *updSite) {
			s.publish("stable", "0.89.0", []byte("old"), updPublish{})
		}, 0, "The engine is up to date", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newUpdSite(t)
			c.publish(s)
			in := installUpdateBinary(t, s, binA)
			code, out, errOut := in.run(t, "update")
			got := out
			if c.code != 0 {
				got = errOut
			}
			if code != c.code || !strings.Contains(got, c.want) {
				t.Errorf("code %d (want %d), output lacks %q:\n%s%s", code, c.code, c.want, out, errOut)
			}
			t.Logf("%s: exit %d\n%s%s", c.name, code, out, errOut)
			if !c.downloaded && s.downloadedBinary() {
				t.Error("the binary was downloaded")
			}
			in.unchanged(t, bytesA)
			if v := in.version(t); v != updVersionA {
				t.Errorf("koecode version says %s", v)
			}
		})
	}
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/testutil/denied"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// exeName is the installed binary's file name: with .exe on Windows, which
// runs only such a file.
var exeName = testbin.ExeName("koecode")

// selfBinary is this test binary's bytes, which TestMain reads.
var selfBinary []byte

// TestMain runs the tests, with this test binary's bytes read.
func TestMain(m *testing.M) {
	exe, err := os.Executable()
	if err == nil {
		selfBinary, err = os.ReadFile(exe)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "updater tests:", err)
		os.Exit(2)
	}
	testbin.Main(m)
}

// describe says which binary b is, for a failure: the fake's Spec, or its
// size.
func describe(b []byte) string {
	if s, ok := fakecli.SpecOf(b); ok {
		return fmt.Sprintf("fake %+v", s)
	}
	return fmt.Sprintf("%d bytes", len(b))
}

// site is a local manifest server: path → content, and a log of the paths
// asked for.
type site struct {
	t     *testing.T
	srv   *httptest.Server
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
	mu    sync.Mutex
	files map[string][]byte
	log   []string
	ua    []string
	// cut, when set, makes the binary's answer stop after half its bytes.
	cut bool
	// conns counts the connections the server accepted.
	conns int
}

func newSite(t *testing.T) *site {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &site{t: t, priv: priv, pub: pub, files: map[string][]byte{}}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.log = append(s.log, r.URL.RequestURI())
		s.ua = append(s.ua, r.UserAgent())
		data, ok := s.files[r.URL.Path]
		cut := s.cut && strings.HasPrefix(r.URL.Path, "/releases/")
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		if cut {
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data[:len(data)/2])
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					c.Close()
				}
			}
			return
		}
		_, _ = w.Write(data)
	}))
	s.srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			s.mu.Lock()
			s.conns++
			s.mu.Unlock()
		}
	}
	s.srv.Start()
	t.Cleanup(s.srv.Close)
	return s
}

func (s *site) connections() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns
}

func (s *site) put(path string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[path] = data
}

func (s *site) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.log)
}

func (s *site) downloadedBinary() bool {
	for _, p := range s.requests() {
		if strings.HasPrefix(p, "/releases/") {
			return true
		}
	}
	return false
}

// publishOpts change what publish writes, for the negative tests.
type publishOpts struct {
	channelInside string // declared channel, if not the served one
	signer        ed25519.PrivateKey
	afterSign     func([]byte) []byte
	binary        []byte // served binary, if not the one described
	size          int64  // declared size, if not the real one
	sha           string // declared sha256, if not the real one
	platform      string // platform key, if not this system's
	absoluteURL   bool
}

// publish puts <channel>.json, its signature and a binary that says
// version under releases/<version>/.
func (s *site) publish(channel, version string, o publishOpts) {
	s.t.Helper()
	bin := fakecli.Engine(s.t, version)
	sum := sha256.Sum256(bin)
	a := release.Artifact{URL: "releases/" + version + "/koecode", Size: int64(len(bin)), SHA256: hex.EncodeToString(sum[:])}
	if o.absoluteURL {
		a.URL = s.srv.URL + "/" + a.URL
	}
	if o.size != 0 {
		a.Size = o.size
	}
	if o.sha != "" {
		a.SHA256 = o.sha
	}
	served := bin
	if o.binary != nil {
		served = o.binary
	}
	s.put("/releases/"+version+"/koecode", served)
	plat := o.platform
	if plat == "" {
		plat = runtime.GOOS + "-" + runtime.GOARCH
	}
	declared := channel
	if o.channelInside != "" {
		declared = o.channelInside
	}
	m := release.Manifest{Schema: 1, Channel: declared, Version: version, Published: "2026-11-13T10:00:00Z",
		Platforms: map[string]release.Artifact{plat: a}}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		s.t.Fatal(err)
	}
	body = append(body, '\n')
	signer := s.priv
	if o.signer != nil {
		signer = o.signer
	}
	sig := release.Sign(signer, body)
	if o.afterSign != nil {
		body = o.afterSign(body)
	}
	s.put("/"+channel+".json", body)
	s.put("/"+channel+".json.sig", sig)
}

// install puts a fake binary of version in a fresh directory and returns
// its path and the state directory.
func install(t *testing.T, version string) (exe, state string) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, exeName)
	if err := os.WriteFile(exe, fakecli.Engine(t, version), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe, filepath.Join(t.TempDir(), "state")
}

func (s *site) updater(t *testing.T, exe, state, version string, mod ...func(*Config)) *Updater {
	t.Helper()
	cfg := Config{Base: s.srv.URL, Keys: []ed25519.PublicKey{s.pub}, Version: version, Exe: exe, StateDir: state}
	for _, f := range mod {
		f(&cfg)
	}
	u, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

// unchanged checks the installed binary is still version's, byte for byte,
// alone in its directory, with no marker.
func unchanged(t *testing.T, exe, state, version string) {
	t.Helper()
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, fakecli.Engine(t, version)) {
		t.Errorf("installed binary changed: %s", describe(got))
	}
	if names := dirNames(t, filepath.Dir(exe)); !slices.Equal(names, []string{exeName}) {
		t.Errorf("binary directory holds %v, want only %s", names, exeName)
	}
	if m, err := ReadMarker(state); err != nil || m != nil {
		t.Errorf("marker = %+v, %v; want none", m, err)
	}
}

func TestUpdateInstallsNewerVersion(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")

	res, err := u.Apply(context.Background(), ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.UpToDate || res.Marker == nil {
		t.Fatalf("result = %+v", res)
	}
	got, _ := os.ReadFile(exe)
	if !bytes.Equal(got, fakecli.Engine(t, "0.5.0")) {
		t.Errorf("installed = %s", describe(got))
	}
	prev, _ := os.ReadFile(PreviousPath(exe, state))
	if !bytes.Equal(prev, fakecli.Engine(t, "0.4.0")) {
		t.Errorf("previous copy = %s", describe(prev))
	}
	if names := dirNames(t, filepath.Dir(exe)); !slices.Equal(names, []string{exeName, filepath.Base(PreviousPath(exe, state))}) {
		t.Errorf("binary directory holds %v", names)
	}
	if left := LeftoverDownloads(exe); len(left) != 0 {
		t.Errorf("leftover downloads %v", left)
	}
	if !platform.IsExecutable(exe) {
		t.Errorf("installed binary not executable")
	}
	m, err := ReadMarker(state)
	if err != nil || m == nil {
		t.Fatalf("marker = %v, %v", m, err)
	}
	if m.From != "0.4.0" || m.To != "0.5.0" || m.Exe != u.Exe() || m.Previous != PreviousPath(u.Exe(), state) || m.Attempts != 0 || m.Started.IsZero() {
		t.Errorf("marker = %+v", m)
	}
	// Windows has no POSIX modes: the file takes its folder's access list.
	fi, err := os.Stat(filepath.Join(state, MarkerFile))
	if err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("marker file mode %v, %v", fi.Mode(), err)
	}
}

// TestDownloadKeepsTheExtension: the download of koecode.exe ends in .exe,
// as Windows wants of a program it runs (the preflight), and is a
// leftover a start would delete.
func TestDownloadKeepsTheExtension(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	dir := t.TempDir()
	exe := filepath.Join(dir, "koecode.exe")
	if err := os.WriteFile(exe, fakecli.Engine(t, "0.4.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := s.updater(t, exe, filepath.Join(t.TempDir(), "state"), "0.4.0")
	res, err := u.Stage(context.Background(), ApplyOptions{}, nil)
	if err != nil || res.Staged == nil {
		t.Fatalf("stage = %+v, %v", res, err)
	}
	defer res.Staged.Discard()
	if name := filepath.Base(res.Staged.Path); !strings.HasPrefix(name, ".koecode.exe.update-") || filepath.Ext(name) != ".exe" {
		t.Errorf("download named %s", name)
	}
	if left := LeftoverDownloads(u.Exe()); !slices.Equal(left, []string{res.Staged.Path}) {
		t.Errorf("leftovers %v, want the download", left)
	}
}

func TestUpdateRefusesBadSignature(t *testing.T) {
	_, other, _ := ed25519.GenerateKey(nil)
	cases := map[string]publishOpts{
		"other key":          {signer: other},
		"byte after signing": {afterSign: func(b []byte) []byte { b = slices.Clone(b); b[len(b)/2] ^= 1; return b }},
		"space before":       {afterSign: func(b []byte) []byte { return append([]byte(" "), b...) }},
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			s := newSite(t)
			s.publish("stable", "0.5.0", o)
			exe, state := install(t, "0.4.0")
			_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
			if KindOf(err) != ErrBadSignature {
				t.Fatalf("err = %v, want bad signature", err)
			}
			unchanged(t, exe, state, "0.4.0")
			if s.downloadedBinary() {
				t.Error("a binary was downloaded")
			}
		})
	}
	t.Run("garbage signature", func(t *testing.T) {
		s := newSite(t)
		s.publish("stable", "0.5.0", publishOpts{})
		s.put("/stable.json.sig", []byte("not base64!\n"))
		exe, state := install(t, "0.4.0")
		_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
		if KindOf(err) != ErrBadSignature {
			t.Fatalf("err = %v", err)
		}
		unchanged(t, exe, state, "0.4.0")
	})
}

func TestUpdateRefusesBadBinary(t *testing.T) {
	bin := fakecli.Engine(t, "0.5.0")
	flipped := slices.Clone(bin)
	flipped[len(flipped)-2] ^= 0x20
	failing := fakecli.Binary(t, fakecli.Spec{Exit: 1})
	cases := []struct {
		name string
		o    publishOpts
		cut  bool
		kind Kind
	}{
		{"sha256", publishOpts{binary: flipped}, false, ErrHash},
		{"declared sha256", publishOpts{sha: strings.Repeat("0", 64)}, false, ErrHash},
		{"longer", publishOpts{binary: append(slices.Clone(bin), '\n')}, false, ErrSize},
		{"shorter", publishOpts{binary: bin[:len(bin)-1]}, false, ErrSize},
		{"declared size", publishOpts{size: int64(len(bin)) + 1}, false, ErrSize},
		{"cut", publishOpts{}, true, ErrDownload},
		{"does not run", publishOpts{binary: []byte("\x7fELF garbage"), sha: sha(t, []byte("\x7fELF garbage")), size: 12}, false, ErrPreflight},
		{"other version", publishOpts{binary: fakecli.Engine(t, "0.5.1"), sha: sha(t, fakecli.Engine(t, "0.5.1")), size: int64(len(fakecli.Engine(t, "0.5.1")))}, false, ErrPreflight},
		{"exits with error", publishOpts{binary: failing, sha: sha(t, failing), size: int64(len(failing))}, false, ErrPreflight},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newSite(t)
			s.publish("stable", "0.5.0", c.o)
			s.cut = c.cut
			exe, state := install(t, "0.4.0")
			_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
			if k := KindOf(err); k != c.kind && !(c.cut && k == ErrSize) {
				t.Fatalf("err = %v (kind %v), want %v", err, k, c.kind)
			}
			unchanged(t, exe, state, "0.4.0")
		})
	}
}

func sha(t *testing.T, b []byte) string {
	t.Helper()
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TestUpdateUpToDate: also with a replayed old manifest.
func TestUpdateUpToDate(t *testing.T) {
	for _, v := range []string{"0.4.0", "0.3.9", "0.4.0-beta.2"} {
		t.Run(v, func(t *testing.T) {
			s := newSite(t)
			s.publish("stable", v, publishOpts{})
			exe, state := install(t, "0.4.0")
			res, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !res.UpToDate || res.Marker != nil || res.Check.Available != v || res.Check.Newer {
				t.Errorf("result = %+v", res)
			}
			unchanged(t, exe, state, "0.4.0")
			if s.downloadedBinary() {
				t.Error("a binary was downloaded")
			}
		})
	}
}

func TestCheckOnly(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")
	c, err := u.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c.Installed != "0.4.0" || c.Available != "0.5.0" || !c.Newer || c.Artifact == nil {
		t.Errorf("check = %+v", c)
	}
	if want := s.srv.URL + "/releases/0.5.0/koecode"; c.Artifact.URL != want {
		t.Errorf("artifact url %s, want %s", c.Artifact.URL, want)
	}
	unchanged(t, exe, state, "0.4.0")
	if got := s.requests(); !slices.Equal(got, []string{"/stable.json", "/stable.json.sig"}) {
		t.Errorf("requests %v", got)
	}
	for _, ua := range s.ua {
		if want := "koecode/0.4.0 (" + runtime.GOOS + "; " + runtime.GOARCH + ")"; ua != want {
			t.Errorf("user agent %q, want %q", ua, want)
		}
	}
}

func TestUpdateRefusesOtherChannel(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{channelInside: "beta"})
	exe, state := install(t, "0.4.0")
	_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrWrongChannel {
		t.Fatalf("err = %v", err)
	}
	unchanged(t, exe, state, "0.4.0")
}

func TestUpdateNoPlatform(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{platform: "plan9-amd64"})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")
	c, err := u.Check(context.Background())
	if err != nil || c.Artifact != nil || !c.Newer {
		t.Fatalf("check = %+v, %v", c, err)
	}
	_, err = u.Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrNoPlatform {
		t.Fatalf("err = %v", err)
	}
	unchanged(t, exe, state, "0.4.0")
	if s.downloadedBinary() {
		t.Error("a binary was downloaded")
	}
}

// TestUpdateFetchErrors: the fetch errors, as the updater sees them.
func TestUpdateFetchErrors(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "0.4.0")
	_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrFetch || !strings.Contains(err.Error(), "404") {
		t.Fatalf("err = %v", err)
	}
	s.put("/stable.json", bytes.Repeat([]byte("x"), maxManifest+1))
	_, err = s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrFetch {
		t.Fatalf("err = %v", err)
	}
	_, err = s.updater(t, exe, state, "0.4.0", func(c *Config) { c.Base = "http://127.0.0.1:1" }).Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrFetch {
		t.Fatalf("err = %v", err)
	}
	unchanged(t, exe, state, "0.4.0")
}

// TestFailedChecksReuseTheConnection: a check answered with an error page
// reads it to the end before closing it, so the next check goes over the
// same connection instead of a new one each time. (Go's client drains a body
// closed early in the background, racing the next request, so the count of
// connections alone would only catch the unread close now and then.)
func TestFailedChecksReuseTheConnection(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "0.4.0")
	rt := &bodyWatch{inner: &http.Transport{}}
	client := &http.Client{Transport: rt}
	t.Cleanup(client.CloseIdleConnections)
	u := s.updater(t, exe, state, "0.4.0", func(c *Config) { c.HTTP = client })
	const checks = 5
	for range checks {
		if _, err := u.Check(context.Background()); KindOf(err) != ErrFetch || !strings.Contains(err.Error(), "404") {
			t.Fatalf("check without a manifest: %v", err)
		}
	}
	if got := len(s.requests()); got != checks {
		t.Fatalf("%d requests for %d checks", got, checks)
	}
	if n := rt.closedUnread(); n != 0 {
		t.Fatalf("%d of %d error pages closed before their end", n, checks)
	}
	if n := s.connections(); n != 1 {
		t.Fatalf("%d checks answered 404 opened %d connections, want 1", checks, n)
	}
}

// bodyWatch is a round tripper that counts the answers closed before their
// body was read to the end.
type bodyWatch struct {
	inner  http.RoundTripper
	mu     sync.Mutex
	unread int
}

func (b *bodyWatch) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := b.inner.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	resp.Body = &watchedBody{ReadCloser: resp.Body, w: b}
	return resp, nil
}

func (b *bodyWatch) CloseIdleConnections() {
	b.inner.(interface{ CloseIdleConnections() }).CloseIdleConnections()
}

func (b *bodyWatch) closedUnread() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unread
}

type watchedBody struct {
	io.ReadCloser
	w   *bodyWatch
	eof bool
}

func (w *watchedBody) Read(p []byte) (int, error) {
	n, err := w.ReadCloser.Read(p)
	if err == io.EOF {
		w.eof = true
	}
	return n, err
}

func (w *watchedBody) Close() error {
	if !w.eof {
		w.w.mu.Lock()
		w.w.unread++
		w.w.mu.Unlock()
	}
	return w.ReadCloser.Close()
}

func TestUpdateNotWritable(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	dir := filepath.Dir(exe)
	denied.Writes(t, dir)
	_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrNotWritable {
		t.Fatalf("err = %v", err)
	}
	if s.downloadedBinary() {
		t.Error("a binary was downloaded")
	}
	_ = os.Chmod(dir, 0o755)
	unchanged(t, exe, state, "0.4.0")
}

func TestUpdateThroughSymlink(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{absoluteURL: true})
	exe, state := install(t, "0.4.0")
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, exeName)
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	u := s.updater(t, link, state, "0.4.0")
	realExe, _ := filepath.EvalSymlinks(exe)
	if u.Exe() != realExe {
		t.Errorf("exe %s, want %s", u.Exe(), realExe)
	}
	if _, err := u.Apply(context.Background(), ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is no longer a link: %v %v", fi, err)
	}
	got, _ := os.ReadFile(link)
	if !bytes.Equal(got, fakecli.Engine(t, "0.5.0")) {
		t.Errorf("through the link: %s", describe(got))
	}
	if names := dirNames(t, linkDir); !slices.Equal(names, []string{exeName}) {
		t.Errorf("link directory holds %v", names)
	}
}

func TestInstallKeepsLastConfirmedCopy(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	if _, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	// 0.5.0 never confirmed, and 0.6.0 comes out: 0.4.0 stays the copy.
	s.publish("stable", "0.6.0", publishOpts{})
	// While the marker cannot be read, nobody knows that it is on trial.
	undo := denied.Reads(t, filepath.Join(state, MarkerFile))
	if _, err := s.updater(t, exe, state, "0.5.0").Apply(context.Background(), ApplyOptions{}); err == nil {
		t.Error("installed over a marker that cannot be read")
	}
	undo()
	if _, err := s.updater(t, exe, state, "0.5.0").Apply(context.Background(), ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	m, _ := ReadMarker(state)
	if m == nil || m.From != "0.4.0" || m.To != "0.6.0" {
		t.Fatalf("marker = %+v", m)
	}
	prev, _ := os.ReadFile(m.Previous)
	if !bytes.Equal(prev, fakecli.Engine(t, "0.4.0")) {
		t.Errorf("previous copy = %s", describe(prev))
	}
}

func TestNewRefuses(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(nil)
	exe, state := install(t, "0.4.0")
	if _, err := New(Config{Version: "0.4.0", Exe: exe, StateDir: state}); KindOf(err) != ErrNotConfigured {
		t.Errorf("no key: %v", err)
	}
	if _, err := New(Config{Keys: []ed25519.PublicKey{pub}, Version: "dev", Exe: exe, StateDir: state}); KindOf(err) != ErrDevBuild {
		t.Errorf("dev: %v", err)
	}
}

func TestEmbeddedKeys(t *testing.T) {
	pubs, err := EmbeddedKeys()
	if testKeyBuild() {
		// go test -tags koecode_testkey -ldflags "-X …/updater.testKey=<base64>"
		if err != nil || len(pubs) != 1 || len(pubs[0]) != ed25519.PublicKeySize {
			t.Fatalf("test key: %v, %v", pubs, err)
		}
		return
	}
	if lines := release.KeyFileLines(mustRead(t, "../../packaging/keys/release.pub")); slices.Equal(lines, []string{release.KeyUnset}) {
		if KindOf(err) != ErrNotConfigured || pubs != nil {
			t.Errorf("UNSET key: %v, %v", pubs, err)
		}
		return
	}
	want, _ := release.ParseKeyFile(mustRead(t, "../../packaging/keys/release.pub"))
	if err != nil || len(pubs) != 2 || !pubs[0].Equal(want[0]) || !pubs[1].Equal(want[1]) {
		t.Errorf("embedded keys %v, %v", pubs, err)
	}
}

// keyFile is the content of a release.pub that holds the current key and
// then the next one.
func keyFile(current, next ed25519.PublicKey) []byte {
	return []byte("# release keys\n# current\n" + release.EncodePublicKey(current) +
		"\n# next, kept offline\n" + release.EncodePublicKey(next) + "\n")
}

// A binary built with a release.pub of two keys installs a manifest signed
// with either, and none signed with a foreign key.
func TestUpdateTrustsTheCurrentAndTheNextKey(t *testing.T) {
	s := newSite(t) // signs with its own key: the current one
	nextPub, next, _ := ed25519.GenerateKey(nil)
	_, foreign, _ := ed25519.GenerateKey(nil)
	pubs, err := keysOf(keyFile(s.pub, nextPub))
	if err != nil {
		t.Fatal(err)
	}
	trust := func(c *Config) { c.Keys = pubs }
	for _, tc := range []struct {
		name   string
		signer ed25519.PrivateKey
		ok     bool
	}{
		{"the current key", nil, true},
		{"the next key", next, true},
		{"a foreign key", foreign, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.publish("stable", "0.5.0", publishOpts{signer: tc.signer})
			exe, state := install(t, "0.4.0")
			_, err := s.updater(t, exe, state, "0.4.0", trust).Apply(context.Background(), ApplyOptions{})
			if !tc.ok {
				if KindOf(err) != ErrBadSignature {
					t.Fatalf("err = %v, want bad signature", err)
				}
				unchanged(t, exe, state, "0.4.0")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(exe); !bytes.Equal(got, fakecli.Engine(t, "0.5.0")) {
				t.Errorf("installed = %s", describe(got))
			}
		})
	}
}

// A full rotation: engines trust the keys A (current) and B (next). A
// release signed with B carries a release.pub with B as the current key
// and a new next key C. The engine that installs it trusts B and C, and
// no longer A.
func TestRotation(t *testing.T) {
	s := newSite(t)
	aPub, a := s.pub, s.priv
	bPub, b, _ := ed25519.GenerateKey(nil)
	cPub, c, _ := ed25519.GenerateKey(nil)
	before, err := keysOf(keyFile(aPub, bPub))
	if err != nil {
		t.Fatal(err)
	}
	after, err := keysOf(keyFile(bPub, cPub))
	if err != nil {
		t.Fatal(err)
	}

	// 0.4.0 trusts A and B, and takes 0.5.0 signed with B.
	s.publish("stable", "0.5.0", publishOpts{signer: b})
	exe, state := install(t, "0.4.0")
	if _, err := s.updater(t, exe, state, "0.4.0", func(c *Config) { c.Keys = before }).Apply(context.Background(), ApplyOptions{}); err != nil {
		t.Fatalf("0.4.0, signed with the next key: %v", err)
	}

	// 0.5.0 trusts B and C: a manifest signed with the old key A is refused,
	// one signed with the new next key C is installed.
	for _, tc := range []struct {
		name   string
		signer ed25519.PrivateKey
		ok     bool
	}{
		{"the old key", a, false},
		{"the new current key", b, true},
		{"the new next key", c, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.publish("stable", "0.6.0", publishOpts{signer: tc.signer})
			exe, state := install(t, "0.5.0")
			_, err := s.updater(t, exe, state, "0.5.0", func(c *Config) { c.Keys = after }).Apply(context.Background(), ApplyOptions{})
			if !tc.ok {
				if KindOf(err) != ErrBadSignature {
					t.Fatalf("err = %v, want bad signature", err)
				}
				unchanged(t, exe, state, "0.5.0")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A key file with one key, or the same key twice, configures nothing.
func TestKeysOfRefusesAKeyFileWithoutTwoKeys(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(nil)
	for name, data := range map[string][]byte{
		"one key":      []byte(release.EncodePublicKey(pub) + "\n"),
		"the same key": keyFile(pub, pub),
	} {
		if pubs, err := keysOf(data); err == nil {
			t.Errorf("%s: keys %v", name, pubs)
		}
	}
	if _, err := keysOf([]byte("# not yet\nUNSET\n")); KindOf(err) != ErrNotConfigured {
		t.Errorf("UNSET: %v, want not configured", err)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestErrorKinds(t *testing.T) {
	err := fmt.Errorf("outer: %w", fail(ErrHash, "x"))
	if KindOf(err) != ErrHash || KindOf(errors.New("plain")) != 0 {
		t.Error("KindOf")
	}
	for k := ErrNotConfigured; k <= ErrInstall; k++ {
		if strings.HasPrefix(k.String(), "kind(") {
			t.Errorf("kind %d has no name", k)
		}
	}
}

// binaryFetches counts the downloads of a binary the site served.
func (s *site) binaryFetches() int {
	n := 0
	for _, p := range s.requests() {
		if strings.HasPrefix(p, "/releases/") {
			n++
		}
	}
	return n
}

// A staged binary is kept for its version: staging again while the channel
// still offers it downloads nothing, and installing it installs that file
// (the engine found busy, then idle: one download).
func TestStageKeepsTheStagedVersion(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")

	first, err := u.Stage(context.Background(), ApplyOptions{}, nil)
	if err != nil || first.Staged == nil || first.Staged.Version != "0.5.0" {
		t.Fatalf("stage: %+v, %v", first, err)
	}
	again, err := u.Stage(context.Background(), ApplyOptions{}, first.Staged)
	if err != nil || again.Staged != first.Staged {
		t.Fatalf("stage again: %+v, %v; want the staged binary kept", again, err)
	}
	if n := s.binaryFetches(); n != 1 {
		t.Fatalf("the binary was fetched %d times, want once", n)
	}
	m, err := u.InstallStaged(ApplyOptions{}, again.Staged)
	if err != nil || m.To != "0.5.0" {
		t.Fatalf("install: %+v, %v", m, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, fakecli.Engine(t, "0.5.0")) {
		t.Errorf("installed %s", describe(got))
	}
	if left := LeftoverDownloads(exe); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// A staged binary of a version the channel no longer offers is deleted
// before the new one is downloaded; one when the channel has nothing newer
// is deleted too.
func TestStageDiscardsAnotherVersion(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")
	v5, err := u.Stage(context.Background(), ApplyOptions{}, nil)
	if err != nil || v5.Staged == nil {
		t.Fatalf("stage 0.5.0: %+v, %v", v5, err)
	}
	s.publish("stable", "0.6.0", publishOpts{})
	var downloading []string
	v6, err := u.Stage(context.Background(), ApplyOptions{Downloading: func(c *Check) {
		if _, serr := os.Stat(v5.Staged.Path); !errors.Is(serr, os.ErrNotExist) {
			t.Errorf("0.5.0 still staged when 0.6.0 is downloaded: %v", serr)
		}
		downloading = append(downloading, c.Available)
	}}, v5.Staged)
	if err != nil || v6.Staged == nil || v6.Staged.Version != "0.6.0" {
		t.Fatalf("stage 0.6.0: %+v, %v", v6, err)
	}
	if !slices.Equal(downloading, []string{"0.6.0"}) {
		t.Errorf("downloading %v", downloading)
	}
	if left := LeftoverDownloads(exe); len(left) != 1 || filepath.Base(left[0]) != filepath.Base(v6.Staged.Path) {
		t.Errorf("downloads left %v, want only 0.6.0's", left)
	}

	s.publish("stable", "0.4.0", publishOpts{})
	none, err := u.Stage(context.Background(), ApplyOptions{}, v6.Staged)
	if err != nil || !none.UpToDate || none.Staged != nil {
		t.Fatalf("stage with nothing newer: %+v, %v", none, err)
	}
	if left := LeftoverDownloads(exe); len(left) != 0 {
		t.Errorf("downloads left %v with nothing newer", left)
	}
}

// A staged binary gone from disk when its install comes fails with the
// install error and changes nothing.
func TestInstallStagedMissingFile(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")
	res, err := u.Stage(context.Background(), ApplyOptions{}, nil)
	if err != nil || res.Staged == nil {
		t.Fatalf("stage: %+v, %v", res, err)
	}
	if err := os.Remove(res.Staged.Path); err != nil {
		t.Fatal(err)
	}
	m, err := u.InstallStaged(ApplyOptions{}, res.Staged)
	if KindOf(err) != ErrInstall || m != nil {
		t.Fatalf("install of a missing file: %+v, %v (kind %v)", m, err, KindOf(err))
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, fakecli.Engine(t, "0.4.0")) {
		t.Errorf("binary %s", describe(got))
	}
	if m, _ := ReadMarker(state); m != nil {
		t.Errorf("marker %+v", m)
	}
	if _, err := os.Stat(PreviousPath(exe, state)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("previous copy left: %v", err)
	}
}

// Another process installing between the stage and the install is caught
// at install time: the staged binary is discarded and nothing is swapped
// over the other's.
func TestInstallStagedRefusesAPendingUpdate(t *testing.T) {
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{})
	exe, state := install(t, "0.4.0")
	u := s.updater(t, exe, state, "0.4.0")
	res, err := u.Stage(context.Background(), ApplyOptions{}, nil)
	if err != nil || res.Staged == nil {
		t.Fatalf("stage: %+v, %v", res, err)
	}
	other := &Marker{From: "0.4.0", To: "0.4.1", Exe: u.Exe(), Previous: PreviousPath(u.Exe(), state), Started: u.cfg.Now().UTC()}
	if err := WriteMarker(state, other); err != nil {
		t.Fatal(err)
	}
	if _, err := u.InstallStaged(ApplyOptions{Started: u.cfg.Now().Add(-time.Hour)}, res.Staged); KindOf(err) != ErrPending {
		t.Fatalf("install over a pending update: %v", err)
	}
	if left := LeftoverDownloads(exe); len(left) != 0 {
		t.Errorf("downloads left %v", left)
	}
}

// testKeyBuild reports whether this binary was built for tests with a test
// key (it then trusts that key instead of the production one).
func testKeyBuild() bool { return testKeyValue() != "" }

// A version line longer than the quote's 120 characters, with a character
// of several bytes across the cut, is quoted cut by characters with its
// ellipsis (it was cut by bytes, leaving half a character).
func TestPreflightQuotesALongLineByCharacters(t *testing.T) {
	line := strings.Repeat("x", 119) + "é and more"
	bin := fakecli.Binary(t, fakecli.Spec{Stdout: line + "\n"})
	s := newSite(t)
	s.publish("stable", "0.5.0", publishOpts{binary: bin, sha: sha(t, bin), size: int64(len(bin))})
	exe, state := install(t, "0.4.0")
	_, err := s.updater(t, exe, state, "0.4.0").Apply(context.Background(), ApplyOptions{})
	if KindOf(err) != ErrPreflight {
		t.Fatalf("err = %v, want a preflight failure", err)
	}
	if want := strconv.Quote(strings.Repeat("x", 119) + "é…"); !strings.Contains(err.Error(), "printed "+want+" for its version") {
		t.Fatalf("err = %q, want the line quoted as %s", err, want)
	}
	unchanged(t, exe, state, "0.4.0")
}

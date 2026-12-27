// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package localpages

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const ses = "5F0C6A52-6B1E-4D8A-9C3E-0A1B2C3D4E5F"

// mockup writes a mockup folder: index.html with its style, a page in a
// subfolder, a hidden file and folder, and a file outside it with a link
// that leads there.
func mockup(t *testing.T) (folder, outside string) {
	t.Helper()
	base := t.TempDir()
	folder = filepath.Join(base, "mockup")
	files := map[string]string{
		"index.html":       `<link rel="stylesheet" href="style.css"><h1>Hola</h1>`,
		"style.css":        "h1 { color: red }",
		"pages/other.html": "<p>otra</p>",
		".env":             "SECRET=1",
		".git/config":      "[core]",
	}
	for name, body := range files {
		p := filepath.Join(folder, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside = filepath.Join(base, "secret.txt")
	if err := os.WriteFile(outside, []byte("fuera"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(folder, "link.txt")); err != nil {
			t.Fatal(err)
		}
	}
	return folder, outside
}

// get makes a request to raw with host as its Host ("" keeps the URL's).
func get(t *testing.T, method, raw, host string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, raw, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// offers records the ports offered and released.
type offers struct {
	mu   sync.Mutex
	open map[int]int
}

func (o *offers) Offer(port int) func() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.open == nil {
		o.open = map[int]int{}
	}
	o.open[port]++
	return func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.open[port]--
	}
}

func (o *offers) count(port int) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.open[port]
}

func portOf(t *testing.T, raw string) int {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() != "127.0.0.1" {
		t.Fatalf("URL %s is not on 127.0.0.1", raw)
	}
	p, _ := strconv.Atoi(u.Port())
	return p
}

// A folder is served read only, its files and subfolders, nothing hidden,
// nothing outside it, and only to a loopback Host; its port is offered to
// the tunnel while it is served.
func TestServeAFolder(t *testing.T) {
	folder, _ := mockup(t)
	o := &offers{}
	p := New(Config{Offer: o.Offer})
	t.Cleanup(p.Close)

	s, err := p.Serve(ses, folder)
	if err != nil {
		t.Fatal(err)
	}
	if s.Folder != folder || s.Reused || !strings.HasSuffix(s.URL, "/") {
		t.Fatalf("served %+v", s)
	}
	port := portOf(t, s.URL)
	if o.count(port) != 1 {
		t.Fatalf("port %d offered %d times", port, o.count(port))
	}
	base := strings.TrimSuffix(s.URL, "/")

	for _, c := range []struct {
		method, path, host string
		code               int
		body               string
	}{
		{"GET", "/", "", 200, "<h1>Hola</h1>"},
		{"GET", "/style.css", "", 200, "color: red"},
		{"GET", "/pages/other.html", "", 200, "otra"},
		{"HEAD", "/style.css", "", 200, ""},
		{"GET", "/style.css", "localhost:" + strconv.Itoa(port), 200, "color"},
		{"GET", "/style.css", "e-0c000000-0000-4000-8000-0000000000cc.localhost:" + strconv.Itoa(port), 200, "color"},
		{"GET", "/style.css", "[::1]:" + strconv.Itoa(port), 200, "color"},
		{"GET", "/style.css", "evil.example:" + strconv.Itoa(port), 403, ""},
		{"GET", "/style.css", "localhost.evil.example", 403, ""},
		{"POST", "/style.css", "", 405, ""},
		{"PUT", "/new.html", "", 405, ""},
		{"DELETE", "/index.html", "", 405, ""},
		{"GET", "/.env", "", 404, ""},
		{"GET", "/.git/config", "", 404, ""},
		{"GET", "/pages/../.env", "", 404, ""},
		{"GET", "/%2e%2e/secret.txt", "", 404, ""},
		{"GET", "/link.txt", "", 404, ""},
	} {
		if c.path == "/link.txt" && runtime.GOOS == "windows" {
			continue
		}
		code, body := get(t, c.method, base+c.path, c.host)
		if code == 200 && strings.Contains(body, "fuera") || code == 200 && strings.Contains(body, "SECRET") {
			t.Errorf("%s %s leaked %q", c.method, c.path, body)
		}
		if c.code == 404 && code >= 200 && code < 300 {
			t.Errorf("%s %s (host %q): %d, want it refused", c.method, c.path, c.host, code)
			continue
		}
		if c.code != 404 && code != c.code {
			t.Errorf("%s %s (host %q): %d, want %d", c.method, c.path, c.host, code, c.code)
		}
		if c.body != "" && !strings.Contains(body, c.body) {
			t.Errorf("%s %s: %q, want %q in it", c.method, c.path, body, c.body)
		}
	}
	if code, _ := get(t, "GET", base+"/style.css", ""); code != 200 {
		t.Fatal("not served any more")
	}
	req, _ := http.NewRequest("GET", base+"/style.css", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Cache-Control") != "private, no-cache" {
		t.Errorf("Cache-Control %q", res.Header.Get("Cache-Control"))
	}

	p.Stop(strings.ToLower(ses))
	if o.count(port) != 0 {
		t.Errorf("port %d still offered after Stop", port)
	}
	if _, err := http.Get(base + "/"); err == nil {
		t.Error("still listening after Stop")
	}
	if _, ok := p.Serving(ses); ok {
		t.Error("still serving after Stop")
	}
}

// A file is served with its folder, at its own URL. The same folder again
// reuses the port; another folder is served besides it until the caller
// says which page opened: StopPage of a page that did not keeps the one
// before, StopUnless of one that did stops it. Close stops everything and
// refuses more.
func TestServeAFileReuseReplaceClose(t *testing.T) {
	folder, _ := mockup(t)
	o := &offers{}
	p := New(Config{Offer: o.Offer})

	s, err := p.Serve(ses, filepath.Join(folder, "pages", "other.html"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Folder != filepath.Join(folder, "pages") || !strings.HasSuffix(s.URL, "/other.html") {
		t.Fatalf("served %+v", s)
	}
	if code, body := get(t, "GET", s.URL, ""); code != 200 || !strings.Contains(body, "otra") {
		t.Fatalf("GET %s: %d %q", s.URL, code, body)
	}
	again, err := p.Serve(strings.ToLower(ses), filepath.Join(folder, "pages"))
	if err != nil || !again.Reused || portOf(t, again.URL) != portOf(t, s.URL) {
		t.Fatalf("the same folder again: %+v, %v", again, err)
	}

	other, err := p.Serve(ses, filepath.Join(folder, "index.html"))
	if err != nil || other.Reused || other.Folder != folder {
		t.Fatalf("another folder: %+v, %v", other, err)
	}
	p.StopPage(ses, other.URL)
	if o.count(portOf(t, other.URL)) != 0 || o.count(portOf(t, s.URL)) != 1 {
		t.Fatal("StopPage did not stop only the new folder")
	}
	if code, _ := get(t, "GET", s.URL, ""); code != 200 {
		t.Fatal("the folder before stopped with a page that opened nowhere")
	}
	other, err = p.Serve(ses, filepath.Join(folder, "index.html"))
	if err != nil || other.Reused {
		t.Fatalf("another folder again: %+v, %v", other, err)
	}
	p.StopUnless(ses, other.URL)
	if o.count(portOf(t, s.URL)) != 0 {
		t.Error("the replaced folder's port is still offered")
	}
	if code, body := get(t, "GET", other.URL, ""); code != 200 || !strings.Contains(body, "Hola") {
		t.Fatalf("GET %s: %d %q", other.URL, code, body)
	}

	// Another session has its own.
	second, err := p.Serve("0c000000-0000-4000-8000-0000000000cc", folder)
	if err != nil || portOf(t, second.URL) == portOf(t, other.URL) {
		t.Fatalf("another session: %+v, %v", second, err)
	}

	p.Close()
	if o.count(portOf(t, other.URL)) != 0 || o.count(portOf(t, second.URL)) != 0 {
		t.Error("ports still offered after Close")
	}
	if _, err := p.Serve(ses, folder); err == nil {
		t.Error("Serve after Close")
	}
}

// What cannot be served is refused before anything listens.
func TestServeRefuses(t *testing.T) {
	folder, _ := mockup(t)
	p := New(Config{})
	t.Cleanup(p.Close)
	for _, path := range []string{"relative/index.html", filepath.Join(folder, "nope.html"), filepath.Join(folder, ".env")} {
		if s, err := p.Serve(ses, path); err == nil {
			t.Errorf("Serve(%s) = %+v", path, s)
		}
	}
	if _, ok := p.Serving(ses); ok {
		t.Error("serving after refusals")
	}
}

// After the idle time without a request the folder is no longer served;
// a request keeps it.
func TestIdle(t *testing.T) {
	folder, _ := mockup(t)
	o := &offers{}
	p := New(Config{Offer: o.Offer, Idle: 300 * time.Millisecond})
	t.Cleanup(p.Close)
	s, err := p.Serve(ses, folder)
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		time.Sleep(150 * time.Millisecond)
		if code, _ := get(t, "GET", s.URL, ""); code != 200 {
			t.Fatal("stopped while in use")
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, ok := p.Serving(ses); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("still served after the idle time")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if o.count(portOf(t, s.URL)) != 0 {
		t.Error("port still offered after the idle stop")
	}
}

func TestLoopbackHost(t *testing.T) {
	for h, want := range map[string]bool{
		"localhost": true, "LOCALHOST:5173": true, "localhost.:80": true, "e-abc.localhost:8080": true,
		"127.0.0.1": true, "127.0.0.1:9": true, "[::1]:3000": true, "::1": true,
		"": false, "example.com": false, "localhost.example.com": false, "127.0.0.2": false, "0.0.0.0": false, "192.168.1.10:80": false,
	} {
		if got := LoopbackHost(h); got != want {
			t.Errorf("LoopbackHost(%q) = %v, want %v", h, got, want)
		}
	}
}

// Another page of the session stops its folder; a URL of the folder itself
// keeps it.
func TestStopUnless(t *testing.T) {
	folder, _ := mockup(t)
	p := New(Config{})
	t.Cleanup(p.Close)
	s, err := p.Serve(ses, folder)
	if err != nil {
		t.Fatal(err)
	}
	p.StopUnless(ses, s.URL+"pages/other.html")
	p.StopUnless(ses, strings.Replace(s.URL, "127.0.0.1", "localhost", 1))
	p.StopUnless("0c000000-0000-4000-8000-0000000000cc", "https://example.com")
	if _, ok := p.Serving(ses); !ok {
		t.Fatal("stopped by a URL of its own folder or another session's page")
	}
	p.StopUnless(ses, "http://localhost:5173/")
	if _, ok := p.Serving(ses); ok {
		t.Fatal("still served after another page")
	}
}

// A folder deleted and made again (a build's output, as vite build does
// with dist) is served as it is now, not as the folder that was there when
// it was first served.
func TestServeAFolderMadeAgain(t *testing.T) {
	folder, _ := mockup(t)
	p := New(Config{})
	t.Cleanup(p.Close)
	s, err := p.Serve(ses, folder)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := get(t, "GET", s.URL, ""); code != 200 || !strings.Contains(body, "Hola") {
		t.Fatalf("GET %s: %d %q", s.URL, code, body)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(t, "GET", s.URL, ""); code != 404 {
		t.Errorf("GET of a folder that is gone: %d, want 404", code)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "index.html"), []byte("<h1>Nueva</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body := get(t, "GET", s.URL, ""); code != 200 || !strings.Contains(body, "Nueva") {
		t.Fatalf("GET %s after the folder was made again: %d %q", s.URL, code, body)
	}
	again, err := p.Serve(ses, folder)
	if err != nil || !again.Reused || again.URL != s.URL {
		t.Fatalf("the folder made again: %+v, %v", again, err)
	}
}

// Serve refuses, whatever the URL asks later, a folder that would serve
// more than a page: the home folder or one with it inside, a disk's root,
// and the home's hidden folders (configuration and keys) and what is in
// them, also by a link. A hidden folder deeper, inside a project (a
// worktree under .claude/worktrees, a build in .vitepress/dist), is served.
func TestServeRefusesTheHomeItsHiddenFoldersAndTheRoot(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home", "ana")
	write := func(rel, body string) string {
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write(".ssh/id_ed25519", "PRIVATE KEY")
	knownHosts := write(".ssh/known_hosts", "host")
	write(".config/app/index.html", "<p>config</p>")
	notes := write("notes.html", "<p>notas</p>")
	worktree := write("proj/.claude/worktrees/w/web/index.html", "<p>worktree</p>")
	vitepress := write("proj/docs/.vitepress/dist/index.html", "<p>docs</p>")
	plain := write("KoeCode/Worktrees/x/index.html", "<p>x</p>")
	outside := filepath.Join(base, "other", "index.html")
	if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("<p>fuera</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "proj", "keys")
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(home, ".ssh"), link); err != nil {
			t.Fatal(err)
		}
	}

	p := New(Config{Home: home})
	t.Cleanup(p.Close)
	root := string(filepath.Separator)
	if v := filepath.VolumeName(home); v != "" {
		root = v + root
	}
	for _, path := range []string{
		knownHosts, filepath.Join(home, ".ssh"), filepath.Join(home, ".config", "app", "index.html"),
		home, notes, filepath.Dir(home), filepath.Join(base, "home"), root, link,
	} {
		if path == link && runtime.GOOS == "windows" {
			continue
		}
		if s, err := p.Serve(ses, path); err == nil {
			t.Errorf("Serve(%s) = %+v, want it refused", path, s)
			if code, body := get(t, "GET", strings.TrimSuffix(s.URL, "/")+"/id_ed25519", ""); code == 200 {
				t.Errorf("GET /id_ed25519 from %s: %d %q", path, code, body)
			}
			p.Stop(ses)
		}
	}
	for _, path := range []string{worktree, vitepress, plain, outside} {
		s, err := p.Serve(ses, path)
		if err != nil {
			t.Errorf("Serve(%s): %v", path, err)
			continue
		}
		if code, _ := get(t, "GET", s.URL, ""); code != 200 {
			t.Errorf("GET %s (%s): %d", s.URL, path, code)
		}
	}
}

// Only a request that is served keeps the folder: refused ones (another
// Host, a write, a hidden path) do not.
func TestIdleRefusedRequestsDoNotKeepIt(t *testing.T) {
	folder, _ := mockup(t)
	p := New(Config{Idle: 300 * time.Millisecond})
	t.Cleanup(p.Close)
	s, err := p.Serve(ses, folder)
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSuffix(s.URL, "/")
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, ok := p.Serving(ses); !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("refused requests kept it served")
		}
		get(t, "GET", base+"/", "evil.example")
		get(t, "POST", base+"/", "")
		get(t, "GET", base+"/.env", "")
		time.Sleep(50 * time.Millisecond)
	}
}

// Keep the listener and URL identical across page lifetimes, without
// depending on the OS assigning a particular port twice.
func TestPageRevalidation(t *testing.T) {
	p := New(Config{})
	defer p.Close()
	var current atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { current.Load().(http.Handler).ServeHTTP(w, r) }))
	defer server.Close()
	stamp := time.Unix(1700000000, 0)
	write := func(folder, body string) {
		t.Helper()
		file := filepath.Join(folder, "index.html")
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	serve := func(folder string) {
		current.Store(p.handler(ses, &page{folder: folder, port: portOf(t, server.URL)}))
	}
	fetch := func(headers map[string]string, status int, body string) string {
		t.Helper()
		req, err := http.NewRequest("GET", server.URL+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status || string(got) != body {
			t.Fatalf("%v: got %d %q %v, want %d %q", headers, res.StatusCode, got, err, status, body)
		}
		tag := res.Header.Get("ETag")
		if !strings.HasPrefix(tag, `"`) || !strings.HasSuffix(tag, `"`) || res.Header.Get("Cache-Control") != "private, no-cache" {
			t.Fatalf("headers: %v", res.Header)
		}
		return tag
	}
	folder := t.TempDir()
	write(folder, "first")
	serve(folder)
	first := fetch(nil, 200, "first")
	validate := map[string]string{"If-None-Match": first}
	if fetch(validate, 304, "") != first {
		t.Fatal("validator changed on reload")
	}
	partial := map[string]string{"Range": "bytes=1-3", "If-Range": first}
	fetch(partial, 206, "irs")
	write(folder, "other")
	second := fetch(validate, 200, "other")
	if first == second {
		t.Fatal("same-size edit kept its validator")
	}
	fetch(partial, 200, "other")
	other := t.TempDir()
	write(other, "other")
	serve(other)
	if fetch(map[string]string{"If-None-Match": second}, 200, "other") == second {
		t.Fatal("another page reused its predecessor's validator")
	}
	write(other, "third")
	fetch(map[string]string{"If-Modified-Since": stamp.UTC().Format(http.TimeFormat)}, 200, "third")
	fetch(map[string]string{"Range": "bytes=1-3", "If-Range": stamp.UTC().Format(http.TimeFormat)}, 200, "third")
}

func TestLargeAssetRanges(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "video.mp4")
	const end = 9 << 20
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt([]byte("tail"), end); err != nil {
		t.Fatal(err)
	}
	p := New(Config{})
	defer p.Close()
	page, err := p.Serve(ses, file)
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(method, byteRange, tag string, status int, want string) string {
		t.Helper()
		req, err := http.NewRequest(method, page.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		if tag != "" {
			req.Header.Set("If-Range", tag)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, err := io.ReadAll(io.LimitReader(res.Body, 5))
		if err != nil || res.StatusCode != status || string(got) != want {
			t.Fatalf("%s %q: %d %q %v", method, byteRange, res.StatusCode, got, err)
		}
		return res.Header.Get("ETag")
	}
	if tag := fetch("GET", "bytes=-4", "", 206, "tail"); tag != "" {
		t.Fatal("plain seek should skip hashing")
	}
	tag := fetch("HEAD", "", "", 200, "")
	if tag == "" {
		t.Fatal("missing validator")
	}
	fetch("GET", "bytes=-4", tag, 206, "tail")
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package localpages serves a local file or folder for open_webview: an
// HTML mockup with its styles, scripts and images, so that an agent needs
// neither a shell command that opens it on this computer nor a server of
// its own. The engine serves it itself, on 127.0.0.1 at a port of the
// system's choosing, and the page opens by the same way as any server of
// this computer's loopback: the Mac app and the desktop app load it as it
// is, and a paired device through the loopback tunnel, which admits the
// port while it is served (loopback.Reserved.Offer).
//
// Only while it is needed: one folder per session, which the session's
// next page replaces once it opened (StopUnless; a folder whose page did
// not open is dropped alone, StopPage), until the session ends (Stop),
// after IdleTimeout without a request, and until the engine stops (Close).
//
// What it guards against is what a development server on localhost does,
// no more:
//   - only that folder: it is opened as an os.Root, so neither ".." nor a
//     symbolic link leads out of it. It is opened again for every request,
//     so a folder deleted and made again (a build's output) is served as it
//     is now, and no handle keeps it from being deleted;
//   - read only: GET and HEAD, nothing else;
//   - no hidden entries: no path with a segment that starts with a dot
//     (.env, .git), as development servers deny them;
//   - not a folder that holds more than pages (refused): the home folder
//     or one with it inside, a disk's root, or a hidden folder of the home
//     (.ssh, .aws, .config: configuration and keys) or one inside it,
//     also when a link leads there;
//   - a loopback Host only (localhost, a name under .localhost such as the
//     Mac app's alias of a remote engine, 127.0.0.1, [::1]), so a page of
//     another site cannot reach it by DNS rebinding;
//   - private revalidation, so a reload shows the files as they are now.
package localpages

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// IdleTimeout is how long a folder is served without a request it serves
// (a refused one does not count).
const IdleTimeout = time.Hour

// Config is what Pages needs.
type Config struct {
	// Offer admits a port to the loopback tunnel until the release is
	// called (loopback.EngineReserved.Offer); nil: devices do not reach it.
	Offer func(port int) (release func())
	// Idle is the time without a request after which a folder stops being
	// served (IdleTimeout when zero).
	Idle time.Duration
	// Log is the engine's log (discarded when nil).
	Log *slog.Logger
	// Home is the user's home folder (os.UserHomeDir when empty).
	Home string
}

// Pages serves the sessions' local pages.
type Pages struct {
	cfg Config

	mu sync.Mutex
	// pages are, by session id (lower case), its folders, the last served
	// last: one, or two while the page of a new one is being opened.
	pages  map[string][]*page
	closed bool
}

// page is one session's served folder.
type page struct {
	folder  string
	srv     *http.Server
	port    int
	release func()
	idle    *time.Timer
}

// Served is a folder being served for a session.
type Served struct {
	// URL loads the file asked for, or the folder's root.
	URL string
	// Folder is the folder served.
	Folder string
	// Reused says the session's folder was already served, on the same
	// port.
	Reused bool
}

// New makes the pages' server; nothing listens until Serve.
func New(cfg Config) *Pages {
	if cfg.Idle <= 0 {
		cfg.Idle = IdleTimeout
	}
	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}
	if cfg.Home == "" {
		cfg.Home, _ = os.UserHomeDir()
	}
	return &Pages{cfg: cfg, pages: map[string][]*page{}}
}

// Serve serves path, an absolute path, for the session: a folder as it is,
// a file with the folder it is in, and gives the URL that loads it. The
// session's folder already served is reused; another one is served besides
// it until the caller says which page opened: StopUnless with the new URL
// once it opened, StopPage when it did not.
func (p *Pages) Serve(sessionID, abs string) (Served, error) {
	abs = filepath.Clean(abs)
	if !filepath.IsAbs(abs) {
		return Served{}, fmt.Errorf("not an absolute path: %s", abs)
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return Served{}, fmt.Errorf("not found: %s", abs)
	}
	folder, file := abs, ""
	if !fi.IsDir() {
		if !fi.Mode().IsRegular() {
			return Served{}, fmt.Errorf("not a regular file nor a folder: %s", abs)
		}
		folder, file = filepath.Dir(abs), filepath.Base(abs)
		if hidden(file) {
			return Served{}, fmt.Errorf("hidden files are not served: %s", abs)
		}
	}
	if err := refused(folder, p.cfg.Home); err != nil {
		return Served{}, err
	}

	key := strings.ToLower(sessionID)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return Served{}, errors.New("the engine is stopping")
	}
	for _, pg := range p.pages[key] {
		if pg.folder == folder {
			pg.idle.Reset(p.cfg.Idle)
			return Served{URL: pageURL(pg.port, file), Folder: folder, Reused: true}, nil
		}
	}
	pg, err := p.start(key, folder)
	if err != nil {
		return Served{}, err
	}
	p.pages[key] = append(p.pages[key], pg)
	p.cfg.Log.Info("local page served", "session", key, "folder", folder, "port", pg.port)
	return Served{URL: pageURL(pg.port, file), Folder: folder}, nil
}

// Stop stops serving the session's folders: the session ended.
func (p *Pages) Stop(sessionID string) {
	key := strings.ToLower(sessionID)
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pg := range p.pages[key] {
		p.stop(key, pg, "session ended")
	}
}

// StopUnless stops serving the session's folders but the one raw is a URL
// of: the session opened raw, which replaces them.
func (p *Pages) StopUnless(sessionID, raw string) {
	key := strings.ToLower(sessionID)
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pg := range p.pages[key] {
		if !pg.at(raw) {
			p.stop(key, pg, "replaced")
		}
	}
}

// StopPage stops serving the session's folder raw is a URL of: its page
// opened nowhere.
func (p *Pages) StopPage(sessionID, raw string) {
	key := strings.ToLower(sessionID)
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pg := range p.pages[key] {
		if pg.at(raw) {
			p.stop(key, pg, "opened nowhere")
		}
	}
}

// Close stops every folder; Serve fails from then on.
func (p *Pages) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for key, pgs := range p.pages {
		for _, pg := range pgs {
			p.stop(key, pg, "engine stopping")
		}
	}
}

// Serving is the folder last served for the session, if any.
func (p *Pages) Serving(sessionID string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pgs := p.pages[strings.ToLower(sessionID)]
	if len(pgs) == 0 {
		return "", false
	}
	return pgs[len(pgs)-1].folder, true
}

// at reports whether raw is a URL of pg: a loopback host at its port.
func (pg *page) at(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && LoopbackHost(u.Host) && u.Port() == strconv.Itoa(pg.port)
}

// serves reports whether pg is one of the session key's folders. p.mu is
// held.
func (p *Pages) serves(key string, pg *page) bool {
	return slices.Contains(p.pages[key], pg)
}

// start checks that folder opens and listens for it. p.mu is held.
func (p *Pages) start(key, folder string) (*page, error) {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s: %w", folder, err)
	}
	_ = root.Close()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("cannot listen on 127.0.0.1: %w", err)
	}
	pg := &page{folder: folder, port: ln.Addr().(*net.TCPAddr).Port, release: func() {}}
	if p.cfg.Offer != nil {
		pg.release = p.cfg.Offer(pg.port)
	}
	pg.srv = &http.Server{
		Handler:           p.handler(key, pg),
		ReadHeaderTimeout: 10 * time.Second,
		ErrorLog:          slog.NewLogLogger(p.cfg.Log.Handler(), slog.LevelDebug),
	}
	pg.idle = time.AfterFunc(p.cfg.Idle, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.serves(key, pg) {
			p.stop(key, pg, "idle")
		}
	})
	go func() { _ = pg.srv.Serve(ln) }()
	return pg, nil
}

// stop stops pg, the session key's page, and forgets it. p.mu is held, so
// the server is closed without waiting for its handlers (which take p.mu).
func (p *Pages) stop(key string, pg *page, why string) {
	rest := slices.DeleteFunc(slices.Clone(p.pages[key]), func(o *page) bool { return o == pg })
	if len(rest) == 0 {
		delete(p.pages, key)
	} else {
		p.pages[key] = rest
	}
	pg.idle.Stop()
	pg.release()
	_ = pg.srv.Close()
	p.cfg.Log.Info("local page no longer served", "session", key, "folder", pg.folder, "port", pg.port, "why", why)
}

// handler serves the folder's files with the guards of the package,
// opening the folder for each request.
func (p *Pages) handler(key string, pg *page) http.Handler {
	// A port and even the same filenames can belong to a different page later.
	scope := rand.Text()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case !LoopbackHost(r.Host):
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "read only", http.StatusMethodNotAllowed)
			return
		case hiddenPath(r.URL.Path):
			http.NotFound(w, r)
			return
		}
		// Only a request it serves keeps the folder (IdleTimeout).
		p.mu.Lock()
		if p.serves(key, pg) {
			pg.idle.Reset(p.cfg.Idle)
		}
		p.mu.Unlock()
		root, err := os.OpenRoot(pg.folder)
		if err != nil { // gone, or being made again
			http.NotFound(w, r)
			return
		}
		defer root.Close()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		files := http.FS(root.FS())
		name := r.URL.Path
		if strings.HasSuffix(name, "/") {
			name += "index.html"
		} else if strings.HasSuffix(name, "/index.html") {
			// Keep the standard redirect to the directory.
			http.FileServer(files).ServeHTTP(w, r)
			return
		}
		file, err := files.Open(path.Clean("/" + name))
		if err == nil {
			defer file.Close()
			if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
				serveAsset(w, r, file, info, scope)
				return
			}
		}
		// Leave redirects, listings and errors to net/http. A date alone
		// cannot distinguish two pages that shared a URL within one second.
		r.Header.Del("If-Modified-Since")
		http.FileServer(files).ServeHTTP(w, r)
	})
}

// serveAsset validates the actual bytes, even after a build that preserves
// both size and timestamps. A zero modtime disables date-only validation,
// including If-Range. ServeContent handles entity tags and byte ranges.
func serveAsset(w http.ResponseWriter, r *http.Request, file http.File, info os.FileInfo, scope string) {
	// A plain range (e.g. a video seek) need not scan the entire file.
	if r.Header.Get("Range") != "" && r.Header.Get("If-Range") == "" &&
		r.Header.Get("If-Match") == "" && r.Header.Get("If-None-Match") == "" {
		http.ServeContent(w, r, info.Name(), time.Time{}, file)
		return
	}

	h := sha256.New()
	h.Write([]byte(scope))
	var content io.ReadSeeker = file
	// Keep ordinary assets only for this response. Larger files need a
	// streaming hash: neither size nor timestamps prove byte equality.
	const limit = 8 << 20
	if info.Size() <= limit {
		data := make([]byte, info.Size())
		if _, err := io.ReadFull(file, data); err != nil {
			http.Error(w, "cannot read file", http.StatusInternalServerError)
			return
		}
		h.Write(data)
		content = bytes.NewReader(data)
	} else {
		if _, err := io.CopyN(h, file, info.Size()); err != nil {
			http.Error(w, "cannot read file", http.StatusInternalServerError)
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			http.Error(w, "cannot rewind file", http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, h.Sum(nil)))
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, info.Name(), time.Time{}, content)
}

// LoopbackHost reports whether a request's Host (with or without a port)
// names this computer's loopback: localhost or a name under .localhost,
// 127.0.0.1 or [::1].
func LoopbackHost(hostport string) bool {
	h := hostport
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		h = host
	}
	h = strings.ToLower(strings.TrimSuffix(strings.Trim(h, "[]"), "."))
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "127.0.0.1" || h == "::1"
}

// refused is why folder is not served, nil when it may be: the one rule
// of which folders the package does not serve whole, as the URL's guards
// cannot help when the folder itself is what must not be read.
//
// Not served: a disk's root; the home folder, or a folder with it inside,
// which would serve every file of the user; and a hidden folder directly in
// the home, or any folder inside one, where the user's configuration and
// keys live (.ssh, .aws, .config, .gnupg, .kube…). A hidden folder deeper,
// inside a visible one, is part of a project and is served: a worktree in
// .claude/worktrees, a build in .vitepress/dist, .output/public or
// .svelte-kit/output. The folder is judged where it really is, after its
// links, so a link cannot lead there.
func refused(folder, home string) error {
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return fmt.Errorf("not found: %s", folder)
	}
	if filepath.Dir(real) == real {
		return fmt.Errorf("a disk's root is not served: %s", folder)
	}
	if home == "" {
		return nil
	}
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" { // names of any case
		real, home = strings.ToLower(real), strings.ToLower(home)
	}
	if up, err := filepath.Rel(real, home); err == nil && !outside(up) {
		return fmt.Errorf("the home folder, or a folder with it inside, is not served: %s", folder)
	}
	if in, err := filepath.Rel(home, real); err == nil && !outside(in) {
		if first, _, _ := strings.Cut(filepath.ToSlash(in), "/"); hidden(first) {
			return fmt.Errorf("the home's hidden folders (configuration and keys) are not served: %s", folder)
		}
	}
	return nil
}

// outside reports whether rel, a filepath.Rel, leads out of its base.
func outside(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// hidden reports whether a name is hidden: it starts with a dot.
func hidden(name string) bool { return strings.HasPrefix(name, ".") }

// hiddenPath reports whether a URL path has a hidden segment.
func hiddenPath(p string) bool {
	for seg := range strings.SplitSeq(path.Clean("/"+p), "/") {
		if hidden(seg) {
			return true
		}
	}
	return false
}

// pageURL is the URL of file (a name in the folder; "" its root) on port.
func pageURL(port int, file string) string {
	u := url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(port), Path: "/" + file}
	return u.String()
}

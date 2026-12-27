// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package updater updates a standalone engine (Linux, or a Mac without the
// app) from signed manifests:
// it fetches <base>/stable.json and its Ed25519 signature
// (packaging/manifest.md), checks them against the keys embedded in the
// binary, downloads the binary for this system next to the installed one,
// checks its size, SHA-256 and that it runs and says the announced
// version, and swaps it in with an atomic rename, keeping a copy of the
// previous binary and writing the update marker first. Every failure
// leaves the installed binary as it was, with no file left behind.
package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/release"
)

// DefaultBase is where the production manifests live.
const DefaultBase = "https://get.koecode.ai"

const (
	maxManifest  = 1 << 20
	maxSignature = 1 << 10
	// tempInfix follows a dot and the binary's name in the name of a
	// download in the binary's directory.
	tempInfix = ".update-"
	// previousSuffix goes before the id that ends the name of a copy of the
	// previous binary.
	previousSuffix = ".previous-"

	defaultPreflightTimeout = 15 * time.Second
	defaultManifestTimeout  = 30 * time.Second
)

// Config is what an Updater works with. Production callers fill Keys with
// EmbeddedKeys(); only tests put other keys here.
type Config struct {
	// Base is the manifests' base URL; DefaultBase when empty. Changing it
	// does not change the keys the manifest must be signed with.
	Base string
	// Keys are the public keys a manifest may be signed with, any of them
	// (the current release key and the next one). None means the updater
	// is not configured (ErrNotConfigured).
	Keys []ed25519.PublicKey
	// Version is the installed version (main.version).
	Version string
	// Exe is the installed binary; os.Executable() when empty. Symlinks are
	// resolved: the real file is replaced, in its own directory.
	Exe string
	// StateDir is the engine's state directory, where the marker goes.
	StateDir string
	// GOOS and GOARCH pick the manifest's platform; runtime's when empty.
	GOOS, GOARCH string
	// HTTP is the client; a default one when nil.
	HTTP *http.Client
	// PreflightTimeout bounds `<new binary> version`; 15 s when zero.
	PreflightTimeout time.Duration
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Updater checks and applies updates for one installed binary.
type Updater struct {
	cfg Config
	exe string
}

// New returns an Updater for cfg. It fails with ErrNotConfigured when there
// is no key and ErrDevBuild when the installed version is not a semantic
// version.
func New(cfg Config) (*Updater, error) {
	if len(cfg.Keys) == 0 {
		return nil, fail(ErrNotConfigured, "no release key in this binary")
	}
	for _, k := range cfg.Keys {
		if len(k) != ed25519.PublicKeySize {
			return nil, fail(ErrNotConfigured, "a release key of %d bytes, want %d", len(k), ed25519.PublicKeySize)
		}
	}
	if _, err := release.ParseVersion(cfg.Version); err != nil {
		return nil, wrap(ErrDevBuild, err)
	}
	if cfg.Base == "" {
		cfg.Base = DefaultBase
	}
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.GOARCH == "" {
		cfg.GOARCH = runtime.GOARCH
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{}
	}
	if cfg.PreflightTimeout <= 0 {
		cfg.PreflightTimeout = defaultPreflightTimeout
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	exe := cfg.Exe
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return nil, err
		}
	}
	exe, err := ResolveExe(exe)
	if err != nil {
		return nil, err
	}
	return &Updater{cfg: cfg, exe: exe}, nil
}

// ResolveExe is the real file behind path: absolute, symlinks resolved.
func ResolveExe(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// Exe is the real path of the binary this Updater replaces.
func (u *Updater) Exe() string { return u.exe }

// Platform is the manifest key of this system, <goos>-<goarch>.
func (u *Updater) Platform() string { return u.cfg.GOOS + "-" + u.cfg.GOARCH }

// Check is a verified manifest and what it means for the installed binary.
type Check struct {
	// Installed is the installed version.
	Installed string
	// Available is the manifest's version.
	Available string
	// Newer is whether Available is newer than Installed; only a newer
	// version is ever applied.
	Newer bool
	// Platform is this system's key in the manifest.
	Platform string
	// Artifact is this platform's binary, with URL already absolute; nil when
	// the manifest has none (Newer can still be true).
	Artifact *release.Artifact
	// Manifest is the verified manifest.
	Manifest *release.Manifest
}

// Check fetches the manifest and signature and verifies them:
// the signature with the keys (any of them), then the channel, schema and artifacts. It
// downloads no binary. A manifest without this platform is not an error
// here (Artifact is nil); Update refuses it.
func (u *Updater) Check(ctx context.Context) (*Check, error) {
	base, err := url.Parse(strings.TrimSuffix(u.cfg.Base, "/") + "/")
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return nil, fail(ErrFetch, "bad manifest base %q", u.cfg.Base)
	}
	manifestURL := base.ResolveReference(&url.URL{Path: release.Channel + ".json"})
	body, err := u.get(ctx, manifestURL.String(), maxManifest)
	if err != nil {
		return nil, err
	}
	sig, err := u.get(ctx, manifestURL.String()+".sig", maxSignature)
	if err != nil {
		return nil, err
	}
	if err := release.VerifyAny(u.cfg.Keys, body, sig); err != nil {
		return nil, wrap(ErrBadSignature, err)
	}
	m, err := release.Parse(body)
	if errors.Is(err, release.ErrWrongChannel) {
		return nil, wrap(ErrWrongChannel, err)
	}
	if err != nil {
		return nil, wrap(ErrBadManifest, err)
	}
	if _, err := release.ParseVersion(m.Version); err != nil {
		return nil, wrap(ErrBadManifest, err)
	}
	newer, err := release.Newer(u.cfg.Version, m.Version)
	if err != nil {
		return nil, wrap(ErrDevBuild, err)
	}
	c := &Check{
		Installed: u.cfg.Version,
		Available: m.Version,
		Newer:     newer,
		Platform:  u.Platform(),
		Manifest:  m,
	}
	if a, ok := m.Platforms[c.Platform]; ok {
		abs, err := a.Resolve(manifestURL)
		if err != nil {
			return nil, wrap(ErrBadManifest, err)
		}
		a.URL = abs
		c.Artifact = &a
	}
	return c, nil
}

// userAgent says the version, system and architecture, and nothing that
// identifies the user or the engine.
func (u *Updater) userAgent() string {
	return fmt.Sprintf("koecode/%s (%s; %s)", u.cfg.Version, u.cfg.GOOS, u.cfg.GOARCH)
}

func (u *Updater) request(ctx context.Context, rawURL string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", u.userAgent())
	resp, err := u.cfg.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		discardBody(resp)
		return nil, fmt.Errorf("GET %s: HTTP %d", redactURL(rawURL), resp.StatusCode)
	}
	return resp, nil
}

// maxDiscard bounds how much of an unwanted answer (an error page) is read
// to keep its connection: a longer one is not worth reading.
const maxDiscard = 64 << 10

// discardBody reads an unwanted answer to its end and closes it, so its
// connection is back in the client's pool before the next request. A body
// closed unread is drained by the client in the background, if at all, and
// the next request opens a new connection meanwhile.
func discardBody(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDiscard))
	resp.Body.Close()
}

// get downloads a small file (manifest, signature) of at most limit bytes.
func (u *Updater) get(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultManifestTimeout)
	defer cancel()
	resp, err := u.request(ctx, rawURL)
	if err != nil {
		return nil, wrap(ErrFetch, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, wrap(ErrFetch, err)
	}
	if int64(len(data)) > limit {
		return nil, fail(ErrFetch, "GET %s: more than %d bytes", redactURL(rawURL), limit)
	}
	return data, nil
}

// redactURL drops a URL's query and user info, so no log carries them.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(bad url)"
	}
	u.RawQuery, u.User, u.Fragment = "", nil, ""
	return u.String()
}

// Staged is a downloaded and verified binary, next to the installed one.
type Staged struct {
	// Path is the download, in the installed binary's directory.
	Path string
	// Version is the version it said when asked.
	Version string
}

// Discard deletes the download.
func (s *Staged) Discard() {
	if s != nil && s.Path != "" {
		_ = os.Remove(s.Path)
	}
}

// Download fetches c's binary into the installed binary's directory and
// verifies it: size, SHA-256 and that `<binary> version` says c.Available.
// Before downloading it checks the directory can be written. On any
// failure the download is deleted.
func (u *Updater) Download(ctx context.Context, c *Check) (st *Staged, err error) {
	if c.Artifact == nil {
		return nil, fail(ErrNoPlatform, "the manifest of %s has no binary for %s", c.Available, c.Platform)
	}
	dir := filepath.Dir(u.exe)
	// The download keeps the binary's extension: Windows runs only a
	// file named .exe (the preflight runs it).
	f, err := os.CreateTemp(dir, "."+filepath.Base(u.exe)+tempInfix+"*"+filepath.Ext(u.exe))
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, wrap(ErrNotWritable, err)
		}
		return nil, wrap(ErrDownload, err)
	}
	path := f.Name()
	defer func() {
		if err != nil {
			f.Close()
			_ = os.Remove(path)
		}
	}()
	resp, err := u.request(ctx, c.Artifact.URL)
	if err != nil {
		return nil, wrap(ErrDownload, err)
	}
	defer resp.Body.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, c.Artifact.Size+1))
	if err != nil {
		return nil, wrap(ErrDownload, err)
	}
	if n != c.Artifact.Size {
		return nil, fail(ErrSize, "downloaded %d bytes, the manifest says %d", n, c.Artifact.Size)
	}
	if sum := hex.EncodeToString(h.Sum(nil)); sum != c.Artifact.SHA256 {
		return nil, fail(ErrHash, "downloaded sha256 %s, the manifest says %s", sum, c.Artifact.SHA256)
	}
	if err = f.Chmod(0o755); err != nil {
		return nil, wrap(ErrDownload, err)
	}
	if err = f.Sync(); err != nil {
		return nil, wrap(ErrDownload, err)
	}
	if err = f.Close(); err != nil {
		return nil, wrap(ErrDownload, err)
	}
	got, err := u.preflight(ctx, path)
	if err != nil {
		return nil, err
	}
	if got != c.Available {
		err = fail(ErrPreflight, "the downloaded binary says version %q, the manifest says %q", got, c.Available)
		return nil, err
	}
	return &Staged{Path: path, Version: got}, nil
}

// preflight runs `<path> version` in English and returns the version it
// prints ("koecode <version> (…)").
func (u *Updater) preflight(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, u.cfg.PreflightTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "version")
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LC_MESSAGES=C", "LANG=C")
	cmd.Dir = os.TempDir()
	// A child that keeps stdout open must not hold Output past the kill.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fail(ErrPreflight, "running the downloaded binary: %v", err)
	}
	line, _, _ := strings.Cut(string(out), "\n")
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] != "koecode" {
		return "", fail(ErrPreflight, "the downloaded binary printed %q for its version", ids.ClipEllipsis(line, 120))
	}
	return fields[1], nil
}

// PreviousPath is where the engine of the state directory stateDir keeps its
// copy of the previous binary: next to it, <name>.previous-<id>, the id made
// of stateDir. Engines of several data folders may run one binary, each with
// its own marker, so none replaces or deletes another's copy.
func PreviousPath(exe, stateDir string) string {
	if abs, err := filepath.Abs(stateDir); err == nil {
		stateDir = abs
	}
	sum := sha256.Sum256([]byte(filepath.Clean(stateDir)))
	return exe + previousSuffix + hex.EncodeToString(sum[:4])
}

// Install swaps st into place: it keeps a copy of the installed binary as
// PreviousPath, writes the marker (from, to, the copy, no attempts yet,
// now) atomically, and renames the download over the installed binary,
// which is atomic: the path always holds a whole binary, the old one or
// the new one. If a marker of an update not yet confirmed
// is there and its copy exists, that copy (the last confirmed binary) is
// kept as the one to go back to.
func (u *Updater) Install(st *Staged) (m *Marker, err error) {
	defer func() {
		if err != nil {
			st.Discard()
		}
	}()
	prev := PreviousPath(u.exe, u.cfg.StateDir)
	from := u.cfg.Version
	keepPrev := false
	old, rerr := ReadMarker(u.cfg.StateDir)
	if rerr != nil && !errors.Is(rerr, jsonfile.ErrDamaged) {
		// It may be of the running version, on trial: the copy it needs to
		// go back would be replaced.
		return nil, wrap(ErrInstall, rerr)
	}
	if rerr == nil && old != nil && old.Exe == u.exe && old.To == u.cfg.Version {
		if _, serr := os.Stat(old.Previous); serr == nil {
			from, prev, keepPrev = old.From, old.Previous, true
		}
	}
	if !keepPrev {
		if err := copyBinary(u.exe, prev); err != nil {
			return nil, wrap(ErrInstall, err)
		}
	}
	m = &Marker{From: from, To: st.Version, Exe: u.exe, Previous: prev, Started: u.cfg.Now().UTC()}
	if err := WriteMarker(u.cfg.StateDir, m); err != nil {
		if !keepPrev {
			_ = os.Remove(prev)
		}
		return nil, wrap(ErrInstall, err)
	}
	if err := swap(st.Path, u.exe); err != nil {
		if keepPrev {
			// The running version is still on trial: its marker goes back, or its next
			// start would run without a watchdog.
			_ = WriteMarker(u.cfg.StateDir, old)
		} else {
			_ = RemoveMarker(u.cfg.StateDir)
			_ = os.Remove(prev)
		}
		return nil, wrap(ErrInstall, err)
	}
	platform.SyncDir(filepath.Dir(u.exe))
	return m, nil
}

// copyBinary makes dst a copy of src: a hard link when it can (instant, and
// src's inode stays whole when src's path is renamed over), else a full
// copy with the same mode, synced. A stale dst is retired first.
func copyBinary(src, dst string) error {
	if err := retire(dst, src); err != nil {
		return err
	}
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// Result is what Stage or Apply did.
type Result struct {
	Check *Check
	// UpToDate: the channel has no newer version; nothing was downloaded.
	UpToDate bool
	// Staged is the verified binary of the channel's version that Stage
	// left to install (InstallStaged), nil when UpToDate or Held.
	Staged *Staged
	// Marker is the marker of the update Apply installed, nil when
	// UpToDate or Held.
	Marker *Marker
	// Held is the rollback record when an automatic update left the
	// channel's version alone because it is the one rolled back; nothing
	// was downloaded.
	Held *Rollback
}

// ApplyOptions are one Stage, InstallStaged or Apply.
type ApplyOptions struct {
	// Automatic: the engine's own initiative (the periodic check). It
	// never applies the version last rolled back while its cooldown runs,
	// and says so in Result.Held.
	Automatic bool
	// Running and Started are the running process's version (the
	// Updater's when empty) and start: a marker of another version written
	// after it means another process swapped the binary meanwhile, and
	// this one must not update over it (ErrPending, PendingFor).
	Running string
	Started time.Time
	// Downloading, when set, is told the check before a download.
	Downloading func(*Check)
}

// pending is the update of another process this one must not update over
// (ErrPending), or nil.
func (u *Updater) pending(o ApplyOptions) error {
	if o.Running == "" {
		o.Running = u.cfg.Version
	}
	if p := PendingFor(u.cfg.StateDir, u.exe, o.Running, o.Started); p != nil {
		return &Error{Kind: ErrPending, Err: fmt.Errorf("pending update to %s", p.To)}
	}
	return nil
}

// Stage is an update's first step, explicit or automatic: under the update
// lock, it refuses a pending update of another process, checks the channel
// and, when it has a newer version that is not held back, makes sure a
// verified binary of it is staged. have is the binary staged before (nil:
// none): kept when it is the channel's version, so nothing is downloaded
// again, and deleted once the channel offers another version or nothing
// newer, before any new download, or when another process's update is
// pending. Result.Staged is what to install (InstallStaged), also when
// Stage fails before it knows the channel's version (have, kept); the
// caller owns it and discards it when it gives up.
func (u *Updater) Stage(ctx context.Context, o ApplyOptions, have *Staged) (*Result, error) {
	lock, err := Lock(u.cfg.StateDir)
	if err != nil {
		return &Result{Staged: have}, err
	}
	defer func() { _ = lock.Unlock() }() // closing the lock file releases it anyway
	if err := u.pending(o); err != nil {
		have.Discard()
		return nil, err
	}
	c, err := u.Check(ctx)
	if err != nil {
		return &Result{Staged: have}, err
	}
	if have != nil && (!c.Newer || have.Version != c.Available) {
		have.Discard()
		have = nil
	}
	if !c.Newer {
		return &Result{Check: c, UpToDate: true}, nil
	}
	if o.Automatic {
		// An unreadable record holds nothing: it is rewritten on the next
		// rollback.
		if r, _ := ReadRollback(u.cfg.StateDir); SkipReverted(r, c.Available, u.cfg.Now()) {
			have.Discard()
			return &Result{Check: c, Held: r}, nil
		}
	}
	if have != nil {
		return &Result{Check: c, Staged: have}, nil
	}
	if o.Downloading != nil {
		o.Downloading(c)
	}
	st, err := u.Download(ctx, c)
	if err != nil {
		return &Result{Check: c}, err
	}
	return &Result{Check: c, Staged: st}, nil
}

// InstallStaged is an update's second step: under the update lock again,
// it refuses a pending update of another process (one that installed
// since st was staged) and swaps st into place (Install). st is consumed:
// installed or, on any failure, deleted. A staged file gone from disk
// fails with the install error (ErrInstall).
func (u *Updater) InstallStaged(o ApplyOptions, st *Staged) (*Marker, error) {
	lock, err := Lock(u.cfg.StateDir)
	if err != nil {
		st.Discard()
		return nil, err
	}
	defer func() { _ = lock.Unlock() }()
	if err := u.pending(o); err != nil {
		st.Discard()
		return nil, err
	}
	return u.Install(st)
}

// Apply is Stage then InstallStaged, for an update that does not wait in
// between (koecode update without an engine). The new binary runs from
// the next start; the marker makes that start a trial (boot.go).
func (u *Updater) Apply(ctx context.Context, o ApplyOptions) (*Result, error) {
	res, err := u.Stage(ctx, o, nil)
	if err != nil || res.Staged == nil {
		// have is nil: no Staged on a failure.
		return res, err
	}
	st := res.Staged
	res.Staged = nil
	if res.Marker, err = u.InstallStaged(o, st); err != nil {
		res.Marker = nil
		return res, err
	}
	return res, nil
}

// LeftoverDownloads lists the leftovers in the binary's directory, for the
// next start to delete: downloads of an update cut in the middle (a crash
// between download and swap), and binaries moved aside because something
// still ran them (leftoverName).
func LeftoverDownloads(exe string) []string {
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), "."+filepath.Base(exe)+tempInfix+"*"))
	return matches
}

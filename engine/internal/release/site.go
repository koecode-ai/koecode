// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrWrongChannel is returned by Parse for a manifest that does not
// declare Channel.
var ErrWrongChannel = errors.New("release: the manifest is for another channel")

// Binary is one file of scripts/build.sh and the manifest platforms it
// serves.
type Binary struct {
	File      string
	Platforms []string
}

// Binaries are the files a release publishes. darwin is published as the
// universal binary only.
var Binaries = []Binary{
	{"koecode-linux-amd64", []string{"linux-amd64"}},
	{"koecode-linux-arm64", []string{"linux-arm64"}},
	{"koecode-darwin-universal", []string{"darwin-arm64", "darwin-amd64"}},
	{"koecode-windows-amd64.exe", []string{"windows-amd64"}},
	{"koecode-windows-arm64.exe", []string{"windows-arm64"}},
}

// ReleaseDir is where a version's binaries go, relative to the site root
// (and so to the manifests): releases/<version>/.
func ReleaseDir(version string) string { return "releases/" + version + "/" }

// Built is a manifest made from a folder of binaries, before it is
// signed.
type Built struct {
	Manifest Manifest
	Files    []File   // the binaries found, in the order asked
	Missing  []string // the binaries the folder does not have
}

// File is one binary of a Built: its name under ReleaseDir and its bytes.
type File struct {
	Name string
	Data []byte
}

// BuildManifest reads binaries from dist and describes each one in a
// manifest of version published at now: its URL relative to the manifest
// (ReleaseDir(version) + name), its size and its SHA-256, for every
// platform it serves. A binary missing from dist goes to Missing; an empty
// one is an error.
func BuildManifest(dist, version string, now time.Time, binaries []Binary) (*Built, error) {
	b := &Built{Manifest: Manifest{
		Schema:    Schema,
		Channel:   Channel,
		Version:   version,
		Published: now.UTC().Format(time.RFC3339),
		Platforms: map[string]Artifact{},
	}}
	rel := ReleaseDir(version)
	for _, bin := range binaries {
		path := filepath.Join(dist, bin.File)
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			b.Missing = append(b.Missing, bin.File)
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("%s is empty", path)
		}
		sum := sha256.Sum256(data)
		a := Artifact{URL: rel + bin.File, Size: int64(len(data)), SHA256: hex.EncodeToString(sum[:])}
		for _, p := range bin.Platforms {
			b.Manifest.Platforms[p] = a
		}
		b.Files = append(b.Files, File{Name: bin.File, Data: data})
	}
	return b, nil
}

// WriteFiles copies the binaries under <site>/<ReleaseDir(version)>.
func (b *Built) WriteFiles(site string) error {
	dst := filepath.Join(site, filepath.FromSlash(ReleaseDir(b.Manifest.Version)))
	if err := os.MkdirAll(dst, 0o755); err != nil { //nolint:gosec // G301: a web server serves the release site
		return err
	}
	for _, f := range b.Files {
		if err := os.WriteFile(filepath.Join(dst, f.Name), f.Data, 0o644); err != nil { //nolint:gosec // G306: the published binaries
			return err
		}
	}
	return nil
}

// Encode writes the manifest as packaging/manifest.md asks: indented JSON,
// no \u escapes of <, > and &, a trailing newline.
func Encode(m Manifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CheckRelativeURL checks an artifact's relative URL against
// packaging/manifest.md: a plain path, never starting with / and never
// containing "..", with no query, fragment or backslash. The installer
// applies the same rule in shell (resolve_url).
func CheckRelativeURL(ref string) error {
	switch {
	case ref == "":
		return errors.New("empty url")
	case strings.Contains(ref, "://"):
		return fmt.Errorf("url %q is absolute", ref)
	case strings.HasPrefix(ref, "/"):
		return fmt.Errorf("url %q: relative urls never start with /", ref)
	case strings.Contains(ref, ".."):
		return fmt.Errorf("url %q: relative urls never contain \"..\"", ref)
	case strings.ContainsAny(ref, "?#\\"):
		return fmt.Errorf("url %q is not a plain relative path", ref)
	}
	return nil
}

// checkURL is the rule of Parse, which does not know where the manifest
// came from: an absolute http(s) URL with a host, or a relative one.
func checkURL(ref string) error {
	if !strings.Contains(ref, "://") {
		return CheckRelativeURL(ref)
	}
	u, err := url.Parse(ref)
	if err != nil {
		return fmt.Errorf("url %q: %w", ref, err)
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("url %q: an absolute url is https with a host", ref)
	}
	return nil
}

// Resolve is the artifact's absolute URL for a manifest fetched from
// manifest: an absolute URL as it is (https; http only when the manifest
// itself came over http, a local test server), a relative one resolved
// against the manifest's (RFC 3986).
func (a Artifact) Resolve(manifest *url.URL) (string, error) {
	if err := checkURL(a.URL); err != nil {
		return "", err
	}
	r, err := url.Parse(a.URL)
	if err != nil {
		return "", fmt.Errorf("url %q: %w", a.URL, err)
	}
	if r.IsAbs() {
		if r.Scheme != "https" && manifest.Scheme != "http" {
			return "", fmt.Errorf("url %q: http only for a manifest that came over http", a.URL)
		}
		return r.String(), nil
	}
	return manifest.ResolveReference(r).String(), nil
}

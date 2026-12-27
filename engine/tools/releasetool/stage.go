// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/ed25519"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/release"
)

func cmdPubkey(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("pubkey", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyPath := keyFlag(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	priv, err := loadKey(*keyPath, getenv)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, release.EncodePublicKey(priv.Public().(ed25519.PublicKey)))
	return nil
}

// manifestFile is the manifest's name in the site; its signature adds .sig.
const manifestFile = release.Channel + ".json"

// StageOptions is one staging of a release into a site folder.
type StageOptions struct {
	Dist    string // folder with the binaries of scripts/build.sh
	Site    string // folder that mirrors the bucket
	Version string // the release tag, e.g. v0.4.0
	// Current is a folder with the bucket's current stable.json (missing
	// when nothing was ever published). Empty means unknown (a dry run).
	Current string
	// Partial allows a release without all the binaries (a dry run without
	// the macOS job); a real publication needs them all.
	Partial bool
	Key     ed25519.PrivateKey
	Now     time.Time
}

// Staged says what a staging wrote.
type Staged struct {
	Binaries []string // site-relative paths of the binaries
	Notes    []string // what to know about it
}

// Stage copies the binaries under <site>/releases/<version>/ and writes and
// signs stable.json. It never goes back: a version older than the current
// one is refused.
func Stage(o StageOptions) (*Staged, error) {
	if err := release.CheckTag(o.Version); err != nil {
		return nil, err
	}
	if len(o.Key) != ed25519.PrivateKeySize {
		return nil, errors.New("stage: no signing key")
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	st := &Staged{}
	if entries, err := os.ReadDir(o.Site); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("stage: %s is not empty: stage into a new folder, so no old file is published", o.Site)
	}

	if o.Current != "" {
		current, note := currentVersion(o.Current)
		if note != "" {
			st.Notes = append(st.Notes, note)
		}
		if current != "" && newer(current, o.Version) {
			return nil, fmt.Errorf("stage: %s announces %s, newer than %s: it never goes back", manifestFile, current, o.Version)
		}
	}

	b, err := release.BuildManifest(o.Dist, o.Version, o.Now, release.Binaries)
	if err != nil {
		return nil, fmt.Errorf("stage: %w", err)
	}
	if len(b.Missing) > 0 {
		if !o.Partial || len(b.Files) == 0 {
			return nil, fmt.Errorf("stage: missing binaries in %s: %v", o.Dist, b.Missing)
		}
		st.Notes = append(st.Notes, fmt.Sprintf("partial release (dry run): no %v", b.Missing))
	}
	if err := b.WriteFiles(o.Site); err != nil {
		return nil, err
	}
	for _, f := range b.Files {
		st.Binaries = append(st.Binaries, release.ReleaseDir(o.Version)+f.Name)
	}
	body, err := release.Encode(b.Manifest)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(o.Site, manifestFile)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path+".sig", release.Sign(o.Key, body), 0o644); err != nil {
		return nil, err
	}
	return st, nil
}

// currentVersion reads <dir>/stable.json; "" when it does not exist or
// cannot be read as a manifest (it is then replaced as if missing, and the
// note says so).
func currentVersion(dir string) (version, note string) {
	data, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", ""
	}
	if err != nil {
		return "", fmt.Sprintf("%s: cannot read the current one (%v), treated as missing", manifestFile, err)
	}
	m, err := release.Parse(data)
	if err != nil {
		return "", fmt.Sprintf("%s: the current one is not a valid manifest (%v), treated as missing", manifestFile, err)
	}
	if _, err := release.ParseVersion(m.Version); err != nil {
		return "", fmt.Sprintf("%s: the current version %q is not a semantic version, treated as missing", manifestFile, m.Version)
	}
	return m.Version, ""
}

// newer reports whether a is newer than b in semver order (the updater's).
func newer(a, b string) bool {
	n, err := release.Newer(b, a)
	return err == nil && n
}

func cmdStage(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("stage", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyPath := keyFlag(fs)
	dist := fs.String("dist", "dist", "folder with the binaries of scripts/build.sh")
	site := fs.String("site", "", "folder that mirrors the bucket (required)")
	version := fs.String("version", "", "the release tag, e.g. v0.4.0 (required)")
	current := fs.String("current", "", "folder with the bucket's current stable.json (missing: never published); empty: unknown")
	partial := fs.Bool("partial", false, "allow missing binaries (dry runs only)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *site == "" || *version == "" {
		return errors.New("stage: -site and -version are required")
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("stage: unexpected arguments %v", fs.Args())
	}
	priv, err := loadKey(*keyPath, getenv)
	if err != nil {
		return err
	}
	st, err := Stage(StageOptions{Dist: *dist, Site: *site, Version: *version, Current: *current, Partial: *partial, Key: priv})
	if err != nil {
		return err
	}
	for _, b := range st.Binaries {
		fmt.Fprintf(stdout, "binary   %s\n", b)
	}
	fmt.Fprintf(stdout, "manifest %s %s\n", manifestFile, *version)
	for _, n := range st.Notes {
		fmt.Fprintf(stdout, "note     %s\n", n)
	}
	return nil
}

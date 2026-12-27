// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package dev is `releasetool dev`, the test side of the release format of
// packaging/manifest.md: it makes a test Ed25519 key pair outside the
// repository, publishes the binaries of dist/ as a signed manifest
// (optionally tampered with, for the negative tests), and serves the result
// over plain HTTP, so the installer and the updater can be run against a
// local get.koecode.ai.
//
//	go run ./tools/releasetool dev keygen  -dir /tmp/kc-key
//	go run ./tools/releasetool dev publish -key /tmp/kc-key/test.key -out /tmp/kc-site -version 0.4.0
//	go run ./tools/releasetool dev serve   -dir /tmp/kc-site -addr 127.0.0.1:8099
//
// Then: KOECODE_INSTALL_BASE=http://127.0.0.1:8099 \
// KOECODE_INSTALL_PUBKEY="$(cat /tmp/kc-key/test.pub)" sh packaging/install.sh
//
// The test key is never the production key: production keys are made by
// `releasetool keygen` (docs/release.md) and never touch a test folder.
package dev

import (
	"bufio"
	"crypto/ed25519"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/release"
)

const usage = `usage: releasetool dev <command> [flags]   (releasetool dev <command> -h for its flags)
  keygen    make a test key pair (outside any repository)
  publish   publish dist/ as a signed (optionally tampered) test site
  serve     serve a site folder over HTTP`

// Run runs `releasetool dev <args>`.
func Run(args []string, stdout, stderr io.Writer) error {
	if len(args) < 1 {
		fmt.Fprintln(stderr, usage)
		return errors.New("dev: no command")
	}
	switch args[0] {
	case "keygen":
		return keygen(args[1:], stdout, stderr)
	case "publish":
		return publish(args[1:], stdout, stderr)
	case "serve":
		return serve(args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		fmt.Fprintln(stdout, usage)
		return nil
	}
	fmt.Fprintln(stderr, usage)
	return fmt.Errorf("dev: unknown command %q", args[0])
}

// defaultKeyDir is where keygen writes and publish reads by default.
func defaultKeyDir() string { return filepath.Join(os.TempDir(), "koecode-testkey") }

// keygen writes test.key and test.pub (release.GenerateKeyPair) to a
// folder outside any git work tree.
func keygen(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dev keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", defaultKeyDir(), "folder for test.key and test.pub (outside the repository)")
	force := fs.Bool("force", false, "replace an existing key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	kp, err := release.GenerateKeyPair(*dir, "test", *force)
	if errors.Is(err, release.ErrKeyExists) {
		return fmt.Errorf("dev keygen: %w (use -force to replace it)", err)
	}
	if err != nil {
		return fmt.Errorf("dev keygen: %w", err)
	}
	fmt.Fprintf(stdout, "test key pair in %s\npublic key (KOECODE_INSTALL_PUBKEY): %s\n", kp.Dir, release.EncodePublicKey(kp.Public))
	return nil
}

const tamperHelp = `comma-separated changes for negative tests:
  signature   change the manifest after signing it (one space more)
  wrongkey    sign with a throwaway key instead of -key
  sha256      flip one byte of every binary (same size, other SHA-256)
  size        declare one byte more than each binary has
  truncate    cut every binary to half (a download cut short)
  json        publish (and sign) a manifest that is not valid JSON
  channel     declare another channel inside the manifest
  drop=<p>    leave platform <p> out (e.g. drop=linux-amd64)`

func publish(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dev publish", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyPath := fs.String("key", filepath.Join(defaultKeyDir(), "test.key"), "test private key (releasetool dev keygen)")
	dist := fs.String("dist", "dist", "folder with the binaries of scripts/build.sh")
	out := fs.String("out", "", "site folder to write (required)")
	version := fs.String("version", "", "version in the manifest (default: the one in <dist>/sizes.txt); must be what `koecode version` of those binaries prints")
	base := fs.String("base", "", "absolute URL prefix for the binaries (default: relative URLs, resolved against the manifest)")
	tamper := fs.String("tamper", "", tamperHelp)
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *out == "" {
		return errors.New("dev publish: -out is required")
	}
	if *version == "" {
		v, err := distVersion(filepath.Join(*dist, "sizes.txt"))
		if err != nil {
			return fmt.Errorf("dev publish: no -version and %w", err)
		}
		*version = v
	}
	data, err := os.ReadFile(*keyPath)
	if err != nil {
		return fmt.Errorf("dev publish: %w", err)
	}
	priv, err := release.LoadPrivateKey(data, *keyPath)
	if err != nil {
		return err
	}
	tampers := map[string]string{}
	for _, t := range strings.Split(*tamper, ",") {
		if t = strings.TrimSpace(t); t == "" {
			continue
		}
		name, value, _ := strings.Cut(t, "=")
		switch name {
		case "signature", "wrongkey", "sha256", "size", "truncate", "json", "channel", "drop":
			tampers[name] = value
		default:
			return fmt.Errorf("dev publish: unknown -tamper %q", t)
		}
	}
	has := func(name string) bool { _, ok := tampers[name]; return ok }

	b, err := release.BuildManifest(*dist, *version, time.Now(), devBinaries(*dist))
	if err != nil {
		return fmt.Errorf("dev publish: %w", err)
	}
	m := b.Manifest
	for _, p := range release.Platforms {
		if _, ok := m.Platforms[p]; !ok {
			fmt.Fprintf(stderr, "releasetool dev: no binary for %s in %s, left out\n", p, *dist)
		}
	}
	if p, ok := tampers["drop"]; ok {
		delete(m.Platforms, p)
	}
	for p, a := range m.Platforms {
		a.URL = *base + a.URL
		if has("size") {
			a.Size++
		}
		m.Platforms[p] = a
	}
	for i := range b.Files {
		data := b.Files[i].Data
		if has("sha256") {
			data = slices.Clone(data)
			data[len(data)/2] ^= 0xff
		}
		if has("truncate") {
			data = data[:len(data)/2]
		}
		b.Files[i].Data = data
	}
	if err := b.WriteFiles(*out); err != nil {
		return err
	}
	if has("channel") {
		m.Channel = "another"
	}
	body, err := release.Encode(m)
	if err != nil {
		return err
	}
	if has("json") {
		body = body[:len(body)/2]
	}
	signer := priv
	if has("wrongkey") {
		_, signer, _ = ed25519.GenerateKey(nil)
	}
	sig := release.Sign(signer, body)
	if has("signature") {
		body = append([]byte(" "), body...)
	}
	manifest := filepath.Join(*out, release.Channel+".json")
	if err := os.WriteFile(manifest, body, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(manifest+".sig", sig, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "published %s (%d platforms) in %s\n", *version, len(m.Platforms), *out)
	return nil
}

// devBinaries is release.Binaries, with the per-architecture darwin
// binaries of scripts/build.sh in place of the universal one when dist has
// no universal binary (a build of one architecture).
func devBinaries(dist string) []release.Binary {
	var bins []release.Binary
	for _, b := range release.Binaries {
		if b.File != "koecode-darwin-universal" {
			bins = append(bins, b)
			continue
		}
		if _, err := os.Stat(filepath.Join(dist, b.File)); err == nil {
			bins = append(bins, b)
			continue
		}
		for _, p := range b.Platforms {
			bins = append(bins, release.Binary{File: "koecode-" + p, Platforms: []string{p}})
		}
	}
	return bins
}

// distVersion reads the version from the first line of scripts/build.sh's
// sizes.txt: "# koecode <version>, built <time>".
func distVersion(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	rest, ok := strings.CutPrefix(line, "# koecode ")
	v, _, ok2 := strings.Cut(rest, ",")
	if !ok || !ok2 || v == "" {
		return "", fmt.Errorf("%s has no version line", path)
	}
	return v, nil
}

// serve serves a site folder over HTTP and logs each request to stderr.
// Its first line on stdout, "serving <dir> on http://<addr>", gives the
// address (the scripts read the port of -addr 127.0.0.1:0 from it).
func serve(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("dev serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "site folder (releasetool dev publish -out)")
	addr := fs.String("addr", "127.0.0.1:8099", "address to listen on (port 0 picks a free one)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" {
		return errors.New("dev serve: -dir is required")
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "serving %s on http://%s\n", *dir, ln.Addr())
	requests := log.New(stderr, "releasetool dev: ", 0)
	files := http.FileServer(http.Dir(*dir))
	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Printf("%s %s", r.Method, r.URL.Path)
			files.ServeHTTP(w, r)
		}),
	}
	return srv.Serve(ln)
}

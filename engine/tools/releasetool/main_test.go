// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/updater"
)

func TestTagCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"tag", "v1.2.3"}, noEnv, &out, &errOut); err != nil || out.Len() != 0 {
		t.Fatalf("tag: %q, %v", out.String(), err)
	}
	if err := run([]string{"tag", "v1.2.3-beta.1"}, noEnv, &out, &errOut); err == nil || !strings.Contains(err.Error(), "vX.Y.Z") {
		t.Fatalf("a pre-release: %v", err)
	}
}

func noEnv(string) string { return "" }

// testKey returns a key pair and its private key as PKCS#8 PEM.
func testKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestPubkeyAndKeyErrors(t *testing.T) {
	pub, _, pemKey := testKey(t)
	env := func(k string) string {
		if k == KeyEnv {
			return pemKey
		}
		return ""
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"pubkey"}, env, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != release.EncodePublicKey(pub) {
		t.Fatalf("pubkey printed %q", out.String())
	}
	keyFile := filepath.Join(t.TempDir(), "release.key")
	if err := os.WriteFile(keyFile, []byte(pemKey), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"pubkey", "-key", keyFile}, noEnv, &out, &errOut); err != nil || strings.TrimSpace(out.String()) != release.EncodePublicKey(pub) {
		t.Fatalf("pubkey -key: %q, %v", out.String(), err)
	}

	// A missing key names the variable; a bad one names its source and
	// never shows its content.
	if err := run([]string{"pubkey"}, noEnv, &out, &errOut); err == nil || !strings.Contains(err.Error(), KeyEnv) {
		t.Fatalf("missing key: %v", err)
	}
	_, rsaLike, _ := testKey(t)
	notPEM := "secret-material-" + release.EncodePublicKey(rsaLike.Public().(ed25519.PublicKey))
	badEnv := func(k string) string {
		if k == KeyEnv {
			return notPEM
		}
		return ""
	}
	err := run([]string{"pubkey"}, badEnv, &out, &errOut)
	if err == nil || !strings.Contains(err.Error(), KeyEnv) || strings.Contains(err.Error(), "secret-material") {
		t.Fatalf("bad key: %v", err)
	}
	garbled := strings.Replace(pemKey, "\n", "\nAAAA", 2)
	garbledEnv := func(k string) string {
		if k == KeyEnv {
			return garbled
		}
		return ""
	}
	if err := run([]string{"pubkey"}, garbledEnv, &out, &errOut); err == nil || strings.Contains(err.Error(), pemBody(pemKey)[:20]) {
		t.Fatalf("garbled key: %v", err)
	}
}

// pemBody is the base64 body of a PEM block, the part that must never be
// printed.
func pemBody(p string) string {
	lines := strings.Split(strings.TrimSpace(p), "\n")
	return strings.Join(lines[1:len(lines)-1], "")
}

// fakeDist writes the three release binaries; each carries keyText (as a
// release binary carries its embedded key) and says version when run.
func fakeDist(t *testing.T, version, keyText string) string {
	t.Helper()
	dist := t.TempDir()
	for _, b := range release.Binaries {
		script := fmt.Sprintf("#!/bin/sh\n# %s\n# key %s\necho 'koecode %s (fake; %s)'\n", b.File, keyText, version, b.File)
		if err := os.WriteFile(filepath.Join(dist, b.File), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dist
}

func stage(t *testing.T, o StageOptions) *Staged {
	t.Helper()
	st, err := Stage(o)
	if err != nil {
		t.Fatalf("Stage %s: %v", o.Version, err)
	}
	return st
}

// bucket is a folder playing the bucket: each staging is copied over it,
// as publish.sh uploads a staged site.
func publishTo(t *testing.T, bucket string, st string) {
	t.Helper()
	err := filepath.Walk(st, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(st, p)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(bucket, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStageAndVerify(t *testing.T) {
	pub, priv, _ := testKey(t)
	dist := fakeDist(t, "v0.4.0", release.EncodePublicKey(pub))
	site := filepath.Join(t.TempDir(), "site")
	stage(t, StageOptions{Dist: dist, Site: site, Version: "v0.4.0", Current: t.TempDir(), Key: priv, Now: time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)})
	for _, f := range []string{"releases/v0.4.0/koecode-linux-amd64", "releases/v0.4.0/koecode-linux-arm64", "releases/v0.4.0/koecode-darwin-universal", "stable.json", "stable.json.sig"} {
		if _, err := os.Stat(filepath.Join(site, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	body, _ := os.ReadFile(filepath.Join(site, "stable.json"))
	m, err := release.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "v0.4.0" || m.Published != "2026-11-13T10:00:00Z" || len(m.Platforms) != 6 {
		t.Fatalf("manifest %+v", m)
	}
	if m.Platforms["darwin-arm64"] != m.Platforms["darwin-amd64"] || m.Platforms["darwin-arm64"].URL != "releases/v0.4.0/koecode-darwin-universal" {
		t.Fatalf("darwin entries %+v", m.Platforms)
	}
	if bytes.Contains(body, []byte(`\u`)) || !bytes.HasSuffix(body, []byte("}\n")) {
		t.Fatalf("manifest layout:\n%s", body)
	}
	v, err := Verify(VerifyOptions{Site: site, Keys: []ed25519.PublicKey{pub}, Version: "v0.4.0", Binaries: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Files) != len(release.Binaries) {
		t.Fatalf("verified %+v", v)
	}

	// Staging twice into the same folder is refused.
	if _, err := Stage(StageOptions{Dist: dist, Site: site, Version: "v0.4.0", Key: priv}); err == nil {
		t.Fatal("staged into a folder that is not empty")
	}
}

func TestVerifyRefuses(t *testing.T) {
	pub, priv, _ := testKey(t)
	other, _, _ := testKey(t)
	fresh := func(t *testing.T, keyText string) string {
		site := filepath.Join(t.TempDir(), "site")
		stage(t, StageOptions{Dist: fakeDist(t, "v0.4.0", keyText), Site: site, Version: "v0.4.0", Key: priv})
		return site
	}
	flip := func(t *testing.T, path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data[len(data)/2] ^= 0x01
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		keyText string
		pub     ed25519.PublicKey
		change  func(t *testing.T, site string)
		want    string
	}{
		"other key":       {keyText: release.EncodePublicKey(pub), pub: other, want: "does not verify"},
		"manifest byte":   {keyText: release.EncodePublicKey(pub), pub: pub, change: func(t *testing.T, s string) { flip(t, filepath.Join(s, "stable.json")) }, want: "does not verify"},
		"binary byte":     {keyText: release.EncodePublicKey(pub), pub: pub, change: func(t *testing.T, s string) { flip(t, filepath.Join(s, "releases/v0.4.0/koecode-linux-arm64")) }, want: "SHA-256"},
		"binary cut":      {keyText: release.EncodePublicKey(pub), pub: pub, change: func(t *testing.T, s string) { cut(t, filepath.Join(s, "releases/v0.4.0/koecode-linux-amd64")) }, want: "bytes"},
		"binary missing":  {keyText: release.EncodePublicKey(pub), pub: pub, change: func(t *testing.T, s string) { rm(t, filepath.Join(s, "releases/v0.4.0/koecode-darwin-universal")) }, want: "koecode-darwin-universal"},
		"no signature":    {keyText: release.EncodePublicKey(pub), pub: pub, change: func(t *testing.T, s string) { rm(t, filepath.Join(s, "stable.json.sig")) }, want: "no signature"},
		"binary w/o key":  {keyText: "UNSET", pub: pub, want: "does not carry the public key"},
		"binary, 2nd key": {keyText: release.EncodePublicKey(other), pub: pub, want: "does not carry the public key"},
	} {
		t.Run(name, func(t *testing.T) {
			site := fresh(t, tc.keyText)
			if tc.change != nil {
				tc.change(t, site)
			}
			_, err := Verify(VerifyOptions{Site: site, Keys: []ed25519.PublicKey{tc.pub}, Binaries: true})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Verify: %v, want %q", err, tc.want)
			}
		})
	}

	site := fresh(t, release.EncodePublicKey(pub))
	if _, err := Verify(VerifyOptions{Site: site, Keys: []ed25519.PublicKey{pub}, Version: "v0.4.1"}); err == nil {
		t.Fatal("accepted another version")
	}
	if _, err := Verify(VerifyOptions{Site: t.TempDir(), Keys: []ed25519.PublicKey{pub}}); err == nil || !strings.Contains(err.Error(), "no manifest") {
		t.Fatalf("empty site: %v", err)
	}
}

// verify -pub-file reads the two keys of a release.pub: a site signed with
// the next key verifies, one signed with a foreign key does not, and
// binaries that carry only one of the two keys are refused.
func TestVerifyKeyFileWithTwoKeys(t *testing.T) {
	current, _, _ := testKey(t)
	next, nextPriv, _ := testKey(t)
	_, foreign, _ := testKey(t)
	keyFile := filepath.Join(t.TempDir(), "release.pub")
	both := release.EncodePublicKey(current) + "\n" + release.EncodePublicKey(next) + "\n"
	if err := os.WriteFile(keyFile, []byte("# current, then next\n"+both), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		signer  ed25519.PrivateKey
		keyText string
		want    string // "" for success
	}{
		"signed with the next key":  {signer: nextPriv, keyText: both},
		"signed with a foreign key": {signer: foreign, keyText: both, want: "does not verify"},
		"binary with only one key":  {signer: nextPriv, keyText: release.EncodePublicKey(next), want: "does not carry the public key " + release.EncodePublicKey(current)},
	} {
		t.Run(name, func(t *testing.T) {
			site := filepath.Join(t.TempDir(), "site")
			stage(t, StageOptions{Dist: fakeDist(t, "v0.4.0", tc.keyText), Site: site, Version: "v0.4.0", Key: tc.signer})
			var out, errOut bytes.Buffer
			err := run([]string{"verify", "-site", site, "-pub-file", keyFile, "-binaries"}, noEnv, &out, &errOut)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("verify: %v, want %q", err, tc.want)
			}
		})
	}
}

func cut(t *testing.T, path string) {
	t.Helper()
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, data[:len(data)-1], 0o644); err != nil {
		t.Fatal(err)
	}
}

func rm(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// A stable.json already published never goes back.
func TestStageNeverGoesBack(t *testing.T) {
	_, priv, _ := testKey(t)
	bucket := t.TempDir()
	try := func(version string) (*Staged, string, error) {
		site := filepath.Join(t.TempDir(), "site")
		st, err := Stage(StageOptions{Dist: fakeDist(t, version, ""), Site: site, Version: version, Current: bucket, Key: priv})
		return st, site, err
	}
	_, site, err := try("v0.5.1")
	if err != nil {
		t.Fatal(err)
	}
	publishTo(t, bucket, site)
	if _, _, err := try("v0.5.0"); err == nil || !strings.Contains(err.Error(), "never goes back") {
		t.Fatalf("v0.5.0 over v0.5.1: %v", err)
	}
	for _, version := range []string{"v0.5.1", "v0.5.2"} {
		if _, _, err := try(version); err != nil {
			t.Fatalf("%s over v0.5.1: %v", version, err)
		}
	}
	// One that cannot be read is replaced as missing, and it says so.
	if err := os.WriteFile(filepath.Join(bucket, "stable.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st, _, err := try("v0.4.0"); err != nil || !strings.Contains(strings.Join(st.Notes, "\n"), "treated as missing") {
		t.Fatalf("unreadable stable.json: %+v, %v", st, err)
	}
}

func TestStageDryRunAndPartial(t *testing.T) {
	_, priv, _ := testKey(t)
	dist := fakeDist(t, "v0.4.0", "")
	// Without darwin: refused, unless partial.
	rm(t, filepath.Join(dist, "koecode-darwin-universal"))
	if _, err := Stage(StageOptions{Dist: dist, Site: filepath.Join(t.TempDir(), "s"), Version: "v0.4.0", Key: priv}); err == nil || !strings.Contains(err.Error(), "koecode-darwin-universal") {
		t.Fatalf("missing darwin: %v", err)
	}
	site := filepath.Join(t.TempDir(), "s")
	st := stage(t, StageOptions{Dist: dist, Site: site, Version: "v0.4.0", Key: priv, Partial: true})
	body, _ := os.ReadFile(filepath.Join(site, "stable.json"))
	m, _ := release.Parse(body)
	if len(st.Binaries) != 4 || len(m.Platforms) != 4 {
		t.Fatalf("partial: %+v %+v", st, m.Platforms)
	}
	// An invalid tag stages nothing.
	site = filepath.Join(t.TempDir(), "s")
	if _, err := Stage(StageOptions{Dist: dist, Site: site, Version: "v1.2.3-beta.1", Key: priv}); err == nil {
		t.Fatal("staged a pre-release")
	}
	if _, err := os.Stat(site); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an invalid tag left files")
	}
}

// What stage writes is accepted by the engine's own updater: it
// checks the manifest with the key and downloads and checks the binary,
// for each platform.
func TestUpdaterAcceptsStaged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binaries are shell scripts")
	}
	pub, priv, _ := testKey(t)
	site := filepath.Join(t.TempDir(), "site")
	stage(t, StageOptions{Dist: fakeDist(t, "v0.5.0", release.EncodePublicKey(pub)), Site: site, Version: "v0.5.0", Current: t.TempDir(), Key: priv})
	srv := httptest.NewServer(http.FileServer(http.Dir(site)))
	defer srv.Close()

	for _, p := range release.Platforms {
		goos, goarch, _ := strings.Cut(p, "-")
		exe := filepath.Join(t.TempDir(), "koecode")
		if err := os.WriteFile(exe, []byte("#!/bin/sh\necho 'koecode v0.4.0 (old)'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		u, err := updater.New(updater.Config{Base: srv.URL, Keys: []ed25519.PublicKey{pub}, Version: "v0.4.0", Exe: exe, StateDir: t.TempDir(), GOOS: goos, GOARCH: goarch})
		if err != nil {
			t.Fatal(err)
		}
		c, err := u.Check(context.Background())
		if err != nil {
			t.Fatalf("%s: Check: %v", p, err)
		}
		if c.Available != "v0.5.0" {
			t.Fatalf("%s: available %q", p, c.Available)
		}
		st, err := u.Download(context.Background(), c)
		if err != nil {
			t.Fatalf("%s: Download: %v", p, err)
		}
		st.Discard()
	}

	// The same updater with another key refuses the manifest.
	other, _, _ := testKey(t)
	u, err := updater.New(updater.Config{Base: srv.URL, Keys: []ed25519.PublicKey{other}, Version: "v0.4.0", Exe: filepath.Join(site, "stable.json"), StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := u.Check(context.Background()); err == nil {
		t.Fatal("another key accepted")
	}
}

// The key never shows in what the commands print, even on errors.
func TestCommandsNeverPrintTheKey(t *testing.T) {
	pub, _, pemKey := testKey(t)
	env := func(k string) string {
		if k == KeyEnv {
			return pemKey
		}
		return ""
	}
	dist := fakeDist(t, "v0.4.0", release.EncodePublicKey(pub))
	site := filepath.Join(t.TempDir(), "site")
	var out, errOut bytes.Buffer
	steps := [][]string{
		{"pubkey"},
		{"stage", "-dist", dist, "-site", site, "-version", "v0.4.0", "-current", t.TempDir()},
		{"verify", "-site", site, "-pub", release.EncodePublicKey(pub), "-version", "v0.4.0", "-binaries"},
		{"stage", "-dist", dist, "-site", site, "-version", "v0.4.0"}, // fails: not empty
		{"verify", "-site", site, "-pub-file", "../../packaging/keys/release.pub"},
	}
	var errs []string
	for i, args := range steps {
		err := run(args, env, &out, &errOut)
		if (i < 3) != (err == nil) {
			t.Fatalf("%v: %v", args, err)
		}
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	all := out.String() + errOut.String() + strings.Join(errs, "\n")
	body := pemBody(pemKey)
	if strings.Contains(all, body) || strings.Contains(all, body[:16]) || strings.Contains(all, "PRIVATE KEY") {
		t.Fatalf("the private key shows in the output:\n%s", all)
	}
	if !strings.Contains(out.String(), "manifest stable.json v0.4.0") || !strings.Contains(out.String(), "ok releases/v0.4.0/koecode-linux-amd64") {
		t.Fatalf("output:\n%s", out.String())
	}
}

// A real koecode binary carries the key it trusts: the release key file's
// line (go:embed) in a release build, the -X test key in a test build. So
// the -binaries check works on what scripts/build.sh and publish.sh build.
func TestRealBinaryCarriesKey(t *testing.T) {
	if testing.Short() {
		t.Skip("builds koecode")
	}
	pub, _, _ := testKey(t)
	b64 := release.EncodePublicKey(pub)
	exe := filepath.Join(t.TempDir(), "koecode")
	cmd := exec.Command("go", "build", "-trimpath", "-tags", "koecode_testkey",
		"-ldflags", "-s -w -X main.version=v0.4.0 -X koecode.ai/engine/internal/updater.testKey="+b64,
		"-o", exe, "koecode.ai/engine/cmd/koecode")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(b64)) {
		t.Fatal("the test build does not carry its -X test key")
	}
	// The release key file is embedded as is: its key lines (or UNSET) are
	// in every build.
	keyFile, err := os.ReadFile("../../packaging/keys/release.pub")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range release.KeyFileLines(keyFile) {
		if !bytes.Contains(data, []byte(line)) {
			t.Fatalf("the build does not carry the key file's line %q", line)
		}
	}
}

// keygen makes a pair the other commands use, never inside a repository,
// never over an existing key, and prints only the public key.
func TestKeygen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "keys")
	var out, errOut bytes.Buffer
	if err := run([]string{"keygen", "-out", dir}, noEnv, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "release.key")
	private.Check(t, keyPath)
	pemKey, _ := os.ReadFile(keyPath)
	pubFile, _ := os.ReadFile(filepath.Join(dir, "release.pub"))
	if _, err := release.ParsePublicKey(string(pubFile)); err != nil {
		t.Fatalf("release.pub: %v", err)
	}
	if strings.Contains(out.String(), pemBody(string(pemKey))[:16]) || !strings.Contains(out.String(), strings.TrimSpace(string(pubFile))) {
		t.Fatalf("keygen printed:\n%s", out.String())
	}
	var pubOut bytes.Buffer
	if err := run([]string{"pubkey", "-key", keyPath}, noEnv, &pubOut, &errOut); err != nil || pubOut.String() != string(pubFile) {
		t.Fatalf("pubkey of the new key: %q, %v", pubOut.String(), err)
	}
	if err := run([]string{"keygen", "-out", dir}, noEnv, &out, &errOut); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Fatalf("second keygen: %v", err)
	}
	if err := run([]string{"keygen", "-out", "testdata-never"}, noEnv, &out, &errOut); err == nil || !strings.Contains(err.Error(), "git work tree") {
		t.Fatalf("keygen inside the repository: %v", err)
	}
}

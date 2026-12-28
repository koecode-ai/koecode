// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package keys_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/sys/windows/registry"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/release"
	"koecode.ai/engine/internal/testutil/testbin"
)

func TestMain(m *testing.M) { testbin.Main(m) }

// winSite serves the stable channel for install.ps1: the manifest, its
// signature and the binary of this machine's platform.
type winSite struct {
	mu    sync.Mutex
	files map[string][]byte
	srv   *httptest.Server
}

func newWinSite(t *testing.T) *winSite {
	t.Helper()
	s := &winSite{files: map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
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

// publish serves bin as version for both Windows platforms (the installer
// asks for the system's, and an x64 binary runs on ARM64 too), in a
// manifest signed with priv; sha, when not empty, is the SHA-256 the
// manifest says.
func (s *winSite) publish(t *testing.T, priv ed25519.PrivateKey, version string, bin []byte, sha string) {
	t.Helper()
	if sha == "" {
		sum := sha256.Sum256(bin)
		sha = hex.EncodeToString(sum[:])
	}
	name := "koecode-windows.exe"
	a := release.Artifact{URL: release.ReleaseDir(version) + name, Size: int64(len(bin)), SHA256: sha}
	m := release.Manifest{Schema: 1, Channel: "stable", Version: version, Platforms: map[string]release.Artifact{
		"windows-amd64": a, "windows-arm64": a,
	}}
	body, err := release.Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["/stable.json"] = body
	s.files["/stable.json.sig"] = release.Sign(priv, body)
	s.files["/"+release.ReleaseDir(version)+name] = bin
}

// psInstall is one run of install.ps1: a shell, a user's local data folder
// and a registry key standing in for HKCU\Environment.
type psInstall struct {
	shell   string
	appData string
	envKey  string // under HKCU
	site    *winSite
	pub     ed25519.PublicKey
}

func newPSInstall(t *testing.T, shell string, s *winSite, pub ed25519.PublicKey) *psInstall {
	t.Helper()
	var b [8]byte
	_, _ = rand.Read(b[:])
	in := &psInstall{shell: shell, appData: t.TempDir(), envKey: `Software\KoeCodeInstallTest\` + hex.EncodeToString(b[:]), site: s, pub: pub}
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, in.envKey)
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\KoeCodeInstallTest`)
	})
	return in
}

// run runs install.ps1 -NoService with the test site and key; as a
// script block (how it runs once downloaded) when block, else as a file.
func (in *psInstall) run(t *testing.T, block bool) (code int, out string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-NoService"}
	if block {
		cmd := "& ([scriptblock]::Create([IO.File]::ReadAllText('" + script + "'))) -NoService; exit $LASTEXITCODE"
		args = []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", cmd}
	}
	cmd := exec.Command(in.shell, args...)
	env := os.Environ()
	for _, kv := range []string{
		"LOCALAPPDATA=" + in.appData,
		"KOECODE_INSTALL_BASE=" + in.site.srv.URL,
		"KOECODE_INSTALL_PUBKEY=" + release.EncodePublicKey(in.pub),
		"KOECODE_INSTALL_ENV_KEY=" + in.envKey,
		"LANG=C",
	} {
		env = platform.ReplaceEnv(env, kv)
	}
	cmd.Env = env
	b, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		code = ee.ExitCode()
	default:
		t.Fatal(err)
	}
	out = string(b)
	if strings.Contains(out, "No OpenSSL able to verify Ed25519") {
		t.Skipf("no OpenSSL able to verify Ed25519 here (Git for Windows has one):\n%s", out)
	}
	return code, out
}

func (in *psInstall) binDir() string { return filepath.Join(in.appData, "KoeCode", "bin") }

// userPath is the Path value of the test's environment key, as it is
// written (not expanded); "" when there is none.
func (in *psInstall) userPath(t *testing.T) string {
	t.Helper()
	v, _ := in.userPathKind(t)
	return v
}

// userPathKind is userPath with its kind (registry.SZ, EXPAND_SZ).
func (in *psInstall) userPathKind(t *testing.T) (string, uint32) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, in.envKey, registry.QUERY_VALUE)
	if err != nil {
		return "", 0
	}
	defer k.Close()
	v, kind, err := k.GetStringValue("Path")
	if err != nil {
		return "", 0
	}
	return v, kind
}

// setUserPath writes the Path value of the test's environment key as an
// expandable string, as Windows writes the user's.
func (in *psInstall) setUserPath(t *testing.T, v string) {
	t.Helper()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, in.envKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetExpandStringValue("Path", v); err != nil {
		t.Fatal(err)
	}
}

// runInstalled starts the installed koecode.exe as a program that waits:
// `koecode mcp`, which serves its stdin until it closes, with a data folder
// of its own. It returns what stops it, and a channel closed when it
// exited.
func (in *psInstall) runInstalled(t *testing.T) (stop func(), exited <-chan struct{}) {
	t.Helper()
	cmd := exec.Command(filepath.Join(in.binDir(), "koecode.exe"), "mcp", "--data-dir", t.TempDir())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	stop = func() { _ = stdin.Close(); <-done }
	t.Cleanup(func() { _ = cmd.Process.Kill(); stop() })
	return stop, done
}

func (in *psInstall) binDirNames(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(in.binDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

// TestInstallPS1: install.ps1 installs the signed binary in
// %LOCALAPPDATA%\KoeCode\bin and adds the folder to the user's PATH once,
// keeping the value's kind (REG_EXPAND_SZ) and its %VARIABLES% as they
// were written; it installs again over the binary while it runs (as the
// service's does), run as a file and as a script block, with Windows
// PowerShell and PowerShell 7; it refuses a foreign key and a binary that
// is not the manifest's, installing nothing. It runs the same elevated,
// as a CI runner is.
func TestInstallPS1(t *testing.T) {
	bin, err := os.ReadFile(testbin.Build(t, "koecode-installps1", "koecode", "koecode.ai/engine/cmd/koecode"))
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	_, foreign, _ := ed25519.GenerateKey(nil)
	shells := []string{"powershell.exe"}
	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		shells = append(shells, p)
	}
	for _, shell := range shells {
		t.Run(strings.TrimSuffix(filepath.Base(shell), ".exe"), func(t *testing.T) {
			s := newWinSite(t)
			s.publish(t, priv, "v0.9.0", bin, "")
			in := newPSInstall(t, shell, s, pub)
			const tools = `%USERPROFILE%\koecode-test-tools`
			in.setUserPath(t, tools)
			code, out := in.run(t, false)
			if code != 0 || !strings.Contains(out, "Manifest signature: valid (Ed25519).") {
				t.Fatalf("install: code %d\n%s", code, out)
			}
			exe := filepath.Join(in.binDir(), "koecode.exe")
			if got, err := os.ReadFile(exe); err != nil || !bytes.Equal(got, bin) {
				t.Fatalf("installed binary differs (%v)", err)
			}
			wantPath := tools + ";" + in.binDir()
			if p, kind := in.userPathKind(t); p != wantPath || kind != registry.EXPAND_SZ {
				t.Errorf("Path = %q (kind %d), want %q, REG_EXPAND_SZ (%d)", p, kind, wantPath, registry.EXPAND_SZ)
			}

			// Again, a newer binary, over the one there while it runs (as
			// the service's), as a script block: it takes its place, the
			// running one goes on, the folder is not added twice, and the
			// one thing left beside it is the running binary's second name,
			// which the engine deletes at its next start.
			stop, exited := in.runInstalled(t)
			newer := append(slices.Clone(bin), "\n#koecode-installps1-newer"...)
			s.publish(t, priv, "v0.9.1", newer, "")
			code, out = in.run(t, true)
			select {
			case <-exited:
				t.Fatal("the installed koecode exited during the install: nothing ran during it")
			default:
			}
			if code != 0 {
				t.Fatalf("again: code %d\n%s", code, out)
			}
			if got, err := os.ReadFile(exe); err != nil || !bytes.Equal(got, newer) {
				t.Fatalf("the binary installed over the running one is not the newer one (%v)", err)
			}
			if p, kind := in.userPathKind(t); p != wantPath || kind != registry.EXPAND_SZ {
				t.Errorf("Path after a second install = %q (kind %d)", p, kind)
			}
			names := in.binDirNames(t)
			dirs, err := filepath.Glob(filepath.Join(in.binDir(), "koecode-conpty-*"))
			if err != nil || len(dirs) != 1 {
				t.Fatalf("ConPTY directories: %v (%v)", dirs, err)
			}
			for _, name := range []string{"conpty.dll", "OpenConsole.exe"} {
				if _, err := os.Stat(filepath.Join(dirs[0], name)); err != nil {
					t.Fatal(err)
				}
			}
			names = slices.DeleteFunc(names, func(name string) bool { return name == filepath.Base(dirs[0]) })
			slices.Sort(names)
			if len(names) > 2 || names[len(names)-1] != "koecode.exe" || len(names) == 2 && !strings.HasPrefix(names[0], ".koecode.exe.update-old-") {
				t.Errorf("bin folder holds %v, want koecode.exe and at most the running binary's second name", names)
			}
			stop()
			s.publish(t, priv, "v0.9.0", bin, "")

			// Refusals install nothing.
			for name, publish := range map[string]func(){
				"a foreign key": func() { s.publish(t, foreign, "v0.9.0", bin, "") },
				"another binary": func() {
					s.publish(t, priv, "v0.9.0", bin, strings.Repeat("0", 64))
				},
			} {
				publish()
				in := newPSInstall(t, shell, s, pub)
				if code, out := in.run(t, false); code != 1 || in.binDirNames(t) != nil || in.userPath(t) != "" {
					t.Errorf("%s: code %d, bin %v, Path %q\n%s", name, code, in.binDirNames(t), in.userPath(t), out)
				}
			}
		})
	}
}

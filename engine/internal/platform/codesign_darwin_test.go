// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin && cgo

package platform

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const hasAuditToken = true

// TestCodeSigningOfAppleBinary connects to a socket with /usr/bin/nc, signed
// by Apple, and checks its audit token against requirements: Apple's anchor
// matches, the KoeCode app's does not.
func TestCodeSigningOfAppleBinary(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	nc := exec.Command("/usr/bin/nc", "-U", path)
	stdin, err := nc.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := nc.Start(); err != nil {
		t.Skipf("nc: %v", err)
	}
	defer func() { stdin.Close(); _ = nc.Process.Kill(); _ = nc.Wait() }()

	if ul, ok := ln.(*net.UnixListener); ok {
		_ = ul.SetDeadline(time.Now().Add(5 * time.Second))
	}
	conn, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cred, err := PeerCredentials(conn)
	if err != nil {
		t.Fatal(err)
	}
	if cred.UID != os.Getuid() || cred.PID != nc.Process.Pid || cred.AuditToken == nil || cred.AuditToken.PID() != nc.Process.Pid {
		t.Fatalf("cred %+v, nc pid %d", cred, nc.Process.Pid)
	}
	if got := satisfiesRequirement(*cred.AuditToken, "anchor apple"); got != 1 {
		t.Errorf("nc against `anchor apple` = %d, want 1", got)
	}
	if got := satisfiesRequirement(*cred.AuditToken, MacAppRequirement); got != 0 {
		t.Errorf("nc against the app requirement = %d, want 0", got)
	}
	if CodeSigningRole(cred) != RoleCLI {
		t.Error("nc is not the Mac app")
	}
}

// probeSocketEnv names the socket TestSigningProbe connects to when this
// test binary runs as the client of TestCodeSigningOfTestHost.
const probeSocketEnv = "KOE_SIGNING_PROBE_SOCKET"

// TestSigningProbe is the client of TestCodeSigningOfTestHost: a copy of
// this test binary, signed ad hoc with another identifier, runs only this
// test, which connects to the socket and waits for the other side to close.
func TestSigningProbe(t *testing.T) {
	path := os.Getenv(probeSocketEnv)
	if path == "" {
		t.Skip("only as the client of TestCodeSigningOfTestHost")
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	_, _ = conn.Read(make([]byte, 1))
}

// TestCodeSigningOfTestHost signs copies of this test binary ad hoc with the
// identifiers of the Mac app's test host and others, and checks the role
// each gets: mac_app for the test host only with the koecode_testapp tag,
// cli without it, and cli for any other identifier, the app's own
// included (ad hoc is not the app's signature).
func TestCodeSigningOfTestHost(t *testing.T) {
	if os.Getenv(probeSocketEnv) != "" {
		t.Skip("running as the probe")
	}
	codesign, err := exec.LookPath("codesign")
	if err != nil {
		t.Skip("no codesign here")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	testHost := RoleCLI
	if TestAppBuild {
		testHost = RoleMacApp
	}
	cases := []struct {
		id   string
		want PeerRole
	}{
		{"ai.koecode.mac.testhost", testHost},
		{"ai.koecode.macos.testhost", testHost},
		{"ai.koecode.mac.testhost.other", RoleCLI},
		{"ai.koecode.mac", RoleCLI},
		{"ai.koecode.macos", RoleCLI},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			probe := filepath.Join(t.TempDir(), "probe")
			data, err := os.ReadFile(exe)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(probe, data, 0o700); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(codesign, "--force", "--sign", "-", "--identifier", tc.id, probe).CombinedOutput(); err != nil {
				t.Fatalf("codesign: %v: %s", err, out)
			}
			if got := probeRole(t, probe); got != tc.want {
				t.Errorf("ad hoc %s = %s, want %s (TestAppBuild %v)", tc.id, got, tc.want, TestAppBuild)
			}
		})
	}
}

// probeRole runs probe as a client of a new socket and returns the role its
// signature gives it.
func probeRole(t *testing.T, probe string) PeerRole {
	t.Helper()
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cmd := exec.Command(probe, "-test.run=^TestSigningProbe$")
	cmd.Env = append(os.Environ(), probeSocketEnv+"="+path)
	out := &strings.Builder{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if ul, ok := ln.(*net.UnixListener); ok {
		_ = ul.SetDeadline(time.Now().Add(30 * time.Second))
	}
	conn, err := ln.Accept()
	if err != nil {
		t.Fatalf("the probe did not connect: %v\n%s", err, out.String())
	}
	defer conn.Close()
	cred, err := PeerCredentials(conn)
	if err != nil {
		t.Fatal(err)
	}
	if cred.AuditToken == nil || cred.AuditToken.PID() != cmd.Process.Pid {
		t.Fatalf("cred %+v, probe pid %d", cred, cmd.Process.Pid)
	}
	return CodeSigningRole(cred)
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package testclient

import (
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
)

// LocalServer is an engine's server alone (no sessions) on a local socket:
// the test publishes what it wants. It is closed with the test.
func LocalServer(t *testing.T) (*server.Server, string) {
	t.Helper()
	return LocalServerWith(t, nil)
}

// LocalServerWith is LocalServer with its configuration changed by
// configure (when not nil) before the server is made: for example a
// SessionOf that takes every local client for a session's process.
func LocalServerWith(t *testing.T, configure func(*server.Config)) (*server.Server, string) {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := server.Config{Identity: id, Devices: devices, EngineName: "test-engine", EngineVersion: "0.0.0-test", Hostname: "test-host"}
	if configure != nil {
		configure(&cfg)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(testutil.SocketDir(t), "koecode.sock")
	l, err := srv.ListenUnix(sock)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return srv, sock
}

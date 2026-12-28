// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleRuntime(t *testing.T) {
	root := t.TempDir()
	// Poison both places a bare module name could resolve from.
	t.Chdir(root)
	t.Setenv("PATH", root)
	for _, name := range images {
		if err := os.WriteFile(filepath.Join(root, name), []byte("wrong"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	api, err := openConsoleAPI(root)
	if err != nil {
		t.Fatal(err)
	}
	release := func() {
		if err := api.close.Dll.Release(); err != nil {
			t.Fatal(err)
		}
		for _, f := range api.images {
			f.Close()
		}
	}
	defer func() {
		if api != nil {
			release()
		}
	}()
	if filepath.Dir(api.path) != root {
		t.Fatal(api.path)
	}
	if err := requestConsoleRemoval(root); err != nil {
		t.Fatal(err)
	}
	for _, name := range images {
		if _, err := os.Stat(filepath.Join(api.path, name)); err != nil {
			t.Fatal(err)
		}
	}
	dir := api.path
	release()
	api = nil
	FinishConsoleRemoval(root)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("uninstall after service exit: %v", err)
	}
	if err := installConsole(root, dir); err != nil {
		t.Fatal(err)
	}
	dll := filepath.Join(dir, images[0])
	if err := os.WriteFile(dll, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := openConsoleAPI(root); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("tampered DLL: %v", err)
	}
	if err := os.Remove(dll); err != nil {
		t.Fatal(err)
	}
	if _, err := openConsoleAPI(root); err == nil {
		t.Fatal("missing DLL accepted")
	}
	removeOldConsoles(root, "")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("retired runtime still present: %v", err)
	}
}

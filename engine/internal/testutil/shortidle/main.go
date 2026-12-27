// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command shortidle prepares a build in which Tailcat's server sets a client
// with no connection aside after 20 seconds instead of 15 minutes, for the
// tests of a client that comes back after that. It copies the pinned
// Tailcat to an empty folder with that one constant changed, and prints the
// path of a go.mod that uses the copy:
//
//	go build -modfile "$(go run ./internal/testutil/shortidle <dir>)" ./cmd/koecode
//
// Tailcat has no setting for that time. Only a build given this go.mod uses
// the copy, never a release. It fails when the pinned Tailcat no longer
// declares the time as expected. Run it from the engine's module.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	module   = "github.com/tailscale/tailcat"
	declared = "const clientIdleTimeout = 15 * time.Minute\n"
	short    = "const clientIdleTimeout = 20 * time.Second\n"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("shortidle: ")
	if len(os.Args) != 2 {
		log.Fatal("usage: shortidle <dir>")
	}
	modfile, err := prepare(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(modfile)
}

func prepare(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	original, err := goTool("list", "-m", "-f", "{{.Dir}}", module)
	if err != nil {
		return "", err
	}
	changed := filepath.Join(dir, "tailcat")
	if err := os.CopyFS(changed, os.DirFS(original)); err != nil {
		return "", err
	}
	source := filepath.Join(changed, "tailcat.go")
	b, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	if n := strings.Count(string(b), declared); n != 1 {
		return "", fmt.Errorf("%s has %q %d times, want once", module, strings.TrimSpace(declared), n)
	}
	// The module cache's files are read-only, and so are their copies.
	if err := os.Remove(source); err != nil {
		return "", err
	}
	if err := os.WriteFile(source, []byte(strings.Replace(string(b), declared, short, 1)), 0o600); err != nil {
		return "", err
	}

	root, err := goTool("env", "GOMOD")
	if err != nil {
		return "", err
	}
	modfile := filepath.Join(dir, "go.mod")
	for from, to := range map[string]string{
		root: modfile,
		filepath.Join(filepath.Dir(root), "go.sum"): filepath.Join(dir, "go.sum"),
	} {
		b, err := os.ReadFile(from)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			return "", err
		}
	}
	_, err = goTool("mod", "edit", "-replace", module+"="+changed, modfile)
	return modfile, err
}

func goTool(args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

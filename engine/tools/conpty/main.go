// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command conpty prepares the Microsoft-signed images embedded by the Windows engine.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	version = "1.25.261218001"
	digest  = "86e2d70f26646b6d717471d31d3c66651de9c2d96fd3e893a798e1682c9054ed"
	url     = "https://api.nuget.org/v3-flatcontainer/microsoft.windows.console.conpty/" + version + "/microsoft.windows.console.conpty." + version + ".nupkg"
	root    = "internal/platform/conpty"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(arches []string) error {
	if len(arches) == 0 {
		arches = []string{"amd64", "arm64"}
	}
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return fmt.Errorf("unexpected SHA-256 for %s", url)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, arch := range arches {
		if err := prepare(z, arch); err != nil {
			return err
		}
	}
	return nil
}

func prepare(z *zip.Reader, arch string) error {
	native := map[string]string{"amd64": "x64", "arm64": "arm64"}[arch]
	if native == "" {
		return fmt.Errorf("unsupported Windows architecture %s", arch)
	}
	dir := filepath.Join(root, arch)
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root, ".download-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var files []string
	for _, path := range []string{"runtimes/win-" + native + "/native/conpty.dll", "build/native/runtimes/" + native + "/OpenConsole.exe"} {
		data, err := readImage(z, path)
		if err != nil {
			return err
		}
		name := filepath.Base(path)
		if !strings.Contains(string(sums), fmt.Sprintf("%x  %s", sha256.Sum256(data), name)) {
			return fmt.Errorf("unexpected SHA-256 for %s", path)
		}
		file := filepath.Join(tmp, name)
		if err := os.WriteFile(file, data, 0600); err != nil {
			return err
		}
		files = append(files, file)
	}
	// Cross-builds pin the same signed bytes. Native builds also check
	// Authenticode against the Windows trust store before embedding.
	if runtime.GOOS == "windows" {
		args := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", "../scripts/windows-signing.ps1", "verify"}
		cmd := exec.Command("powershell.exe", append(args, files...)...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	for _, file := range files {
		if err := os.Rename(file, filepath.Join(dir, filepath.Base(file))); err != nil {
			return err
		}
	}
	return nil
}

func readImage(z *zip.Reader, path string) ([]byte, error) {
	f, err := z.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

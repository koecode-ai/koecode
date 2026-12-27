// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/platform"
)

// errNoNode is launch's error for an npm shim whose bin is JavaScript and
// no node.exe is on PATH: the CLI is installed (findProgram finds it), and
// what is missing is node, so it cannot run.
var errNoNode = errors.New("node is not on PATH")

// launch is the one rule of what the engine starts on Windows for a file
// found on PATH: its program and the arguments that go before the
// caller's.
//   - A program (.exe, .com) is started as it is.
//   - A .cmd is started only when it is npm's shim of a package's bin
//     (npm install -g writes one beside the global node_modules), by npm's
//     contract, not by reading the .cmd: the package that declares that
//     bin in its package.json says which file it is; a program is started
//     as it is, JavaScript with the user's node.exe. Never through cmd.exe,
//     which would parse the arguments again (prompts and JSON hold quotes,
//     % and ^).
//   - Anything else (a .bat, a .ps1, a .cmd of no package) is not started.
func launch(found string, env []string) (program string, prefix []string, err error) {
	switch strings.ToLower(filepath.Ext(found)) {
	case ".exe", ".com":
		return found, nil, nil
	case ".cmd":
		bin, err := npmBin(found)
		if err != nil {
			return "", nil, err
		}
		switch strings.ToLower(filepath.Ext(bin)) {
		case ".exe", ".com":
			return bin, nil, nil
		case ".js", ".cjs", ".mjs", "":
			node := lookIn("node.exe", platform.EnvValue(env, "PATH"), "")
			if node == "" {
				return "", nil, fmt.Errorf("%s runs %s with node: %w: %w", found, bin, errNoNode, ErrNotProgram)
			}
			return node, []string{bin}, nil
		}
		return "", nil, fmt.Errorf("%s: its package's bin %s: %w", found, bin, ErrNotProgram)
	}
	return "", nil, fmt.Errorf("%s: %w", found, ErrNotProgram)
}

// npmBin is the file the npm shim shim stands for: the bin named as the
// shim (codex.cmd: codex) of a package in node_modules beside it, by its
// package.json.
func npmBin(shim string) (string, error) {
	name := strings.TrimSuffix(filepath.Base(shim), filepath.Ext(shim))
	modules := filepath.Join(filepath.Dir(shim), "node_modules")
	entries, err := os.ReadDir(modules)
	if err != nil {
		return "", fmt.Errorf("%s has no node_modules beside it: %w", shim, ErrNotProgram)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(modules, e.Name())
		if !strings.HasPrefix(e.Name(), "@") {
			if bin := packageBin(dir, name); bin != "" {
				return bin, nil
			}
			continue
		}
		scoped, _ := os.ReadDir(dir)
		for _, s := range scoped {
			if s.IsDir() {
				if bin := packageBin(filepath.Join(dir, s.Name()), name); bin != "" {
					return bin, nil
				}
			}
		}
	}
	return "", fmt.Errorf("%s: no package in %s declares the bin %s: %w", shim, modules, name, ErrNotProgram)
}

// packageBin is the file of the package in dir whose bin is name, "" when
// it declares none. npm's bin is a map of names to files, or one file,
// named as the package (its name without its scope).
func packageBin(dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return ""
	}
	var pkg struct {
		Name string          `json:"name"`
		Bin  json.RawMessage `json:"bin"`
	}
	if json.Unmarshal(data, &pkg) != nil || len(pkg.Bin) == 0 {
		return ""
	}
	var file string
	if json.Unmarshal(pkg.Bin, &file) == nil {
		if strings.EqualFold(pkg.Name[strings.LastIndexByte(pkg.Name, '/')+1:], name) {
			return binPath(dir, file)
		}
		return ""
	}
	var files map[string]string
	if json.Unmarshal(pkg.Bin, &files) != nil {
		return ""
	}
	for k, f := range files {
		if strings.EqualFold(k, name) {
			return binPath(dir, f)
		}
	}
	return ""
}

// binPath is a package's bin file, relative to its folder, as a path in
// it; "" for one that leads out of it.
func binPath(dir, file string) string {
	rel := filepath.Clean(filepath.FromSlash(file))
	if !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.Join(dir, rel)
}

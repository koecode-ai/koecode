// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/metrics"
	"strings"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/wire/koewire"
)

// residentBytes is the engine's resident memory as the system counts it,
// or, where it cannot be read, the memory the Go runtime has mapped.
func residentBytes() int64 {
	if n, ok := platform.ResidentBytes(); ok {
		return n
	}
	return goMemoryBytes()
}

// goMemoryBytes is the memory the Go runtime has mapped, the engine's
// resident size but for what cgo allocates.
func goMemoryBytes() int64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return int64(s[0].Value.Uint64()) //nolint:gosec // bytes of memory, far below 2^63
}

// openFDs counts the engine's open descriptors (-1 when it cannot).
func openFDs() int64 {
	if n, ok := platform.OpenFDs(); ok {
		return n
	}
	return -1
}

// expandPath expands a leading ~ (platform.ExpandHome) and cleans the
// path.
func expandPath(p string) (string, error) {
	p = platform.ExpandHome(strings.TrimSpace(p))
	if p == "" {
		return "", errors.New("empty path")
	}
	return filepath.Clean(p), nil
}

// sessionCwd is the session's working directory: cwd (absolute, or
// relative to the project's root), or the root; it must be an existing
// directory.
func sessionCwd(proj *koewire.Project, cwd *string) (string, error) {
	root := ""
	if proj.RootDirectory != nil {
		root = *proj.RootDirectory
	}
	dir := root
	if cwd != nil && strings.TrimSpace(*cwd) != "" {
		p, err := expandPath(*cwd)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(p) {
			if root == "" {
				return "", errors.New("relative path in a project without a folder")
			}
			p = filepath.Join(root, p)
		}
		dir = p
	}
	if dir == "" {
		return "", errors.New("the project has no folder")
	}
	fi, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return dir, nil
}

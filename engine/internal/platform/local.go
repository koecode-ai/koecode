// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// ErrLocalInUse is returned by ListenLocal when another process answers on
// the local socket's path: another engine is running there.
var ErrLocalInUse = errors.New("platform: another engine is running on the socket")

// The local socket is a Unix socket on macOS and Linux and a named pipe on
// Windows. Its address is decided in one place,
// LocalAddress: a path on Unix, a pipe's name on Windows.

// pipePrefix is the folder of Windows' named pipes.
const pipePrefix = `\\.\pipe\`

// IsPipeName reports whether name is a Windows named pipe's
// (\\.\pipe\…), as --socket may give one.
func IsPipeName(name string) bool {
	return len(name) > len(pipePrefix) && strings.EqualFold(name[:len(pipePrefix)], pipePrefix)
}

// PipeName is the named pipe the engine whose socket would be at path
// listens on, on Windows: koecode- and the first 16 hex digits of the
// SHA-256 of the path, its separators made one (pipeSeparators) and its
// ASCII letters in lower case (Windows' paths ignore case). An engine and
// its clients derive the same name from the same data folder, as they
// derive the same socket path on Unix. It is plain text work, the same on
// every system and in the desktop app (assets/engine-paths). No other
// letter is lowered: Unicode's case tables change with each language's
// release, and a folder that exists already comes in the case the disk
// gives it (its final path, LocalAddress).
func PipeName(path string) string {
	sum := sha256.Sum256([]byte(asciiLower(pipeSeparators(path))))
	return pipePrefix + "koecode-" + hex.EncodeToString(sum[:8])
}

// asciiLower is s with A-Z as a-z and every other byte as it is.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// pipeSeparators is a Windows path with its separators as Windows takes
// them, whatever system reads it: each / a \, a run of them one (but the
// two that start a network path), and none at the end but a root's (C:\,
// \). Folders named . or .. are left: LocalAddress gives an absolute
// path, which has none.
func pipeSeparators(path string) string {
	out := make([]byte, 0, len(path))
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == '/' {
			c = '\\'
		}
		if c == '\\' && len(out) > 1 && out[len(out)-1] == '\\' {
			continue
		}
		out = append(out, c)
	}
	for len(out) > 1 && out[len(out)-1] == '\\' && !(len(out) == 3 && out[1] == ':') && string(out) != `\\` {
		out = out[:len(out)-1]
	}
	return string(out)
}

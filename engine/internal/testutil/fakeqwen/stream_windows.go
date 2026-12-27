// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"io/fs"
	"os"
)

// openStream opens the dual output as Qwen Code 0.29.9 does on Windows:
// write only, which on a pipe's name (the engine's, Windows having no
// FIFO) connects to it, and a new file when nothing is there.
func openStream(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	}
	return f, err
}

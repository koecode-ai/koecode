// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"io/fs"
	"os"
)

// FreePath is the first path of name(0), name(1)… where there is nothing,
// not even a dangling link. A path that cannot be looked at is an error,
// not a taken one: the next ones would most likely fail alike, for ever.
func FreePath(name func(n int) string) (string, error) {
	for n := 0; ; n++ {
		path := name(n)
		switch _, err := os.Lstat(path); {
		case errors.Is(err, fs.ErrNotExist):
			return path, nil
		case err != nil:
			return "", err
		}
	}
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"koecode.ai/engine/internal/platform"
)

// ErrDamaged is Read's error for a file that was read and does not parse.
// With any other the file may be whole: nothing should replace it.
var ErrDamaged = errors.New("damaged file")

// Read decodes the JSON file at path once, without a store: nil when the
// file does not exist. A file that does not parse is ErrDamaged; what to do
// with it is the caller's choice.
func Read[T any](path string) (*T, error) {
	v, _, err := load[T](path)
	return v, err
}

// load is Read that also returns what a damaged file holds (nil when it is
// not damaged).
func load[T any](path string) (v *T, damaged []byte, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	v = new(T)
	if err := json.Unmarshal(data, v); err != nil {
		return nil, data, fmt.Errorf("%w: %w", ErrDamaged, err)
	}
	return v, nil, nil
}

// Change is Update for a file without a store: fn gets the value in path,
// the zero one when the file is missing or damaged, and the result, which
// Change returns, is saved. aside is the copy kept of a damaged file. One
// that cannot be read is an error and stays as it is.
func Change[T any](path string, fn func(*T) error) (v T, aside string, err error) {
	var zero T
	read, damaged, err := load[T](path)
	if damaged == nil && err != nil {
		return zero, "", err
	}
	if read != nil {
		v = *read
	}
	if err := fn(&v); err != nil {
		return zero, "", err
	}
	if err := platform.EnsureDir(filepath.Dir(path)); err != nil {
		return zero, "", err
	}
	if aside, err = replace(path, v, damaged, time.Now()); err != nil {
		return zero, "", err
	}
	return v, aside, nil
}

// Write writes v to path as indented JSON with a trailing newline,
// atomically (0600), creating its directory (0700) when missing.
func Write(path string, v any) error {
	if err := platform.EnsureDir(filepath.Dir(path)); err != nil {
		return err
	}
	_, err := replace(path, v, nil, time.Time{})
	return err
}

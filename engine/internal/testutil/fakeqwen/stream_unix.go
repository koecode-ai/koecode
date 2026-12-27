// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package main

import (
	"os"
	"syscall"
)

// openStream opens the dual output as Qwen Code 0.29.9 does, write only
// and without blocking (a FIFO with no reader is refused, ENXIO), then
// writes to it blocking (Fd), so no line is lost when the reader lags.
func openStream(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.SetNonblock(int(f.Fd()), false); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

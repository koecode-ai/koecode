// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package platform

import (
	"errors"
	"io"
)

// RunConsoleProbe is Windows' (consoleprobe_windows.go): a terminal's
// termios tells the same on Unix.
func RunConsoleProbe(int, io.Reader, io.Writer) error { return errors.ErrUnsupported }

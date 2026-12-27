// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "golang.org/x/sys/windows"

// MakeRaw puts the console input at fd (a handle) in raw mode, as cfmakeraw
// does a terminal on Unix: no echo, no line editing, Ctrl+C read as a key
// and not sent as a signal, and the keys that are not characters read as
// the terminal sequences they are. It returns the function that puts back
// the mode it had. An fd that is not a console fails.
func MakeRaw(fd int) (restore func() error, err error) {
	h := windows.Handle(fd)
	var old uint32
	if err := windows.GetConsoleMode(h, &old); err != nil {
		return nil, err
	}
	raw := old&^(windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT|windows.ENABLE_PROCESSED_INPUT) | windows.ENABLE_VIRTUAL_TERMINAL_INPUT
	if err := windows.SetConsoleMode(h, raw); err != nil {
		return nil, err
	}
	return func() error { return windows.SetConsoleMode(h, old) }, nil
}

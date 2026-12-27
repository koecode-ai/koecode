// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package platform

import "golang.org/x/sys/unix"

// IsTerminal reports whether fd is a terminal.
func IsTerminal(fd int) bool {
	_, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	return err == nil
}

// TerminalSize is the size of the terminal at fd in columns and rows.
func TerminalSize(fd int) (cols, rows uint16, err error) {
	ws, err := unix.IoctlGetWinsize(fd, unix.TIOCGWINSZ)
	if err != nil {
		return 0, 0, err
	}
	return ws.Col, ws.Row, nil
}

// TerminalCanonical reports whether the terminal at fd is in canonical
// (line) mode (ICANON). On a PTY's master it reports the slave's mode, on
// macOS and Linux.
func TerminalCanonical(fd int) (bool, error) {
	t, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return false, err
	}
	return t.Lflag&unix.ICANON != 0, nil
}

// MakeRaw puts the terminal at fd in raw mode (cfmakeraw: no echo, no line
// editing, no signals from keys, no output processing) and returns the
// function that puts back the mode it had.
func MakeRaw(fd int) (restore func() error, err error) {
	old, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return nil, err
	}
	raw := *old
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cflag &^= unix.CSIZE | unix.PARENB
	raw.Cflag |= unix.CS8
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &raw); err != nil {
		return nil, err
	}
	saved := *old
	return func() error { return unix.IoctlSetTermios(fd, ioctlSetTermios, &saved) }, nil
}

// CopyKey polls for c without a reader left on stdin after restoration.
// Keep output processing and signal keys (in particular Ctrl+C) intact.
func CopyKey(in, out int) (poll func() bool, restore func() error) {
	if !IsTerminal(out) {
		return nil, nil
	}
	old, err := unix.IoctlGetTermios(in, ioctlGetTermios)
	if err != nil {
		return nil, nil
	}
	mode := *old
	mode.Lflag &^= unix.ICANON | unix.ECHO | unix.ECHONL
	mode.Cc[unix.VMIN], mode.Cc[unix.VTIME] = 0, 0
	if unix.IoctlSetTermios(in, ioctlSetTermios, &mode) != nil {
		return nil, nil
	}
	return func() bool {
		var keys [64]byte
		n, _ := unix.Read(in, keys[:])
		for i := 0; i < n; i++ {
			if keys[i] == 'c' {
				return true
			}
		}
		return false
	}, func() error { return unix.IoctlSetTermios(in, ioctlSetTermios, old) }
}

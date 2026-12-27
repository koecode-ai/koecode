// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// LocalAddress is the local socket's address: flag (--socket) made
// absolute, else def, the default path in the state folder. A path too
// long for a Unix socket (a long --data-dir) fails here with an error
// that says so.
func LocalAddress(flag, def string) (string, error) {
	path := def
	if flag != "" {
		var err error
		if path, err = filepath.Abs(flag); err != nil {
			return "", err
		}
	}
	if err := CheckSocketPath(path); err != nil {
		return "", err
	}
	return path, nil
}

// ListenLocal prepares the local socket at path and listens on it: its
// directory is created with mode 0700 when it does not exist (an
// existing one keeps its mode), a stale socket left by an engine that died
// is removed (staleRemoved), and the socket gets mode 0600. The socket is
// removed when the listener closes. When another process answers on path
// it fails with an error that wraps ErrLocalInUse.
func ListenLocal(path string) (l net.Listener, staleRemoved bool, err error) {
	if err := CheckSocketPath(path); err != nil {
		return nil, false, err
	}
	if err := prepareSocketDir(filepath.Dir(path)); err != nil {
		return nil, false, err
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, false, fmt.Errorf("%s already exists and is not a socket", path)
		}
		if LocalAnswers(path, time.Second) {
			return nil, false, fmt.Errorf("another engine is already running on %s: %w", path, ErrLocalInUse)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, false, err
		}
		staleRemoved = true
	} else if !os.IsNotExist(err) {
		return nil, false, err
	}
	ul, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, false, err
	}
	ul.SetUnlinkOnClose(true)
	if err := Secure(path); err != nil {
		ul.Close()
		return nil, false, err
	}
	return ul, staleRemoved, nil
}

// DialLocal connects to the local socket at path.
func DialLocal(ctx context.Context, path string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", path)
}

// LocalAnswers reports whether something (an engine) answers on the local
// socket at path within timeout.
func LocalAnswers(path string, timeout time.Duration) bool {
	c, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// SameUser reports whether the peer runs as the user this process runs as.
func (c PeerCred) SameUser() bool { return c.UID == os.Getuid() }

// prepareSocketDir makes sure the socket's directory exists. One it creates
// gets mode 0700. One that exists is left as it is (it may be the user's
// home, with --socket ~/koe.sock), unless anyone may write to it without
// the sticky bit: anyone could then replace the socket, and it is refused.
func prepareSocketDir(dir string) error {
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(dir, DirMode); err != nil {
			return fmt.Errorf("cannot prepare the socket directory %s: %v", dir, err)
		}
		// MkdirAll's mode passes through the umask.
		if err := Secure(dir); err != nil {
			return fmt.Errorf("cannot prepare the socket directory %s: %v", dir, err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("cannot prepare the socket directory %s: %v", dir, err)
	case !fi.IsDir():
		return fmt.Errorf("cannot prepare the socket directory %s: %v", dir, syscall.ENOTDIR)
	case fi.Mode().Perm()&0o002 != 0 && fi.Mode()&fs.ModeSticky == 0:
		return fmt.Errorf("other users can write to the socket directory %s: use one that only you can write to", dir)
	}
	return nil
}

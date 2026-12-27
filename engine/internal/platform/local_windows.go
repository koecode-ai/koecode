// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// LocalAddress is the local socket's address on Windows, a named pipe's
// name: flag (--socket) when given, else def, the default path in the
// state folder, as pipeOf turns it into a pipe. A pipe's name has no
// length limit to check.
func LocalAddress(flag, def string) (string, error) {
	if flag != "" {
		return pipeOf(flag)
	}
	return pipeOf(def)
}

// pipeOf is the named pipe of a local address: itself when it is one, else
// the pipe of the path, PipeName, with its folder as the system names it
// (finalDir), so that a short 8.3 name, a junction or a link to the same
// folder give the same pipe, as on Unix they reach the same socket. The
// listener and its clients take either, so a socket's path means the same
// engine on every system.
func pipeOf(addr string) (string, error) {
	if IsPipeName(addr) {
		return addr, nil
	}
	path, err := filepath.Abs(addr)
	if err != nil {
		return "", err
	}
	dir, err := finalDir(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return PipeName(filepath.Join(dir, filepath.Base(path))), nil
}

// GetFinalPathNameByHandle's flags, which x/sys does not declare: the
// normalized name, with its drive letter.
const (
	fileNameNormalized = 0x0
	volumeNameDOS      = 0x0
)

// finalDir is the folder dir as the system names it, its final path
// (GetFinalPathNameByHandle: long names, links and junctions followed),
// without the \\?\ prefix. A folder that does not exist yet has no
// final path: it is dir as given.
func finalDir(dir string) (string, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
		return dir, nil
	}
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), fileNameNormalized|volumeNameDOS)
	if err != nil {
		return "", err
	}
	final := windows.UTF16ToString(buf[:n])
	if rest, ok := strings.CutPrefix(final, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(final, `\\?\`), nil
}

// ListenLocal listens on the local address's pipe (pipeOf). The pipe is
// created as its first instance (FILE_FLAG_FIRST_PIPE_INSTANCE): when it
// exists, another engine has it, and the error wraps ErrLocalInUse. Its
// DACL gives access to the engine's user only, and it refuses clients of
// other machines. There is never a stale pipe to remove: it goes with the
// process that made it.
func ListenLocal(addr string) (net.Listener, bool, error) {
	name, err := pipeOf(addr)
	if err != nil {
		return nil, false, err
	}
	l, err := listenPipe(name)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
		return nil, false, fmt.Errorf("another engine is already running on %s: %w", name, ErrLocalInUse)
	}
	if err != nil {
		return nil, false, err
	}
	return l, false, nil
}

// ListenOne listens on the pipe of addr (pipeOf) as ListenLocal does, for
// one client whose writes are read to their end: Accept takes the first
// client, even one that wrote and closed its end before it, and then no
// other. An agent's stream is read this way.
func ListenOne(addr string) (net.Listener, error) {
	l, _, err := ListenLocal(addr)
	if err != nil {
		return nil, err
	}
	l.(*pipeListener).one = true
	return l, nil
}

// DialLocal connects to the local address's pipe (pipeOf).
func DialLocal(ctx context.Context, addr string) (net.Conn, error) {
	name, err := pipeOf(addr)
	if err != nil {
		return nil, err
	}
	return dialPipe(ctx, name)
}

// LocalAnswers reports whether something (an engine) answers on the local
// address's pipe within timeout.
func LocalAnswers(addr string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c, err := DialLocal(ctx, addr)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// SameUser reports whether the peer runs as the user this process runs as:
// the same SID.
func (c PeerCred) SameUser() bool {
	sid, err := userSID()
	return err == nil && c.SID != "" && c.SID == sid.String()
}

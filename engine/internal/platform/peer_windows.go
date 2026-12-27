// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"net"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PeerCredentials reads who is at the other end of a local pipe
// connection.
//
// On the engine's end, the client's user and integrity level are those of
// the token it opened the pipe with, read from the connection itself
// (pipeClientToken), as the uid of a Unix socket is; its pid
// (GetNamedPipeClientProcessId) is the process that opened the pipe, fixed
// then, and its process gives Proc. A client that runs above this
// process's integrity level (an elevated program of the user, for an
// engine that is not) cannot be opened, as Windows protects a process from
// those below it: it is Elevated, without Proc. Any other client whose
// process cannot be opened is an error.
//
// On a client's end, the server cannot be read from the connection (only a
// server can impersonate its client): its pid
// (GetNamedPipeServerProcessId) is opened, and its token gives its user
// and its integrity level.
//
// Either way, a peer whose process is gone already gives ErrPeerGone.
func PeerCredentials(c net.Conn) (PeerCred, error) {
	pc, ok := c.(*pipeConn)
	if !ok {
		return PeerCred{}, ErrNotUnix
	}
	// Through SyscallConn: Fd would take the handle off Go's completion
	// port, and its reads would no longer keep deadlines.
	raw, err := pc.SyscallConn()
	if err != nil {
		return PeerCred{}, err
	}
	var pid uint32
	var pidErr error
	if err := raw.Control(func(fd uintptr) {
		if pc.server {
			pidErr = windows.GetNamedPipeClientProcessId(windows.Handle(fd), &pid)
		} else {
			pidErr = windows.GetNamedPipeServerProcessId(windows.Handle(fd), &pid)
		}
	}); err != nil {
		return PeerCred{}, err
	}
	if pidErr != nil {
		return PeerCred{}, pidErr
	}
	cred := PeerCred{PID: int(pid)}
	if !pc.server {
		sid, info, integrity, err := peerProcess(pid)
		if errors.Is(err, ErrNoProcess) {
			return cred, ErrPeerGone
		}
		if err != nil {
			return cred, err
		}
		cred.SID, cred.Proc, cred.Integrity = sid, &info, integrity
		return cred, nil
	}
	info, procErr := ProcessInfo(int(pid))
	if errors.Is(procErr, ErrNoProcess) {
		return cred, ErrPeerGone
	}
	var sid string
	var integrity uint32
	var tokErr error
	if err := raw.Control(func(fd uintptr) {
		sid, integrity, tokErr = pipeClientToken(windows.Handle(fd))
	}); err != nil {
		return cred, err
	}
	if tokErr != nil {
		return cred, tokErr
	}
	cred.SID, cred.Integrity = sid, integrity
	switch {
	case procErr == nil:
		cred.Proc = &info
	case errors.Is(procErr, ErrProcessDenied) && integrity > ownIntegrity():
		cred.Elevated = true
	default:
		return cred, procErr
	}
	return cred, nil
}

// pipeClientToken reads the user and the integrity level of the token the
// client of pipe h opened it with: a goroutine of its own impersonates the
// client, at the level the client allows (identification, for the
// engine's clients: SECURITY_IDENTIFICATION), opens its thread's token and
// reverts. Windows keeps that token from the moment the client opened the
// pipe, before it writes anything (measured on Windows 11). If the
// thread cannot revert, the goroutine ends still locked to it, and Go
// ends the thread: no other code runs as the client.
func pipeClientToken(h windows.Handle) (sid string, integrity uint32, err error) {
	type result struct {
		sid       string
		integrity uint32
		err       error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		var r result
		defer func() { done <- r }()
		if ok, _, e := procImpersonateNamedPipeClient.Call(uintptr(h)); ok == 0 {
			r.err = e
			runtime.UnlockOSThread()
			return
		}
		var tok windows.Token
		// As self: the access check is the engine's own, not the token's,
		// which at identification level opens nothing.
		r.err = windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &tok)
		if err := windows.RevertToSelf(); err != nil {
			if r.err == nil {
				tok.Close()
			}
			r = result{err: err}
			return // still locked: Go ends the thread
		}
		runtime.UnlockOSThread()
		if r.err != nil {
			return
		}
		defer tok.Close()
		u, err := tok.GetTokenUser()
		if err != nil {
			r.err = err
			return
		}
		if r.integrity, r.err = tokenIntegrity(tok); r.err != nil {
			return
		}
		r.sid = u.User.Sid.String()
	}()
	r := <-done
	return r.sid, r.integrity, r.err
}

// ownIntegrity is this process's integrity level; the highest there is
// if it cannot be read, so that no client is taken for one above it.
var ownIntegrity = sync.OnceValue(func() uint32 {
	level, err := tokenIntegrity(windows.GetCurrentProcessToken())
	if err != nil {
		return ^uint32(0)
	}
	return level
})

// peerProcess reads, on one handle of process pid, the SID of the user it
// runs as, its ProcInfo and its integrity level: the one place the engine
// learns who is at the other end of the pipe.
func peerProcess(pid uint32) (sid string, info ProcInfo, integrity uint32, err error) {
	p, err := openProcess(pid, windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE)
	if err != nil {
		return "", ProcInfo{}, 0, err
	}
	defer windows.CloseHandle(p)
	if info, err = procInfoOf(p); err != nil {
		return "", ProcInfo{}, 0, err
	}
	var tok windows.Token
	if err := windows.OpenProcessToken(p, windows.TOKEN_QUERY, &tok); err != nil {
		return "", ProcInfo{}, 0, err
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", ProcInfo{}, 0, err
	}
	if integrity, err = tokenIntegrity(tok); err != nil {
		return "", ProcInfo{}, 0, err
	}
	return u.User.Sid.String(), info, integrity, nil
}

// procImpersonateNamedPipeClient is what x/sys does not declare.
var procImpersonateNamedPipeClient = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")

// mandatoryMediumRID is SECURITY_MANDATORY_MEDIUM_RID, the integrity level
// of a program the user runs.
const mandatoryMediumRID = 0x2000

// tokenIntegrity is the RID of tok's mandatory label (TokenIntegrityLevel).
func tokenIntegrity(tok windows.Token) (uint32, error) {
	var n uint32
	_ = windows.GetTokenInformation(tok, windows.TokenIntegrityLevel, nil, 0, &n)
	if n == 0 {
		return 0, windows.ERROR_INSUFFICIENT_BUFFER
	}
	buf := make([]byte, n)
	if err := windows.GetTokenInformation(tok, windows.TokenIntegrityLevel, &buf[0], n, &n); err != nil {
		return 0, err
	}
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0]))
	sid := label.Label.Sid
	if sid.SubAuthorityCount() == 0 {
		return 0, errors.New("platform: a mandatory label without a RID")
	}
	return sid.SubAuthority(uint32(sid.SubAuthorityCount()) - 1), nil
}

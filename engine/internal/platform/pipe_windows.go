// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The local named pipe: byte mode, one instance per client, overlapped.
// Each connected instance becomes an *os.File, which Go reads and writes
// through its I/O completion port, with deadlines; the listener only
// waits for clients.

// pipeBuffer is each direction's buffer of an instance.
const pipeBuffer = 64 << 10

// pipeAddr is a named pipe's net.Addr.
type pipeAddr string

func (pipeAddr) Network() string  { return "pipe" }
func (a pipeAddr) String() string { return string(a) }

// pipeConn is one end of a connected instance.
type pipeConn struct {
	*os.File
	name string
	// server is the engine's end; the other is a client's.
	server bool
}

func (c *pipeConn) LocalAddr() net.Addr  { return pipeAddr(c.name) }
func (c *pipeConn) RemoteAddr() net.Addr { return pipeAddr(c.name) }

// Read and Write fail as a socket's do, with a *net.OpError: one past a
// deadline is a net.Error whose Timeout is true. An *os.File's is a
// *fs.PathError, which is no net.Error, and the HTTP server takes it for
// the client gone: it ended the request's context when it stopped its
// own read with a deadline (a hijacked connection, a WebSocket).
func (c *pipeConn) Read(b []byte) (int, error) {
	n, err := c.File.Read(b)
	return n, c.opError("read", err)
}

func (c *pipeConn) Write(b []byte) (int, error) {
	n, err := c.File.Write(b)
	return n, c.opError("write", err)
}

func (c *pipeConn) opError(op string, err error) error {
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		return err // nil, io.EOF
	}
	return &net.OpError{Op: op, Net: "pipe", Source: c.LocalAddr(), Addr: c.RemoteAddr(), Err: pe.Err}
}

// pipeListener accepts clients on a named pipe. One instance always waits
// for the next client, so a client finds the pipe while the engine
// listens.
type pipeListener struct {
	name string
	sa   *windows.SecurityAttributes
	// one: the pipe takes one client, whose writes are read to their end
	// (ListenOne).
	one bool
	// closing is set by Close: an Accept that waits returns.
	closing windows.Handle

	acceptMu  sync.Mutex // one Accept at a time; Close waits for it
	closeOnce sync.Once

	mu     sync.Mutex
	next   windows.Handle // the instance waiting for a client
	closed bool
}

// listenPipe creates name's first instance, private to the engine's user:
// a protected DACL with full access for that user only, and its owner.
func listenPipe(name string) (*pipeListener, error) {
	sid, err := userSID()
	if err != nil {
		return nil, err
	}
	sd, err := windows.SecurityDescriptorFromString("O:" + sid.String() + "D:P(A;;GA;;;" + sid.String() + ")")
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	h, err := createPipeInstance(name, sa, true)
	if err != nil {
		return nil, err
	}
	closing, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return &pipeListener{name: name, sa: sa, closing: closing, next: h}, nil
}

// createPipeInstance creates an instance of name; first fails when the
// pipe already exists, whoever made it.
func createPipeInstance(name string, sa *windows.SecurityAttributes, first bool) (windows.Handle, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	flags := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
	if first {
		flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
	}
	mode := uint32(windows.PIPE_TYPE_BYTE | windows.PIPE_READMODE_BYTE | windows.PIPE_WAIT | windows.PIPE_REJECT_REMOTE_CLIENTS)
	return windows.CreateNamedPipe(n, flags, mode, windows.PIPE_UNLIMITED_INSTANCES, pipeBuffer, pipeBuffer, 0, sa)
}

func (l *pipeListener) Accept() (net.Conn, error) {
	l.acceptMu.Lock()
	defer l.acceptMu.Unlock()
	l.mu.Lock()
	h, closed := l.next, l.closed
	l.mu.Unlock()
	if closed {
		return nil, net.ErrClosed
	}
	if err := l.connect(h); err != nil {
		return nil, err
	}
	// The next instance waits before this one is handed out; with one,
	// none does.
	var next windows.Handle
	var err error
	if !l.one {
		next, err = createPipeInstance(l.name, l.sa, false)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		if err == nil && next != 0 {
			windows.CloseHandle(next)
		}
		windows.CloseHandle(h)
		return nil, net.ErrClosed
	}
	if err != nil || l.one {
		// Nothing listens now: this client is served and the listener
		// ends, by design with one, else as a socket's would on a failed
		// accept.
		l.closed, l.next = true, 0
	} else {
		l.next = next
	}
	return &pipeConn{File: os.NewFile(uintptr(h), l.name), name: l.name, server: true}, nil
}

// connect waits until a client opens instance h, or until Close. A client
// that came and went before the wait leaves the instance to disconnect and
// wait again; with one, it is the client, and what it wrote is read.
func (l *pipeListener) connect(h windows.Handle) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	for {
		ov := windows.Overlapped{HEvent: ev}
		err := windows.ConnectNamedPipe(h, &ov)
		if errors.Is(err, windows.ERROR_IO_PENDING) {
			r, werr := windows.WaitForMultipleObjects([]windows.Handle{ev, l.closing}, false, windows.INFINITE)
			if werr != nil {
				return werr
			}
			if r == windows.WAIT_OBJECT_0+1 {
				_ = windows.CancelIoEx(h, &ov)
				var n uint32
				_ = windows.GetOverlappedResult(h, &ov, &n, true)
				return net.ErrClosed
			}
			var n uint32
			err = windows.GetOverlappedResult(h, &ov, &n, false)
		}
		switch {
		case err == nil, errors.Is(err, windows.ERROR_PIPE_CONNECTED):
			return nil
		case errors.Is(err, windows.ERROR_NO_DATA) && l.one:
			return nil
		case errors.Is(err, windows.ERROR_NO_DATA):
			if err := windows.DisconnectNamedPipe(h); err != nil {
				return err
			}
			_ = windows.ResetEvent(ev)
		default:
			return err
		}
	}
}

// Close stops listening: a waiting Accept returns net.ErrClosed, and the
// waiting instance goes. The connections it accepted stay open.
func (l *pipeListener) Close() error {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		l.closed = true
		l.mu.Unlock()
		_ = windows.SetEvent(l.closing)
		// Once no Accept waits, the instance and the event can go.
		l.acceptMu.Lock()
		defer l.acceptMu.Unlock()
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.next != 0 {
			windows.CloseHandle(l.next)
			l.next = 0
		}
		windows.CloseHandle(l.closing)
	})
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr(l.name) }

// dialPipe opens a client end of name. While every instance is taken (the
// engine is making the next one) it waits for one with WaitNamedPipe,
// until ctx ends. The server must run as this process's user: a pipe of
// that name made by another user first is refused, as is any impersonation
// beyond identification. So is one made first by a process of this user
// below medium integrity (a sandboxed one, which cannot open the engine's
// files but shares the pipes' namespace): the engine runs at medium or
// above, as any program the user starts.
func dialPipe(ctx context.Context, name string) (net.Conn, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	for {
		h, err := windows.CreateFile(n, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
		if err == nil {
			c := &pipeConn{File: os.NewFile(uintptr(h), name), name: name}
			cred, err := PeerCredentials(c)
			switch {
			case err != nil:
			case !cred.SameUser():
				err = fmt.Errorf("the pipe's server runs as %s, another user", cred.SID)
			case cred.Integrity < mandatoryMediumRID:
				err = fmt.Errorf("the pipe's server runs at integrity level %#x, below medium", cred.Integrity)
			}
			if err != nil {
				c.Close()
				return nil, &net.OpError{Op: "dial", Net: "pipe", Addr: pipeAddr(name), Err: err}
			}
			return c, nil
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return nil, &net.OpError{Op: "dial", Net: "pipe", Addr: pipeAddr(name), Err: err}
		}
		if err := waitNamedPipe(ctx, n); err != nil {
			return nil, &net.OpError{Op: "dial", Net: "pipe", Addr: pipeAddr(name), Err: err}
		}
	}
}

// nmpwaitUseDefaultWait waits the pipe's default time out (50 ms).
const nmpwaitUseDefaultWait = 0

// waitNamedPipe waits until an instance of n is free: up to ctx's deadline,
// or the pipe's default wait at a time while ctx has none, so its end is
// seen.
func waitNamedPipe(ctx context.Context, n *uint16) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ms := uint32(nmpwaitUseDefaultWait)
	if d, ok := ctx.Deadline(); ok {
		left := time.Until(d).Milliseconds()
		if left <= 0 {
			return context.DeadlineExceeded
		}
		ms = uint32(min(left, int64(^uint32(0)-1)))
	}
	r, _, err := procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(n)), uintptr(ms))
	if r == 0 && !errors.Is(err, windows.ERROR_SEM_TIMEOUT) {
		return err
	}
	return nil
}

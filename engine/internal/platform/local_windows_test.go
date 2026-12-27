// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func testPipe(t *testing.T) string {
	t.Helper()
	name, err := LocalAddress("", filepath.Join(t.TempDir(), "engine.sock"))
	if err != nil {
		t.Fatal(err)
	}
	if !IsPipeName(name) {
		t.Fatalf("LocalAddress gave %q, not a pipe", name)
	}
	return name
}

// The pipe answers while it is listened on, and only then; a second
// listener on it is another engine; each end knows the other's process and
// user; bytes go both ways.
func TestLocalPipe(t *testing.T) {
	name := testPipe(t)
	if LocalAnswers(name, time.Second) {
		t.Fatal("answers before listening")
	}
	l, stale, err := ListenLocal(name)
	if err != nil {
		t.Fatal(err)
	}
	if stale {
		t.Error("a stale pipe reported")
	}
	if _, _, err := ListenLocal(name); !errors.Is(err, ErrLocalInUse) {
		t.Fatalf("second listener: %v, want ErrLocalInUse", err)
	}

	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			accepted <- c
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client, err := DialLocal(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server := <-accepted
	defer server.Close()

	me, _ := userSID()
	for end, c := range map[string]net.Conn{"engine's end": server, "client's end": client} {
		cred, err := PeerCredentials(c)
		if err != nil {
			t.Fatalf("%s: %v", end, err)
		}
		if cred.PID != os.Getpid() || cred.SID != me.String() || !cred.SameUser() {
			t.Errorf("%s: peer %+v, want pid %d and %s", end, cred, os.Getpid(), me)
		}
	}
	if info, err := ProcessInfo(os.Getpid()); err != nil || info.Start == 0 || info.Zombie {
		t.Errorf("ProcessInfo(self) = %+v, %v", info, err)
	}

	if _, err := client.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	_ = server.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(server, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("read %q, %v", buf, err)
	}
	// A deadline that passes is a timeout, as on a socket: the error is
	// a net.Error itself, as the HTTP server reads it (unwrapped).
	_ = server.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	if _, err := server.Read(buf); !isTimeout(err) {
		t.Errorf("read past the deadline: %#v, want a net.Error timeout", err)
	}
	// The other end hanging up is the end of the stream.
	client.Close()
	_ = server.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := server.Read(buf); !errors.Is(err, io.EOF) {
		t.Errorf("read after the client hung up: %v, want EOF", err)
	}

	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if LocalAnswers(name, time.Second) {
		t.Error("answers after Close")
	}
	if _, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("Accept after Close: %v", err)
	}
}

// isTimeout is the HTTP server's test of a read error that its own
// deadline caused.
func isTimeout(err error) bool {
	ne, ok := err.(net.Error)
	return ok && ne.Timeout()
}

// The pipe's security descriptor: owned by the engine's user, and a
// protected DACL that allows that user only.
func TestLocalPipeDACL(t *testing.T) {
	name := testPipe(t)
	l, _, err := ListenLocal(name)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	pl := l.(*pipeListener)
	sd, err := windows.GetSecurityInfo(pl.next, windows.SE_KERNEL_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	me, _ := userSID()
	if owner, _, err := sd.Owner(); err != nil || !owner.Equals(me) {
		t.Errorf("owner %v, %v; want %s", owner, err, me)
	}
	ctl, _, _ := sd.Control()
	if ctl&windows.SE_DACL_PROTECTED == 0 {
		t.Error("the DACL is not protected")
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if dacl.AceCount != 1 {
		t.Fatalf("%d entries, want the user's only", dacl.AceCount)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	if sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)); ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !sid.Equals(me) {
		t.Errorf("entry: type %d for %s; want an allowed one for %s", ace.Header.AceType, sid, me)
	}
}

// Many clients at once all get through: an instance always waits, and a
// client that finds them all taken waits for the next one.
func TestLocalPipeManyClients(t *testing.T) {
	name := testPipe(t)
	l, _, err := ListenLocal(name)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	const clients = 32
	var wg sync.WaitGroup
	errs := make(chan error, clients)
	for i := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c, err := DialLocal(ctx, name)
			if err != nil {
				errs <- err
				return
			}
			defer c.Close()
			msg := []byte{byte(i)}
			_ = c.SetDeadline(time.Now().Add(10 * time.Second))
			if _, err := c.Write(msg); err != nil {
				errs <- err
				return
			}
			got := make([]byte, 1)
			if _, err := io.ReadFull(c, got); err != nil || got[0] != msg[0] {
				errs <- errors.Join(err, errors.New("echo mismatch"))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// Close ends an Accept that waits for a client.
func TestLocalPipeCloseEndsAccept(t *testing.T) {
	name := testPipe(t)
	l, _, err := ListenLocal(name)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := l.Accept()
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	l.Close()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Errorf("Accept: %v, want net.ErrClosed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Accept still waits after Close")
	}
	// The name is free again for the next engine.
	l2, _, err := ListenLocal(name)
	if err != nil {
		t.Fatalf("listen again after Close: %v", err)
	}
	l2.Close()
}

// ListenOne takes one client, even one that wrote and closed its end
// before Accept, whose writes are read to their end; then no other: the
// name is free again, and Accept returns net.ErrClosed.
func TestListenOne(t *testing.T) {
	name := testPipe(t)
	l, err := ListenOne(name)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := ListenOne(name); !errors.Is(err, ErrLocalInUse) {
		t.Errorf("a second listener: %v, want ErrLocalInUse", err)
	}
	f, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("came and went\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(c)
	c.Close()
	if err != nil || string(got) != "came and went\n" {
		t.Errorf("read %q, %v", got, err)
	}
	if _, err := l.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("a second Accept: %v, want net.ErrClosed", err)
	}
	if _, err := os.OpenFile(name, os.O_WRONLY, 0); err == nil {
		t.Error("a second client opened the pipe")
	}
}

// A client of a pipe nobody listens on fails at once.
func TestDialLocalNobody(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if _, err := DialLocal(ctx, testPipe(t)); err == nil {
		t.Fatal("dialled a pipe nobody listens on")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v to fail", d)
	}
}

// --socket may name a pipe or a path; a path gives its pipe.
func TestLocalAddressOnWindows(t *testing.T) {
	def := filepath.Join(t.TempDir(), "engine.sock")
	if got, _ := LocalAddress(`\\.\pipe\mine`, def); got != `\\.\pipe\mine` {
		t.Errorf("a pipe's name: %q", got)
	}
	if got, _ := LocalAddress("", def); got != PipeName(def) {
		t.Errorf("default: %q, want %q", got, PipeName(def))
	}
	other := filepath.Join(t.TempDir(), "other.sock")
	if got, _ := LocalAddress(other, def); got != PipeName(other) {
		t.Errorf("a path: %q, want %q", got, PipeName(other))
	}
}

// Another process's command line and image are read, and a pid nobody has
// is no process.
func TestProcessCommandOnWindows(t *testing.T) {
	if _, _, err := ProcessCommand(0x7ffffff0); !errors.Is(err, ErrNoProcess) {
		t.Errorf("a pid nobody has: %v", err)
	}
	if _, err := ProcessInfo(0x7ffffff0); !errors.Is(err, ErrNoProcess) {
		t.Errorf("ProcessInfo of a pid nobody has: %v", err)
	}
}

// A client that opens the pipe anonymously (SECURITY_ANONYMOUS) says no
// user: the engine reads none, and does not take it for its own user.
func TestAnonymousClientIsNotTheUser(t *testing.T) {
	name := testPipe(t)
	l, _, err := ListenLocal(name)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := l.Accept(); err == nil {
			accepted <- c
		}
	}()
	n, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateFile(n, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	server := <-accepted
	defer server.Close()
	cred, err := PeerCredentials(server)
	if err == nil && cred.SameUser() {
		t.Fatalf("an anonymous client read as the user: %+v", cred)
	}
	if !errors.Is(err, windows.ERROR_CANT_OPEN_ANONYMOUS) && cred.SID != "S-1-5-7" {
		t.Fatalf("an anonymous client: %+v, %v; want no token, or the anonymous one", cred, err)
	}
}

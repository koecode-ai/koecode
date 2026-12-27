// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

// slowDevice is a paired device whose client reads nothing, with big
// events waiting in the engine's queue for it, and a terminal session
// whose shell it could type into.
type slowDevice struct {
	f      *dispatchFixture
	client *testclient.KoeWire
	devID  string
	connID string
	termID string
	shell  *term.Terminal
}

// published is how many big events wait for the slow device: under its
// event limit, so that it is not closed as a slow consumer.
const published = server.EventLimit * 9 / 10

func newSlowDevice(t *testing.T) *slowDevice {
	t.Helper()
	f := newTerminalFixture(t)
	a := f.termClientFor(t)
	id := f.terminalSession(t, a)
	subscribeTerminal(t, a, id, "shell", 80, 24, true)
	shell, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}
	// The local client only keeps the shell open from here: it reads
	// everything, so that the events below do not make it a slow consumer.
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for {
			if _, err := a.Next(context.Background()); err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() { a.Close(); <-drained })

	cert, devID := pairedCert(t, f.fixture, "slow phone")
	raw, err := testclient.Dial(ctxT(t), testclient.Options{Addr: f.tcpAddr(t), Certificate: &cert, FP: f.id.FingerprintHex(), Paused: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	slow := testclient.NewKoeWire(t, raw, true)
	slow.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client: koewire.ClientInfo{Kind: koewire.ClientKindIos, DeviceName: "slow phone", AppVersion: "1.0"},
		Watch:  &koewire.ChatWatch{All: new(true)}})
	connID := ""
	testutil.Eventually(t, "the device's connection after its hello", 5*time.Second, func() bool {
		for _, c := range f.srv.Conns() {
			if dev, ok := c.Device(); ok && dev.ID == devID && c.Client().Hello {
				connID = c.ID()
				return true
			}
		}
		return false
	})

	// Big events fill the socket buffers and then wait in the engine's
	// queue for the device.
	pad := strings.Repeat("x", 16<<10)
	for i := range published {
		item := fmt.Sprintf("big-%d", i)
		if err := f.srv.Publish(session.Topic{Kind: session.TopicChat, SessionID: sessionA}, &koewire.ChatUpsert{Item: koewire.ChatItem{ID: item,
			SessionID: sessionA, Rev: 1, Ts: time.Now().UnixMilli(), Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: pad}}}); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Eventually(t, "events waiting in the device's queue", 5*time.Second, func() bool {
		return f.srv.QueuedBytes(connID) > 1<<20
	})
	return &slowDevice{f: f, client: slow, devID: devID, connID: connID, termID: id, shell: shell}
}

// actAfterLeaving has the device call project.create and type a command
// that would create a file; it returns the file's path.
func (d *slowDevice) actAfterLeaving(t *testing.T) string {
	t.Helper()
	pwned := filepath.Join(t.TempDir(), "pwned")
	sendCall(t, d.client, "after", koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Revoked", RootDirectory: d.f.cwd})
	d.client.SendKoeWire(&koewire.TerminalIn{SessionID: d.termID, Slot: "shell", Data: []byte(touch(pwned) + "\r")})
	return pwned
}

// readToClose resumes the device's client and reads until its connection
// ends. It checks the connection ended with close {revoked}, ahead of the
// queued events, and that no call was answered but answered (in that order:
// its answer, then the close); it returns how many events came first.
func (d *slowDevice) readToClose(t *testing.T, answered string) int {
	t.Helper()
	d.client.Resume()
	events, sawAnswer, sawClose := 0, false, false
	for {
		fr, _, err := d.client.Frame(ctxT(t))
		if err != nil {
			if !errors.Is(err, testclient.ErrClosed) {
				t.Fatal(err)
			}
			break
		}
		switch m := fr.Msg.(type) {
		case *koewire.ChatUpsert:
			events++
		case *koewire.RPCResult:
			switch {
			case m.ID != answered || answered == "":
				t.Errorf("the device's call was answered after it lost its trust: %+v", m)
			case m.Error != nil:
				t.Errorf("%s answered %+v", m.ID, m.Error)
			case sawClose:
				t.Errorf("%s answered after the close", m.ID)
			}
			sawAnswer = true
		case *koewire.Close:
			if m.Code != koewire.CloseCodeRevoked {
				t.Errorf("close %+v, want revoked", m)
			}
			sawClose = true
		}
	}
	if answered != "" && !sawAnswer {
		t.Errorf("no answer to %s before the close", answered)
	}
	if !sawClose {
		t.Errorf("no close {revoked}; the connection ended with %v", d.client.Err())
	}
	if events >= published {
		t.Errorf("the device read all %d events before its close: the close waited behind the queue", events)
	}
	return events
}

// checkNothingRan checks that the device's terminal input (to pwned) did
// not reach the PTY and that its project.create did not run.
func (d *slowDevice) checkNothingRan(t *testing.T, pwned string) {
	t.Helper()
	// The engine read the device's frames before the end of the close
	// handshake. What the shell is typed now runs after anything typed
	// before it.
	done := filepath.Join(t.TempDir(), "done")
	if err := d.shell.Write([]byte(touch(done) + "\r")); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the shell's marker", 10*time.Second, func() bool {
		_, err := os.Stat(done)
		return err == nil
	})
	if _, err := os.Stat(pwned); err == nil {
		t.Error("the device's terminal.in reached the PTY after it lost its trust")
	}
	for _, p := range d.f.m.Projects() {
		if p.Name == "Revoked" {
			t.Errorf("the device's project.create ran after it lost its trust: %+v", p)
		}
	}
}

// A device revoked while its client reads slowly stops at once. Its close
// {revoked} goes ahead of what was queued for it, which is dropped, so the
// close does not wait behind the queue; and what it sends after the
// revocation, while the close is still on its way, is not acted on: its
// call does not run and is not answered, and its terminal input does not
// reach the PTY.
func TestRevokedSlowReaderStopsAtOnce(t *testing.T) {
	d := newSlowDevice(t)
	start := time.Now()
	if _, ok, err := d.f.srv.RevokeDevice(d.devID); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	if n := d.f.srv.QueuedBytes(d.connID); n > 1<<10 {
		t.Errorf("%d bytes still queued for the revoked device: its close waits behind them", n)
	}
	// After the revocation the device calls and types; its client has not
	// read the close yet.
	pwned := d.actAfterLeaving(t)
	events := d.readToClose(t, "")
	t.Logf("revoked and closed in %v, after %d of %d events", time.Since(start), events, published)
	d.checkNothingRan(t, pwned)
}

// A device that unpairs itself (device.unpair) while its client reads
// slowly stops at once too: from the moment it leaves the store nothing
// its connection sends is acted on, and its answer, then close {revoked},
// go ahead of the queued events instead of behind them.
func TestUnpairedSlowReaderStopsAtOnce(t *testing.T) {
	d := newSlowDevice(t)
	start := time.Now()
	sendCall(t, d.client, "unpair", koewire.MethodDeviceUnpair, &koewire.DeviceUnpairParams{})
	testutil.Eventually(t, "the device out of the store", 5*time.Second, func() bool {
		_, ok := d.f.devices.Get(d.devID)
		return !ok
	})
	// Gone from the store, the device calls and types; its client has not
	// read its answer yet.
	pwned := d.actAfterLeaving(t)
	events := d.readToClose(t, "unpair")
	t.Logf("unpaired and closed in %v, after %d of %d events", time.Since(start), events, published)
	d.checkNothingRan(t, pwned)
}

// touch is the shell's command line that makes the empty file at path.
func touch(path string) string {
	return testshell.Line("touch '"+path+"'", "New-Item -ItemType File '"+path+"' | Out-Null")
}

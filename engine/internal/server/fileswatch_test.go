// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// files.watch over KoeWire: files.changed goes, without a seq, to the
// connection that watches and to no other, and the close of the connection
// or the removal of the session releases the watch.
func TestKoeWireFilesWatch(t *testing.T) {
	o := newOpsFixture(t)
	path := filepath.Join(o.dir, "f.txt")
	other := testclient.ConnectKoeWire(t, o.dialLocal(t), true)
	watch := func(c *testclient.KoeWire) {
		t.Helper()
		if res := c.Call(koewire.MethodFilesWatch, &koewire.FilesWatchParams{SessionID: &o.sid, Path: path}); res.Error != nil {
			t.Fatalf("files.watch: %+v", res.Error)
		}
	}
	watch(o.c)
	writeIn(t, path, "two\n")
	ev, fr := testclient.ExpectKoeWire[koewire.FilesChanged](t, o.c, nil)
	if ev.Path != path || ev.SessionID == nil || *ev.SessionID != o.sid || fr.Seq != nil {
		t.Fatalf("files.changed %+v (seq %v), want %s of session %s without a seq", ev, fr.Seq, path, o.sid)
	}
	// A call's answer comes after whatever the engine had sent before it.
	_, before := other.CallKeep(koewire.MethodFilesRead, &koewire.FilesReadParams{SessionID: &o.sid, Path: path})
	for _, f := range before {
		if _, ok := f.Msg.(*koewire.FilesChanged); ok {
			t.Fatal("files.changed on a connection that does not watch the file")
		}
	}

	none := func() {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); o.files.Observers() != 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%d observers left", o.files.Observers())
			}
		}
	}
	_ = o.c.Close()
	none()
	watch(other)
	if err := o.m.Delete(ctxT(t), o.sid); err != nil {
		t.Fatal(err)
	}
	none()
}

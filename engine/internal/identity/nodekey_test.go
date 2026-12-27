// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package identity_test

import (
	"errors"
	"testing"

	"koecode.ai/engine/internal/identity"
)

const (
	keyA = "nodekey:0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a0a"
	keyB = "nodekey:0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b"
)

// A device has at most one node key and a key one device: SetNodeKey
// replaces a device's key, refuses another device's, and survives a
// reopen; every change runs OnChange.
func TestDeviceNodeKey(t *testing.T) {
	dir := t.TempDir()
	d, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	d.OnChange(func() { changes++ })
	one, _ := d.Add("one", []byte{1}, "ios")
	two, _ := d.Add("two", []byte{2}, "android")
	if _, err := d.SetNodeKey(one.ID, keyA); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SetNodeKey(two.ID, keyA); !errors.Is(err, identity.ErrNodeKeyTaken) {
		t.Fatalf("another device's key: %v, want ErrNodeKeyTaken", err)
	}
	if _, err := d.SetNodeKey("nope", keyB); !errors.Is(err, identity.ErrNoDevice) {
		t.Fatalf("unknown device: %v", err)
	}
	if _, err := d.SetNodeKey(one.ID, keyB); err != nil {
		t.Fatal(err)
	}
	if got := d.NodeKeys(); len(got) != 1 || got[keyB] != one.ID {
		t.Fatalf("node keys %v, want only B for one", got)
	}
	if changes != 4 {
		t.Fatalf("OnChange ran %d times, want 4 (two adds, two keys)", changes)
	}
	again, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dev, _ := again.Get(one.ID); dev.NodeKey != keyB {
		t.Fatalf("after a reopen: %q", dev.NodeKey)
	}
	// Pairing through the tunnel with a key moves it to the new device.
	three, err := d.AddWithNodeKey("three", []byte{3}, "", keyB)
	if err != nil {
		t.Fatal(err)
	}
	if got := d.NodeKeys(); len(got) != 1 || got[keyB] != three.ID {
		t.Fatalf("node keys %v, want B for three", got)
	}
	if _, _, err := d.Remove(three.ID); err != nil {
		t.Fatal(err)
	}
	if got := d.NodeKeys(); len(got) != 0 {
		t.Fatalf("node keys after removing their device: %v", got)
	}
}

// ReplaceImported keeps node keys: an engine device set aside keeps its
// own and gets it back, and a device of the app keeps the key it
// registered across a new import of the same list.
func TestReplaceImportedKeepsNodeKeys(t *testing.T) {
	d, _, err := identity.OpenDevices(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	own, _ := d.Add("own", []byte{1}, "ios")
	if _, err := d.SetNodeKey(own.ID, keyA); err != nil {
		t.Fatal(err)
	}
	app := []identity.Device{{ID: "APP-1", Name: "app phone", CertificateDER: []byte{1}}, {ID: "APP-2", CertificateDER: []byte{2}}}
	if _, err := d.ReplaceImported(app); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SetNodeKey("APP-2", keyB); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ReplaceImported(app); err != nil {
		t.Fatal(err)
	}
	if got := d.NodeKeys(); len(got) != 1 || got[keyB] != "APP-2" {
		t.Fatalf("node keys after a new import %v, want B for APP-2", got)
	}
	if _, err := d.ReplaceImported(nil); err != nil {
		t.Fatal(err)
	}
	if got := d.NodeKeys(); len(got) != 1 || got[keyA] != own.ID {
		t.Fatalf("node keys after importing none %v, want A back for own", got)
	}
}

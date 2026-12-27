// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// devicesByCert is the store's devices as "id name source" by
// certificate, for comparisons.
func devicesByCert(d *Devices) map[string]string {
	out := map[string]string{}
	for _, dev := range d.List() {
		out[string(dev.CertificateDER)] = dev.ID + " " + dev.Name + " " + dev.Source
	}
	return out
}

// importedDevice is a device of the Mac app as ParseAppTrustedDevices gives it.
func importedDevice(id, name string, der []byte) Device {
	return Device{ID: id, Name: name, CertificateDER: der, AddedAt: time.UnixMilli(1_700_000_000_000).UTC(), Source: SourceApp}
}

const (
	idA = "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"
	idB = "BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB"
	idC = "CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC"
)

// The app's devices replace those of the earlier import; the engine's own
// stay; with the same certificate the app's entry wins, and the engine's
// comes back when the app's goes.
func TestReplaceImportedKeepsTheEnginesOwnDevices(t *testing.T) {
	dir := t.TempDir()
	d, _, err := OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	own, err := d.Add("Pixel", []byte{1}, "android")
	if err != nil {
		t.Fatal(err)
	}
	twin, err := d.Add("iPhone (motor)", []byte{2}, "ios")
	if err != nil {
		t.Fatal(err)
	}
	ownLine := own.ID + " Pixel "
	twinLine := twin.ID + " iPhone (motor) "

	// A has the certificate of the engine's iPhone.
	n, err := d.ReplaceImported([]Device{importedDevice(idA, "iPhone", []byte{2}), importedDevice(idB, "iPad", []byte{3})})
	if err != nil || n != 1 {
		t.Fatalf("ReplaceImported = %d, %v; want 1 added", n, err)
	}
	want := map[string]string{"\x01": ownLine, "\x02": idA + " iPhone app", "\x03": idB + " iPad app"}
	if got := devicesByCert(d); !maps.Equal(got, want) {
		t.Fatalf("after the import %v, want %v", got, want)
	}
	// The same list again changes nothing (an interrupted import is
	// repeated).
	before, _ := os.ReadFile(d.Path())
	if n, err := d.ReplaceImported([]Device{importedDevice(idA, "iPhone", []byte{2}), importedDevice(idB, "iPad", []byte{3})}); err != nil || n != 0 {
		t.Fatalf("again = %d, %v", n, err)
	}
	if after, _ := os.ReadFile(d.Path()); !bytes.Equal(before, after) {
		t.Errorf("the same import changed the file:\n%s\n%s", before, after)
	}
	// B goes, C comes, A stays; the engine's own stay.
	if n, err := d.ReplaceImported([]Device{importedDevice(idA, "iPhone", []byte{2}), importedDevice(idC, "Watch", []byte{4})}); err != nil || n != 1 {
		t.Fatalf("second import = %d, %v", n, err)
	}
	want = map[string]string{"\x01": ownLine, "\x02": idA + " iPhone app", "\x04": idC + " Watch app"}
	if got := devicesByCert(d); !maps.Equal(got, want) {
		t.Fatalf("after the second import %v, want %v", got, want)
	}
	if _, ok := d.Lookup([]byte{3}); ok {
		t.Error("B is still trusted")
	}
	// A third import without A: the engine's iPhone comes back.
	if _, err := d.ReplaceImported([]Device{importedDevice(idC, "Watch", []byte{4})}); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"\x01": ownLine, "\x02": twinLine, "\x04": idC + " Watch app"}
	if got := devicesByCert(d); !maps.Equal(got, want) {
		t.Fatalf("after the third import %v, want %v", got, want)
	}
	// An import of none (nil) leaves the engine's own, also on a reload.
	if _, err := d.ReplaceImported(nil); err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"\x01": ownLine, "\x02": twinLine}
	reloaded, _, err := OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := devicesByCert(reloaded); !maps.Equal(got, want) {
		t.Fatalf("after importing none %v, want %v", got, want)
	}
	// An app device with the id of an engine device wins too, and gives it
	// back afterwards.
	if _, err := d.ReplaceImported([]Device{importedDevice(own.ID, "app", []byte{9})}); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Lookup([]byte{1}); ok || len(d.List()) != 2 {
		t.Errorf("an app device with a taken id: %v", devicesByCert(d))
	}
	if _, err := d.ReplaceImported(nil); err != nil {
		t.Fatal(err)
	}
	if got := devicesByCert(d); !maps.Equal(got, want) {
		t.Errorf("after the id clash %v, want %v", got, want)
	}
	if _, err := d.ReplaceImported([]Device{{ID: idA, Name: "x"}}); err == nil {
		t.Error("a device without a certificate was taken")
	}
}

// A store written before devices had a source loads as the
// engine's own devices.
func TestDevicesWithoutSourceAreTheEngines(t *testing.T) {
	dir := t.TempDir()
	old := `{"devices":[{"id":"` + idA + `","name":"iPhone","certificate_der":"AQ==","kind":"ios","added_at":"2026-01-01T00:00:00Z"}]}`
	if err := os.WriteFile(filepath.Join(dir, DevicesFile), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	d, _, err := OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dev, ok := d.Get(idA); !ok || dev.Source != "" {
		t.Fatalf("old device %+v %v", dev, ok)
	}
	if _, err := d.ReplaceImported([]Device{importedDevice(idB, "iPad", []byte{2})}); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Get(idA); !ok {
		t.Error("the import dropped a device of the old file")
	}
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/testutil/private"
)

// devicesByCert is the store's devices as "id name source" by
// certificate, for comparisons.
func devicesByCert(d *identity.Devices) map[string]string {
	out := map[string]string{}
	for _, dev := range d.List() {
		out[string(dev.CertificateDER)] = dev.ID + " " + dev.Name + " " + dev.Source
	}
	return out
}

// importedDevice is a device of the Mac app as ParseAppTrustedDevices gives it.
func importedDevice(id, name string, der []byte) identity.Device {
	return identity.Device{ID: id, Name: name, CertificateDER: der, AddedAt: time.UnixMilli(1_700_000_000_000).UTC(), Source: identity.SourceApp}
}

const (
	idA = "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"
	idB = "BBBBBBBB-BBBB-4BBB-8BBB-BBBBBBBBBBBB"
	idC = "CCCCCCCC-CCCC-4CCC-8CCC-CCCCCCCCCCCC"
)

// currentKey is the identity's key now.
func currentKey(id *identity.Identity) *ecdsa.PrivateKey {
	key, _ := id.Current()
	return key
}

// engineStore is an identity, its devices and its hand-over opened from
// dir, as serve opens them.
type engineStore struct {
	id      *identity.Identity
	devices *identity.Devices
	h       *Handover
}

func openStore(t *testing.T, dir string) engineStore {
	t.Helper()
	id, err := identity.LoadOrCreate(dir, "engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := OpenHandover(dir, id, devices)
	if err != nil {
		t.Fatal(err)
	}
	return engineStore{id, devices, h}
}

func newAppKey(t *testing.T) (*ecdsa.PrivateKey, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := identity.SelfSigned(key, "Mac")
	if err != nil {
		t.Fatal(err)
	}
	return key, cert
}

// An import makes the app's identity and devices the engine's, kept in a
// 0600 record that survives a restart; a
// second import replaces them.
func TestHandoverImports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	s := openStore(t, dir)
	if s.h.Imported() {
		t.Fatal("a new engine has an imported identity")
	}
	own, err := s.devices.Add("Pixel", []byte{1}, "android")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.devices.Add("iPhone (motor)", []byte{2}, "ios"); err != nil {
		t.Fatal(err)
	}
	key, cert := newAppKey(t)

	res, err := s.h.Import(HandoverImport{Key: key, Cert: cert, AppDevices: []identity.Device{importedDevice(idA, "iPhone", []byte{2}), importedDevice(idB, "iPad", []byte{3})}})
	if err != nil || res.Added != 1 {
		t.Fatalf("Import = %+v, %v", res, err)
	}
	imported := map[string]string{"\x01": own.ID + " Pixel ", "\x02": idA + " iPhone app", "\x03": idB + " iPad app"}
	check := func(s engineStore, when string) {
		t.Helper()
		if !s.h.Imported() || s.id.EngineID() != identity.EngineIDFor(cert) || !bytes.Equal(s.id.CertificateDER(), cert.Raw) {
			t.Errorf("%s: imported %v, engine_id %s, want the app's %s", when, s.h.Imported(), s.id.EngineID(), identity.EngineIDFor(cert))
		}
		if got := devicesByCert(s.devices); !maps.Equal(got, imported) {
			t.Errorf("%s: devices %v, want %v", when, got, imported)
		}
		if err := private.Err(filepath.Join(dir, HandoverFile)); err != nil {
			t.Errorf("%s: the record: %v", when, err)
		}
	}
	check(s, "after the import")
	s = openStore(t, dir)
	check(s, "after a restart")

	key2, cert2 := newAppKey(t)
	if _, err := s.h.Import(HandoverImport{Key: key2, Cert: cert2}); err != nil {
		t.Fatal(err)
	}
	if s.id.EngineID() != identity.EngineIDFor(cert2) || len(s.devices.List()) != 2 {
		t.Fatalf("second import: engine_id %s, devices %v", s.id.EngineID(), devicesByCert(s.devices))
	}
}

// storeFiles is the content of the identity's files, the devices' store
// and the hand-over record in dir.
func storeFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range []string{identity.KeyFile, identity.CertFile, identity.DevicesFile, HandoverFile} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		out[name] = string(b)
	}
	return out
}

var errCrash = errors.New("the engine stopped here")

// The engine dies in the middle of identity.import: stopped after any step
// of an import, the engine opened again has the identity of
// before with its devices or the imported one with its own, never a mix.
func TestHandoverNeverLeavesAMix(t *testing.T) {
	steps := []string{"recorded", "app devices", "identity"}
	for _, step := range steps {
		t.Run("import stopped after "+step, func(t *testing.T) {
			dir := t.TempDir()
			s := openStore(t, dir)
			if _, err := s.devices.Add("Pixel", []byte{1}, "android"); err != nil {
				t.Fatal(err)
			}
			key, cert := newAppKey(t)
			s.h.step = func(name string) error {
				if name == step {
					return errCrash
				}
				return nil
			}
			if _, err := s.h.Import(HandoverImport{Key: key, Cert: cert, AppDevices: []identity.Device{importedDevice(idA, "iPhone", []byte{2})}}); !errors.Is(err, errCrash) {
				t.Fatalf("Import = %v", err)
			}
			again := openStore(t, dir)
			if !again.h.Imported() || again.id.EngineID() != identity.EngineIDFor(cert) {
				t.Fatalf("after the restart: imported %v, engine_id %s", again.h.Imported(), again.id.EngineID())
			}
			if dev, ok := again.devices.Lookup([]byte{2}); !ok || dev.ID != idA {
				t.Errorf("the app's device after the restart: %+v %v", dev, ok)
			}
			if _, ok := again.devices.Lookup([]byte{1}); !ok {
				t.Error("the engine's device is gone")
			}
		})
	}
	// Stopped inside Replace, between the certificate and the key: the
	// identity's files hold the app's certificate with the engine's own
	// key, and identity.LoadOrCreate gives that key a certificate of its own again.
	// The record finishes the import with the app's pair.
	t.Run("import stopped between the certificate and the key", func(t *testing.T) {
		dir := t.TempDir()
		s := openStore(t, dir)
		key, cert := newAppKey(t)
		s.h.step = func(name string) error {
			if name == "app devices" {
				return errCrash
			}
			return nil
		}
		if _, err := s.h.Import(HandoverImport{Key: key, Cert: cert}); !errors.Is(err, errCrash) {
			t.Fatal(err)
		}
		_, certData, err := identity.EncodePEM(key, cert)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, identity.CertFile), certData, 0o600); err != nil {
			t.Fatal(err)
		}
		again := openStore(t, dir)
		if again.id.EngineID() != identity.EngineIDFor(cert) || !currentKey(again.id).Equal(key) {
			t.Fatal("the app's identity is not whole after the restart")
		}
		if third := openStore(t, dir); !bytes.Equal(third.id.CertificateDER(), cert.Raw) {
			t.Error("the identity's files do not hold the app's certificate")
		}
	})
}

var errFail = errors.New("a step of the import failed")

// An import whose applyImport fails (an error returned, not the engine
// dying) leaves the engine as it was: not imported, its identity and
// devices of before, no record on disk, and opened again it has no
// identity handed over. After an earlier import it keeps that one, its
// devices and its record.
func TestFailedImportLeavesTheEngineAsItWas(t *testing.T) {
	steps := []string{"recorded", "app devices", "identity"}
	for _, step := range steps {
		t.Run("first import failing after "+step, func(t *testing.T) {
			dir := t.TempDir()
			s := openStore(t, dir)
			if _, err := s.devices.Add("Pixel", []byte{1}, "android"); err != nil {
				t.Fatal(err)
			}
			ownID := s.id.EngineID()
			before := storeFiles(t, dir)
			beforeDevices := devicesByCert(s.devices)
			key, cert := newAppKey(t)
			s.h.fail = func(name string) error {
				if name == step {
					return errFail
				}
				return nil
			}
			if _, err := s.h.Import(HandoverImport{Key: key, Cert: cert, AppDevices: []identity.Device{importedDevice(idA, "Pixel", []byte{1}), importedDevice(idB, "iPad", []byte{3})}}); !errors.Is(err, errFail) {
				t.Fatalf("Import = %v, want the step's failure", err)
			}
			if s.h.Imported() || s.id.EngineID() != ownID {
				t.Fatalf("after the failure: imported %v, engine_id %s (want %s)", s.h.Imported(), s.id.EngineID(), ownID)
			}
			if got := devicesByCert(s.devices); !maps.Equal(got, beforeDevices) {
				t.Errorf("devices after the failure %v, want %v", got, beforeDevices)
			}
			after := storeFiles(t, dir)
			if after[HandoverFile] != "" {
				t.Errorf("the record stayed on disk:\n%s", after[HandoverFile])
			}
			if after[identity.KeyFile] != before[identity.KeyFile] || after[identity.CertFile] != before[identity.CertFile] {
				t.Error("the identity's files changed")
			}
			again := openStore(t, dir)
			if again.h.Imported() || again.id.EngineID() != ownID {
				t.Fatalf("after a restart: imported %v, engine_id %s (want %s)", again.h.Imported(), again.id.EngineID(), ownID)
			}
			if got := devicesByCert(again.devices); !maps.Equal(got, beforeDevices) {
				t.Errorf("devices after a restart %v, want %v", got, beforeDevices)
			}
		})
	}
	for _, step := range steps {
		t.Run("second import failing after "+step, func(t *testing.T) {
			dir := t.TempDir()
			s := openStore(t, dir)
			keyA, certA := newAppKey(t)
			if _, err := s.h.Import(HandoverImport{Key: keyA, Cert: certA, AppDevices: []identity.Device{importedDevice(idA, "iPhone", []byte{2})}}); err != nil {
				t.Fatal(err)
			}
			before := storeFiles(t, dir)
			beforeDevices := devicesByCert(s.devices)
			keyB, certB := newAppKey(t)
			s.h.fail = func(name string) error {
				if name == step {
					return errFail
				}
				return nil
			}
			if _, err := s.h.Import(HandoverImport{Key: keyB, Cert: certB, AppDevices: []identity.Device{importedDevice(idC, "Watch", []byte{4})}}); !errors.Is(err, errFail) {
				t.Fatalf("Import = %v, want the step's failure", err)
			}
			if !s.h.Imported() || s.id.EngineID() != identity.EngineIDFor(certA) {
				t.Fatalf("after the failure: imported %v, engine_id %s (want the first import's)", s.h.Imported(), s.id.EngineID())
			}
			if got := devicesByCert(s.devices); !maps.Equal(got, beforeDevices) {
				t.Errorf("devices after the failure %v, want %v", got, beforeDevices)
			}
			after := storeFiles(t, dir)
			for _, name := range []string{identity.KeyFile, identity.CertFile, HandoverFile} {
				if after[name] != before[name] {
					t.Errorf("%s changed:\n%s\nwant\n%s", name, after[name], before[name])
				}
			}
			again := openStore(t, dir)
			if !again.h.Imported() || again.id.EngineID() != identity.EngineIDFor(certA) {
				t.Fatalf("after a restart: imported %v, engine_id %s (want the first import's)", again.h.Imported(), again.id.EngineID())
			}
			if got := devicesByCert(again.devices); !maps.Equal(got, beforeDevices) {
				t.Errorf("devices after a restart %v, want %v", got, beforeDevices)
			}
		})
	}
	// A real failure of applyImport, without the hook: the devices store
	// refuses a device without an id.
	t.Run("devices the store refuses", func(t *testing.T) {
		dir := t.TempDir()
		s := openStore(t, dir)
		ownID := s.id.EngineID()
		key, cert := newAppKey(t)
		if _, err := s.h.Import(HandoverImport{Key: key, Cert: cert, AppDevices: []identity.Device{{Name: "sin id", CertificateDER: []byte{5}}}}); err == nil {
			t.Fatal("Import of a device without an id succeeded")
		}
		if s.h.Imported() || s.id.EngineID() != ownID || len(s.devices.List()) != 0 {
			t.Fatalf("after the failure: imported %v, engine_id %s, devices %v", s.h.Imported(), s.id.EngineID(), devicesByCert(s.devices))
		}
		if storeFiles(t, dir)[HandoverFile] != "" {
			t.Error("the record stayed on disk")
		}
		if again := openStore(t, dir); again.h.Imported() || again.id.EngineID() != ownID {
			t.Fatalf("after a restart: imported %v, engine_id %s", again.h.Imported(), again.id.EngineID())
		}
	})
	t.Run("in memory", func(t *testing.T) {
		id, err := identity.LoadOrCreate(t.TempDir(), "engine")
		if err != nil {
			t.Fatal(err)
		}
		devices, _, err := identity.OpenDevices(t.TempDir(), nil)
		if err != nil {
			t.Fatal(err)
		}
		h, err := OpenHandover("", id, devices)
		if err != nil {
			t.Fatal(err)
		}
		ownID := id.EngineID()
		h.fail = func(name string) error {
			if name == "identity" {
				return errFail
			}
			return nil
		}
		key, cert := newAppKey(t)
		if _, err := h.Import(HandoverImport{Key: key, Cert: cert}); !errors.Is(err, errFail) {
			t.Fatalf("Import = %v", err)
		}
		if h.Imported() || id.EngineID() != ownID {
			t.Fatalf("after the failure: imported %v, engine_id %s", h.Imported(), id.EngineID())
		}
	})
}

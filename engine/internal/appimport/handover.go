// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"crypto/ecdsa"
	"crypto/x509"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/jsonfile"
)

// HandoverFile, in the engine's config directory next to KeyFile, records
// the identity the Mac app handed over (identity.import): the engine's
// identity from before the first
// import, the imported one and the app's devices. It holds private keys,
// so it is 0600 like identity.KeyFile. Its absence means the engine has
// its own identity.
const HandoverFile = "identity_handover.json"

// States of a hand-over record. Every change of the identity or the
// devices is written in the record first (importing) and done
// after, so that opening the store after an interruption finishes it: the
// engine ends with the identity of before and its devices, or the imported
// one and its devices, never a mix.
const (
	handoverImporting = "importing"
	handoverImported  = "imported"
)

type handoverRecord struct {
	State string `json:"state"`
	// Previous is the engine's identity before the first import, which
	// one that fails brings back.
	Previous pemPair `json:"previous"`
	// Imported is the app's identity.
	Imported pemPair `json:"imported"`
	// AppDevices are the app's devices of the import (ReplaceImported).
	AppDevices []identity.Device `json:"app_devices"`
}

// pemPair is a key and its certificate as identity.KeyFile and identity.CertFile hold them.
type pemPair struct {
	Key         string `json:"key"`
	Certificate string `json:"certificate"`
}

func pemPairOf(key *ecdsa.PrivateKey, cert *x509.Certificate) (pemPair, error) {
	k, c, err := identity.EncodePEM(key, cert)
	if err != nil {
		return pemPair{}, err
	}
	return pemPair{Key: string(k), Certificate: string(c)}, nil
}

func (p pemPair) parse() (*ecdsa.PrivateKey, *x509.Certificate, error) {
	return identity.DecodePEM([]byte(p.Key), []byte(p.Certificate))
}

// Handover is the hand-over of the Mac app's identity to the engine: it
// replaces the engine's Identity and the app's devices in its Devices. It is
// safe for concurrent use.
type Handover struct {
	mu      sync.Mutex
	path    string // "" for one in memory
	id      *identity.Identity
	devices *identity.Devices
	rec     *handoverRecord // nil: no identity handed over
	// step, in tests, is called after each step of a change; an error
	// stops the change there, as an interruption would (the engine dying):
	// it is not undone, and opening the store again finishes it.
	step func(name string) error
	// fail, in tests, is called after each step of a change too; an error
	// is a failure of that step, as a write that fails would be.
	fail func(name string) error
}

// interruption is an error of the step hook: the change stops there as if
// the engine had died, so Import leaves it for OpenHandover to finish.
type interruption struct{ err error }

func (e interruption) Error() string { return e.err.Error() }
func (e interruption) Unwrap() error { return e.err }

// OpenHandover reads the hand-over record of dir for the identity and
// devices loaded from it, finishing a change that was interrupted (the
// engine stopped in the middle of an import). dir "" keeps the
// record in memory.
func OpenHandover(dir string, id *identity.Identity, devices *identity.Devices) (*Handover, error) {
	h := &Handover{id: id, devices: devices}
	if dir == "" {
		return h, nil
	}
	h.path = filepath.Join(dir, HandoverFile)
	rec, err := jsonfile.Read[handoverRecord](h.path)
	if err != nil {
		return nil, fmt.Errorf("identity hand-over %s: %w", h.path, err)
	}
	h.rec = rec
	if rec == nil {
		return h, nil
	}
	switch rec.State {
	case handoverImported:
	case handoverImporting:
		err = h.finishImport()
	default:
		err = fmt.Errorf("unknown state %q", rec.State)
	}
	if err != nil {
		return nil, fmt.Errorf("identity hand-over %s: %w", h.path, err)
	}
	return h, nil
}

// Imported is whether the engine holds an identity handed over by the app.
func (h *Handover) Imported() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rec != nil
}

// HandoverImport is what identity.import hands over.
type HandoverImport struct {
	Key  *ecdsa.PrivateKey
	Cert *x509.Certificate
	// AppDevices are the app's devices (ParseAppTrustedDevices): they
	// replace those of an earlier import (ReplaceImported). Empty imports
	// none.
	AppDevices []identity.Device
}

// HandoverResult is what an import changed.
type HandoverResult struct {
	// Added is how many devices were not trusted before.
	Added int
}

// Import makes the app's key and certificate the engine's identity and
// trusts the app's devices, after writing them in the record (with the
// identity of before the first import). An import
// that is interrupted (the engine dies) is finished the next time the store
// is opened. One that fails (an error returned) is undone: the engine keeps
// the identity, devices and record it had before, so neither Imported nor
// the next start take it for handed over.
func (h *Handover) Import(in HandoverImport) (HandoverResult, error) {
	if !identity.SamePublicKey(in.Cert, in.Key) {
		return HandoverResult{}, errors.New("identity: the certificate is not the key's")
	}
	imported, err := pemPairOf(in.Key, in.Cert)
	if err != nil {
		return HandoverResult{}, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	rec := &handoverRecord{
		State:      handoverImporting,
		Imported:   imported,
		AppDevices: cloneDevices(in.AppDevices),
	}
	if h.rec != nil {
		rec.Previous = h.rec.Previous
	} else {
		if rec.Previous, err = pemPairOf(h.id.Current()); err != nil {
			return HandoverResult{}, err
		}
	}
	// The record is written atomically: if it fails, nothing changed.
	if err := h.write(rec); err != nil {
		return HandoverResult{}, err
	}
	prev := h.rec
	h.rec = rec
	var res HandoverResult
	err = h.stepDone("recorded")
	if err == nil {
		res.Added, err = h.applyImport()
	}
	if err != nil {
		if errors.As(err, new(interruption)) {
			return HandoverResult{}, err
		}
		if uerr := h.restore(prev); uerr != nil {
			return HandoverResult{}, errors.Join(err, fmt.Errorf("identity: undoing the failed import (the next start finishes it): %w", uerr))
		}
		return HandoverResult{}, err
	}
	return res, nil
}

// restore puts back the state a change recorded in h.rec found: prev's
// identity and devices (an import), or without one the engine's own
// identity and devices, and prev's record or none. Every step can be
// repeated. If one fails, h.rec stays the change's, which the next start
// finishes, so the engine never starts with a mix.
func (h *Handover) restore(prev *handoverRecord) error {
	before := h.rec.Previous
	var devices []identity.Device
	if prev != nil {
		before = prev.Imported
		devices = prev.AppDevices
	}
	key, cert, err := before.parse()
	if err != nil {
		return fmt.Errorf("identity of before: %w", err)
	}
	if _, err := h.devices.ReplaceImported(devices); err != nil {
		return err
	}
	if err := h.id.Replace(key, cert); err != nil {
		return err
	}
	if prev != nil {
		if err := h.write(prev); err != nil {
			return err
		}
	} else if err := h.remove(); err != nil {
		return err
	}
	h.rec = prev
	return nil
}

// finishImport finishes an import recorded in h.rec.
func (h *Handover) finishImport() error {
	_, err := h.applyImport()
	return err
}

// applyImport makes h.rec's import real (every step can be repeated) and
// marks it done.
func (h *Handover) applyImport() (added int, err error) {
	rec := h.rec
	key, cert, err := rec.Imported.parse()
	if err != nil {
		return 0, fmt.Errorf("imported identity: %w", err)
	}
	if added, err = h.devices.ReplaceImported(rec.AppDevices); err != nil {
		return 0, err
	}
	if err := h.stepDone("app devices"); err != nil {
		return 0, err
	}
	if err := h.id.Replace(key, cert); err != nil {
		return 0, err
	}
	if err := h.stepDone("identity"); err != nil {
		return 0, err
	}
	done := *rec
	done.State = handoverImported
	if err := h.write(&done); err != nil {
		return 0, err
	}
	h.rec = &done
	return added, nil
}

func (h *Handover) write(rec *handoverRecord) error {
	if h.path == "" {
		return nil
	}
	return jsonfile.Write(h.path, rec)
}

// remove deletes the record: the engine has its own identity.
func (h *Handover) remove() error {
	if h.path == "" {
		return nil
	}
	if err := os.Remove(h.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// stepDone calls the tests' hooks after the step name of a change.
func (h *Handover) stepDone(name string) error {
	if h.fail != nil {
		if err := h.fail(name); err != nil {
			return err
		}
	}
	if h.step != nil {
		if err := h.step(name); err != nil {
			return interruption{err}
		}
	}
	return nil
}

func cloneDevices(in []identity.Device) []identity.Device {
	if in == nil {
		return nil
	}
	out := make([]identity.Device, len(in))
	for i, d := range in {
		out[i] = d.Clone()
	}
	return out
}

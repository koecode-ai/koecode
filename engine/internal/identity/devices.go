// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package identity

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"sort"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/jsonfile"
)

// DevicesFile is the trusted-devices store, in the engine's config directory.
const DevicesFile = "trusted_devices.json"

// DevicesLockFile, next to DevicesFile, is locked (flock) around every
// change of the store.
const DevicesLockFile = "trusted_devices.lock"

// Device is a paired device, trusted by its client certificate.
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// CertificateDER is the device's certificate in DER (base64 in JSON).
	CertificateDER []byte `json:"certificate_der"`
	// Kind is what the device said it was, if known (`ios`, `android`, `mac`…).
	Kind       string     `json:"kind,omitempty"`
	AddedAt    time.Time  `json:"added_at"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	// Source is where the device comes from: SourceApp for one the Mac app
	// handed over (identity.import with its trusted_devices.json), "" for
	// one paired with the engine (and every device of older files).
	Source string `json:"source,omitempty"`
	// NodeKey is the device's Tailcat node key (key.NodePublic text,
	// "nodekey:…"): the tunnel admits it when the pairing window is
	// closed. At most one device has a given key; "" is none.
	NodeKey string `json:"node_key,omitempty"`
}

// SourceApp is the Source of a device handed over by the Mac app.
const SourceApp = "app"

type devicesFile struct {
	Devices []Device `json:"devices"`
	// Displaced are the engine's own devices that ReplaceImported set aside
	// because a device of the app has the same certificate or id. They come
	// back as soon as no device of the app has it any more (a later
	// import).
	Displaced []Device `json:"displaced,omitempty"`
}

// Devices is the store of trusted devices. It is safe for concurrent use,
// also by several processes on one directory: each change holds
// DevicesLockFile and applies to the store as it is on disk.
type Devices struct {
	file *jsonfile.File[devicesFile]
	now  func() time.Time

	onChange atomic.Pointer[func()]
}

// OnChange sets fn to run after each change this store makes (pairing,
// a node key, a removal, a hand-over), outside the store's lock; nil
// clears it.
func (d *Devices) OnChange(fn func()) {
	if fn == nil {
		d.onChange.Store(nil)
		return
	}
	d.onChange.Store(&fn)
}

// changed runs the OnChange hook.
func (d *Devices) changed() {
	if fn := d.onChange.Load(); fn != nil {
		(*fn)()
	}
}

// ErrNodeKeyTaken is SetNodeKey's error when another device has the key.
var ErrNodeKeyTaken = errors.New("identity: the node key belongs to another device")

// ErrNoDevice is SetNodeKey's error when no device has the id.
var ErrNoDevice = errors.New("identity: no such device")

// OpenDevices loads the store from dir. A file that cannot be parsed is
// renamed to trusted_devices.corrupt-<date>.json and the store starts empty
// (no device is trusted); recovered is then that path.
func OpenDevices(dir string, now func() time.Time) (d *Devices, recovered string, err error) {
	if now == nil {
		now = time.Now
	}
	f, recovered, err := jsonfile.Open(filepath.Join(dir, DevicesFile), jsonfile.Options[devicesFile]{
		LockPath: filepath.Join(dir, DevicesLockFile),
		Now:      now,
	})
	if err != nil {
		return nil, "", err
	}
	return &Devices{file: f, now: now}, recovered, nil
}

// Path is the store's file.
func (d *Devices) Path() string { return d.file.Path() }

// List returns the devices, oldest first.
func (d *Devices) List() []Device {
	out := d.file.Snapshot().Devices
	if out == nil {
		out = []Device{}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].AddedAt.Before(out[j].AddedAt) })
	return out
}

// Get returns the device with id.
func (d *Devices) Get(id string) (Device, bool) {
	return d.find(func(dev *Device) bool { return dev.ID == id })
}

// Lookup returns the device whose certificate is der.
func (d *Devices) Lookup(der []byte) (Device, bool) {
	if len(der) == 0 {
		return Device{}, false
	}
	return d.find(func(dev *Device) bool { return bytes.Equal(dev.CertificateDER, der) })
}

func (d *Devices) find(match func(*Device) bool) (found Device, ok bool) {
	d.file.View(func(f *devicesFile) {
		for i := range f.Devices {
			if match(&f.Devices[i]) {
				found, ok = f.Devices[i].Clone(), true
				return
			}
		}
	})
	return found, ok
}

// Add trusts a newly paired device and returns it with its new id. A device
// already stored with the same certificate is replaced.
func (d *Devices) Add(name string, der []byte, kind string) (Device, error) {
	return d.AddWithNodeKey(name, der, kind, "")
}

// AddWithNodeKey is Add for a device that paired through the Tailcat
// tunnel with nodeKey: the device gets that key, which leaves any other
// device that had it (the tunnel proved the new device holds it).
func (d *Devices) AddWithNodeKey(name string, der []byte, kind, nodeKey string) (Device, error) {
	if len(der) == 0 {
		return Device{}, errors.New("identity: device without a certificate")
	}
	dev := Device{
		ID:             ids.UpperUUID(),
		Name:           name,
		CertificateDER: bytes.Clone(der),
		Kind:           kind,
		AddedAt:        d.now().UTC(),
		NodeKey:        nodeKey,
	}
	err := d.file.Update(func(f *devicesFile) error {
		f.Devices = slices.DeleteFunc(f.Devices, func(old Device) bool { return bytes.Equal(old.CertificateDER, der) })
		if nodeKey != "" {
			for i := range f.Devices {
				if f.Devices[i].NodeKey == nodeKey {
					f.Devices[i].NodeKey = ""
				}
			}
		}
		f.Devices = append(f.Devices, dev.Clone())
		return nil
	})
	if err != nil {
		return Device{}, err
	}
	d.changed()
	return dev, nil
}

// SetNodeKey gives the device with id the Tailcat node key nodeKey,
// replacing the one it had. It fails with ErrNoDevice when there is no
// such device and with ErrNodeKeyTaken when another device has the key
// (that one keeps it). Checked and saved under the store's lock.
func (d *Devices) SetNodeKey(id, nodeKey string) (Device, error) {
	var dev Device
	err := d.file.Update(func(f *devicesFile) error {
		i := indexByID(f.Devices, id)
		if i < 0 {
			return ErrNoDevice
		}
		if nodeKey != "" && slices.ContainsFunc(f.Devices, func(o Device) bool { return o.ID != id && o.NodeKey == nodeKey }) {
			return ErrNodeKeyTaken
		}
		dev = f.Devices[i].Clone()
		if dev.NodeKey == nodeKey {
			return jsonfile.ErrUnchanged
		}
		f.Devices[i].NodeKey = nodeKey
		dev.NodeKey = nodeKey
		return nil
	})
	if err != nil {
		return Device{}, err
	}
	d.changed()
	return dev, nil
}

// NodeKeys maps the node key of every device that has one to its id.
func (d *Devices) NodeKeys() map[string]string {
	out := map[string]string{}
	d.file.View(func(f *devicesFile) {
		for _, dev := range f.Devices {
			if dev.NodeKey != "" {
				out[dev.NodeKey] = dev.ID
			}
		}
	})
	return out
}

// ReplaceImported makes imported the devices of the Mac app
// (identity.import with the app's trusted_devices.json, or nil for none): the devices of an earlier import go, the engine's own stay.
// A device of the app wins over one of the engine with the same certificate
// or the same id, which is set aside (Displaced) and comes back once no
// device of the app has its certificate or id. Within imported, a later
// device replaces an earlier one with its id or certificate. Applying the
// same list twice gives the same store, so it can be repeated after an
// interruption. It returns how many of imported were not trusted before
// (by certificate). Every device must have an id and a certificate.
func (d *Devices) ReplaceImported(imported []Device) (added int, err error) {
	var list []Device
	for _, dev := range imported {
		if len(dev.CertificateDER) == 0 || dev.ID == "" {
			return 0, errors.New("identity: imported device without an id or a certificate")
		}
		dev = dev.Clone()
		dev.Source = SourceApp
		list = slices.DeleteFunc(list, func(old Device) bool { return sameDevice(old, dev) })
		list = append(list, dev)
	}
	err = d.file.Update(func(f *devicesFile) error {
		added = 0
		for _, dev := range list {
			if !slices.ContainsFunc(f.Devices, func(old Device) bool { return bytes.Equal(old.CertificateDER, dev.CertificateDER) }) {
				added++
			}
		}
		// A device of the app keeps the node key it registered after an
		// earlier import (the app's file has none), unless another device
		// has it now.
		for i := range list {
			if list[i].NodeKey != "" {
				continue
			}
			j := slices.IndexFunc(f.Devices, func(old Device) bool {
				return old.Source == SourceApp && old.NodeKey != "" && sameDevice(old, list[i])
			})
			if j < 0 {
				continue
			}
			k := f.Devices[j].NodeKey
			if !slices.ContainsFunc(list, func(o Device) bool { return o.NodeKey == k }) {
				list[i].NodeKey = k
			}
		}
		// The engine's own devices, with those set aside before (with
		// their node keys).
		var own []Device
		for _, dev := range f.Devices {
			if dev.Source != SourceApp {
				own = append(own, dev)
			}
		}
		for _, dev := range f.Displaced {
			if !slices.ContainsFunc(own, func(o Device) bool { return sameDevice(o, dev) }) {
				own = append(own, dev)
			}
		}
		var kept, displaced []Device
		for _, dev := range own {
			if slices.ContainsFunc(list, func(app Device) bool { return sameDevice(app, dev) }) {
				displaced = append(displaced, dev)
			} else {
				kept = append(kept, dev)
			}
		}
		// A key is the first device's: an imported one that brought a
		// key some engine device has loses it.
		for i := range list {
			if k := list[i].NodeKey; k != "" && slices.ContainsFunc(kept, func(o Device) bool { return o.NodeKey == k }) {
				list[i].NodeKey = ""
			}
		}
		f.Devices = append(kept, list...)
		f.Displaced = displaced
		return nil
	})
	if err != nil {
		return 0, err
	}
	d.changed()
	return added, nil
}

// sameDevice is whether a and b have the same id or the same certificate.
func sameDevice(a, b Device) bool {
	return a.ID == b.ID || bytes.Equal(a.CertificateDER, b.CertificateDER)
}

// Remove forgets the device with id and returns it.
func (d *Devices) Remove(id string) (removed Device, ok bool, err error) {
	err = d.file.Update(func(f *devicesFile) error {
		i := indexByID(f.Devices, id)
		if i < 0 {
			return jsonfile.ErrUnchanged
		}
		removed, ok = f.Devices[i], true
		f.Devices = slices.Delete(f.Devices, i, i+1)
		return nil
	})
	if err != nil {
		return Device{}, false, err
	}
	if ok {
		d.changed()
	}
	return removed, ok, nil
}

// Touch records that the device with id just connected.
func (d *Devices) Touch(id string) error {
	return d.file.Update(func(f *devicesFile) error {
		i := indexByID(f.Devices, id)
		if i < 0 {
			return jsonfile.ErrUnchanged
		}
		t := d.now().UTC()
		f.Devices[i].LastSeenAt = &t
		return nil
	})
}

func indexByID(devices []Device, id string) int {
	return slices.IndexFunc(devices, func(dev Device) bool { return dev.ID == id })
}

// Clone is a copy of d that shares nothing with it.
func (d Device) Clone() Device {
	d.CertificateDER = bytes.Clone(d.CertificateDER)
	if d.LastSeenAt != nil {
		t := *d.LastSeenAt
		d.LastSeenAt = &t
	}
	return d
}

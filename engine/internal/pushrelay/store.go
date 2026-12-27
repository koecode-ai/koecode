// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"path/filepath"
	"slices"
	"time"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/signed"
)

// DirName is the relay's folder in the engine's state folder.
const DirName = "push"

// StateFile is the file of the registrations, in DirName (0600, written
// atomically by jsonfile). It holds the devices' tokens and auth secrets:
// nothing of it is ever logged.
const StateFile = "relay.json"

// maxSent bounds the alerts remembered: a safeguard, as every alert sent is
// withdrawn once it is no longer in force, and Sent holds only those that
// are.
const maxSent = 500

// registration is what a device registered (apns or fcm), and the permit
// the relay gave for it.
type registration struct {
	// Platform is the relay's platform (apns, fcm); a file of before apns
	// has none, which is fcm. Environment is the relay's APNs environment
	// (sandbox, production), empty for fcm.
	Platform    string `json:"platform,omitempty"`
	Environment string `json:"environment,omitempty"`
	Token       string `json:"token"`
	P256dh      string `json:"p256dh"`
	Auth        string `json:"auth"`
	// Permit is the relay's permit the device gave with this registration,
	// exactly as it came (standard base64 in the file, so it is never
	// re-serialized); empty when it gave none or the relay refused it. A
	// file of before keeps the permit the engine got itself, used until the
	// relay refuses it or the device registers again.
	Permit []byte `json:"permit,omitempty"`
	// At is when the device registered last (Unix ms).
	At int64 `json:"at"`
}

// sentAlert is an alert sent (Alert.id), with the devices it reached, to
// withdraw it from them when it is no longer in force. Its presence is what
// keeps Post from sending it again.
type sentAlert struct {
	ID      string   `json:"id"`
	Devices []string `json:"devices"`
	At      int64    `json:"at"` // Unix ms
}

type state struct {
	Devices map[string]*registration `json:"devices,omitempty"`
	Sent    []sentAlert              `json:"sent,omitempty"`
}

// destination is where the relay pushes a permit's alerts.
type destination struct {
	Platform    string
	Environment string
	Token       string
}

// dest is r's destination; a registration without a platform is fcm.
func (r *registration) dest() destination {
	p := r.Platform
	if p == "" {
		p = platformFCM
	}
	return destination{Platform: p, Environment: r.Environment, Token: r.Token}
}

func openState(dir string, now func() time.Time) (*jsonfile.File[state], string, error) {
	return jsonfile.Open(filepath.Join(dir, StateFile), jsonfile.Options[state]{Now: now})
}

// sent is the index of the alert id in Sent, -1 when it is not there.
func (s *state) sent(id string) int {
	return slices.IndexFunc(s.Sent, func(a sentAlert) bool { return a.ID == id })
}

// cap drops the oldest sent alerts beyond maxSent.
func (s *state) cap() {
	if len(s.Sent) > maxSent {
		s.Sent = slices.Delete(s.Sent, 0, len(s.Sent)-maxSent)
	}
}

// provider is the KoeWire provider r registered with.
func (r *registration) provider() koewire.PushProvider {
	if r.dest().Platform == platformAPNs {
		return koewire.PushProviderApns
	}
	return koewire.PushProviderFcm
}

// environment is the KoeWire environment of an apns registration; empty for
// fcm.
func (r *registration) environment() koewire.ApnsEnvironment {
	env, _ := signed.KoeWireAPNsEnvironment(r.Environment)
	return koewire.ApnsEnvironment(env)
}

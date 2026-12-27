// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/ids"
)

// ParseAppTrustedDevices reads the Mac app's trusted_devices.json as the app
// writes it: a JSON array of CertificateService.TrustedDevice (Swift,
// apple/Shared/Services/CertificateService.swift) encoded by a default
// JSONEncoder, so each element is
//
//	{"id": "<UUID, upper case>", "name": "…",
//	 "certificateDER": "<base64>", "addedAt": <seconds since 2001-01-01 UTC>}
//
// It returns them as the engine's devices (Source identity.SourceApp, the id in
// upper case, no Kind and no LastSeenAt), every certificate checked to be
// an X.509 certificate. A device whose id or certificate comes again later
// in the file is replaced by the later one, as the app's addTrustedDevice
// does. Anything that does not read is an error naming the device and the
// field.
func ParseAppTrustedDevices(data []byte) ([]identity.Device, error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("trusted devices: not a JSON array: %w", err)
	}
	out := make([]identity.Device, 0, len(raw))
	for i, r := range raw {
		dev, err := parseAppDevice(r)
		if err != nil {
			return nil, fmt.Errorf("trusted devices: device %d%s: %w", i, appDeviceLabel(r), err)
		}
		out = slices.DeleteFunc(out, func(old identity.Device) bool {
			return old.ID == dev.ID || bytes.Equal(old.CertificateDER, dev.CertificateDER)
		})
		out = append(out, dev)
	}
	return out, nil
}

// appDeviceLabel is « (id)» of an element, when it has an id to show.
func appDeviceLabel(r json.RawMessage) string {
	var v struct {
		ID   any `json:"id"`
		Name any `json:"name"`
	}
	if json.Unmarshal(r, &v) != nil {
		return ""
	}
	if s, ok := v.ID.(string); ok && s != "" {
		return " (" + s + ")"
	}
	if s, ok := v.Name.(string); ok && s != "" {
		return fmt.Sprintf(" (%q)", s)
	}
	return ""
}

func parseAppDevice(r json.RawMessage) (identity.Device, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(r, &fields); err != nil || fields == nil {
		return identity.Device{}, errors.New("not a JSON object")
	}
	str := func(name string) (string, error) {
		v, ok := fields[name]
		if !ok {
			return "", fmt.Errorf("%s is missing", name)
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return "", fmt.Errorf("%s is not a string", name)
		}
		return s, nil
	}
	id, err := str("id")
	if err != nil {
		return identity.Device{}, err
	}
	if !ids.IsUUID(id) {
		return identity.Device{}, fmt.Errorf("id %q is not a UUID", id)
	}
	name, err := str("name")
	if err != nil {
		return identity.Device{}, err
	}
	b64, err := str("certificateDER")
	if err != nil {
		return identity.Device{}, err
	}
	der, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return identity.Device{}, fmt.Errorf("certificateDER is not base64: %w", err)
	}
	if len(der) == 0 {
		return identity.Device{}, errors.New("certificateDER is empty")
	}
	if _, err := x509.ParseCertificate(der); err != nil {
		return identity.Device{}, fmt.Errorf("certificateDER: %w", err)
	}
	v, ok := fields["addedAt"]
	if !ok {
		return identity.Device{}, errors.New("addedAt is missing")
	}
	var secs float64
	if err := json.Unmarshal(v, &secs); err != nil {
		return identity.Device{}, errors.New("addedAt is not a number")
	}
	if math.Abs(secs) > MaxDateSeconds {
		return identity.Device{}, fmt.Errorf("addedAt %g is out of range", secs)
	}
	return identity.Device{
		ID:             strings.ToUpper(id),
		Name:           name,
		CertificateDER: der,
		AddedAt:        Date(secs),
		Source:         identity.SourceApp,
	}, nil
}

// ParseAppIdentity reads an identity handed over by the Mac app
// (identity.import): a P-256 key in ANSI X9.63 form (04 || X || Y || D, as
// SecKeyCopyExternalRepresentation and CryptoKit give it) and its X.509
// certificate in DER. It fails unless both can be read and the certificate
// is the key's.
func ParseAppIdentity(x963, certDER []byte) (*ecdsa.PrivateKey, *x509.Certificate, error) {
	const coord = 32
	if len(x963) != 1+3*coord || x963[0] != 4 {
		return nil, nil, fmt.Errorf("private key: %d bytes, want an X9.63 P-256 key (97 bytes starting with 04)", len(x963))
	}
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), x963[1+2*coord:])
	if err != nil {
		return nil, nil, fmt.Errorf("private key: %w", err)
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), x963[:1+2*coord])
	if err != nil {
		return nil, nil, fmt.Errorf("private key: %w", err)
	}
	if !pub.Equal(&key.PublicKey) {
		return nil, nil, errors.New("private key: its public point is not its scalar's")
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, nil, fmt.Errorf("certificate: %w", err)
	}
	if !identity.SamePublicKey(cert, key) {
		return nil, nil, errors.New("the certificate is not the key's")
	}
	return key, cert, nil
}

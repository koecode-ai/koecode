// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strconv"

	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

// SettingsFile is the remote access part of the engine's configuration, in
// its config directory (Dirs.Config).
const SettingsFile = "remote.json"

// Settings is SettingsFile. A missing file is the default: remote access on,
// through the engine's relay map (Config.Relays: KoeCode's,
// tailcatnet.DefaultDERPMapURL), running only while a device is paired or
// pairing (Service).
type Settings struct {
	// Enabled is the user's setting (remote.set); nil is on by default.
	Enabled   *bool                `json:"enabled,omitempty"`
	Relay     *koewire.Relay       `json:"relay,omitempty"`
	RelayForm tailcatnet.RelayForm `json:"relay_form,omitempty"`
	// Legacy map, including a map at the root of an HTTPS origin.
	DERPMapURL string `json:"derp_map_url,omitempty"`
}

func ownRelay(url string) *koewire.Relay {
	return &koewire.Relay{Kind: koewire.RelayKindOwn, URL: &url}
}

func cloneRelay(relay *koewire.Relay) *koewire.Relay {
	r := *relay
	if r.URL != nil {
		r.URL = new(*r.URL)
	}
	return &r
}

func (s Settings) relay() *koewire.Relay {
	if s.Relay != nil {
		return cloneRelay(s.Relay)
	}
	if s.DERPMapURL != "" {
		return ownRelay(s.DERPMapURL)
	}
	return &koewire.Relay{Kind: koewire.RelayKindKoecode}
}

func (s Settings) form() tailcatnet.RelayForm {
	if s.Relay == nil && s.DERPMapURL != "" {
		return tailcatnet.RelayMapURL
	}
	return s.RelayForm
}

func validRelay(r *koewire.Relay, form tailcatnet.RelayForm) bool {
	switch r.Kind {
	case koewire.RelayKindOwn:
		return r.URL != nil && (tailcatnet.RelaySource{URL: *r.URL, Form: form}).Validate() == nil
	case koewire.RelayKindNone, koewire.RelayKindKoecode:
		return r.URL == nil && form == ""
	}
	return false
}

// A command-line override never becomes part of a settings write.
func (cfg Config) fixedRelay() *koewire.Relay {
	if cfg.Region != nil {
		if len(cfg.Region.Nodes) == 0 {
			return &koewire.Relay{Kind: koewire.RelayKindOwn}
		}
		n := cfg.Region.Nodes[0]
		host := n.HostName
		if n.DERPPort != 0 {
			host = net.JoinHostPort(host, strconv.Itoa(n.DERPPort))
		} else if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
			host = "[" + host + "]"
		}
		return ownRelay((&url.URL{Scheme: "https", Host: host}).String())
	}
	if cfg.DERPMapURL != "" {
		if (tailcatnet.RelaySource{URL: cfg.DERPMapURL, Form: tailcatnet.RelayMapURL}).Validate() != nil {
			// A malformed flag fails at start. Never echo it to clients.
			return &koewire.Relay{Kind: koewire.RelayKindOwn}
		}
		return ownRelay(cfg.DERPMapURL)
	}
	return nil
}

// Reject null settings and null relay fields as well as unknown choices.
// Treating them as absent could silently select the default network.
func (s *Settings) UnmarshalJSON(data []byte) error {
	type settings Settings
	var v settings
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &v) != nil || json.Unmarshal(data, &fields) != nil || fields == nil ||
		(fields["relay"] != nil && v.Relay == nil) || !validRelay(Settings(v).relay(), Settings(v).form()) {
		return errors.New("invalid remote settings")
	}
	*s = Settings(v)
	return nil
}

// On reports whether remote access is on.
func (s Settings) On() bool { return s.Enabled == nil || *s.Enabled }

// ReadSettings reads SettingsFile in configDir; a missing file is the
// default settings.
func ReadSettings(configDir string) (Settings, error) {
	p, err := jsonfile.Read[Settings](filepath.Join(configDir, SettingsFile))
	if err != nil {
		return Settings{}, fmt.Errorf("%s: %w", SettingsFile, err)
	}
	if p == nil {
		return Settings{}, nil
	}
	return *p, nil
}

// SaveEnabled stores the setting in configDir's SettingsFile, keeping its
// other settings, atomically.
func SaveEnabled(configDir string, enabled bool) error {
	return change(configDir, func(s *Settings) error { s.Enabled = &enabled; return nil })
}

func (s Settings) save(configDir string) error {
	return change(configDir, func(saved *Settings) error { *saved = s; return nil })
}

// change replaces a damaged file, keeping a copy: the user's choice is what
// counts. One that cannot be read is an error.
func change(configDir string, fn func(*Settings) error) error {
	_, _, err := jsonfile.Change(filepath.Join(configDir, SettingsFile), fn)
	return err
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package client is `koecode client`: a test client
// that connects to an engine by its local socket or by TCP with mTLS, pairs
// with it, lists and creates sessions, sends prompts, answers permissions
// and questions and attaches to terminals.
//
// It keeps its own configuration in a koecode-client folder, apart from the
// engine's data: its identity (a P-256 client certificate, as the apps make
// theirs) and the engines it paired with.
//
// Its texts are in English and not localized: it is a development tool.
package client

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/platform"
)

// DirName is the client's configuration folder inside the user's
// configuration directory.
const DirName = "koecode-client"

// EnvConfigDir overrides the configuration folder (tests, several clients
// on one machine).
const EnvConfigDir = "KOECODE_CLIENT_DIR"

// Files in the configuration folder.
const (
	certFile    = "client.crt"
	keyFile     = "client.key"
	enginesFile = "engines.json"
)

// DefaultConfigDir is $KOECODE_CLIENT_DIR, or koecode-client in the user's
// configuration directory (~/Library/Application Support on macOS,
// $XDG_CONFIG_HOME or ~/.config on Linux).
func DefaultConfigDir() (string, error) {
	if d := os.Getenv(EnvConfigDir); d != "" {
		return filepath.Abs(d)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, DirName), nil
}

// Engine is an engine this client paired with.
type Engine struct {
	// Name the engine gave in its pairing link or pairing_success.
	Name string `json:"name"`
	// EngineID is the engine's stable id (from its auth_status).
	EngineID string `json:"engine_id"`
	// FP is the SHA-256 of the engine's public key (SPKI), in hex: the
	// engine's certificate is pinned by it.
	FP string `json:"fp"`
	// Hosts are the addresses the engine can be reached at, the one that
	// worked first.
	Hosts []string `json:"hosts"`
	Port  int      `json:"port"`
	// Tailcat is the engine's Tailcat address (tc), when it has remote
	// access: a bearer secret, kept in this folder (0700) only. The
	// engine is tried through it as well (Options.NodeKey).
	Tailcat string `json:"tc,omitempty"`
	// DeviceID is the id the engine gave this client.
	DeviceID string    `json:"device_id"`
	PairedAt time.Time `json:"paired_at"`
}

// Addrs are the engine's host:port addresses, in order.
func (e Engine) Addrs() []string { return pairlink.Addrs(e.Hosts, e.Port) }

// Config is the client's configuration folder.
type Config struct {
	Dir string
	// DERPMapURL is the relay map of the Tailcat addresses this client
	// dials that carry only their region's id: the machine's own remote
	// access setting (remote.Settings.DERPMapURL), "" for Tailcat's
	// default.
	DERPMapURL string

	mu sync.Mutex
}

// OpenConfig opens (and creates, mode 0700) the configuration folder.
func OpenConfig(dir string) (*Config, error) {
	if dir == "" {
		d, err := DefaultConfigDir()
		if err != nil {
			return nil, fmt.Errorf("cannot find the configuration folder: %w", err)
		}
		dir = d
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	// It holds the client's private key: only its owner reads it.
	if err := platform.EnsureDir(dir); err != nil {
		return nil, err
	}
	return &Config{Dir: dir}, nil
}

// Identity is the client's certificate, made on first use and kept in
// client.crt and client.key (mode 0600).
func (c *Config) Identity(deviceName string) (tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if deviceName == "" {
		deviceName = DefaultDeviceName()
	}
	id, err := identity.LoadOrCreateFiles(filepath.Join(c.Dir, keyFile), filepath.Join(c.Dir, certFile), deviceName)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("client identity in %s: %w", c.Dir, err)
	}
	return id.TLSCertificate(), nil
}

// DefaultDeviceName is the name this client pairs with: koecode-client on
// the host's name.
func DefaultDeviceName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "koecode client"
	}
	h, _, _ = strings.Cut(h, ".")
	return "koecode client (" + h + ")"
}

type enginesDoc struct {
	Engines []Engine `json:"engines"`
}

// Engines are the paired engines, in pairing order.
func (c *Config) Engines() ([]Engine, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.engines()
}

func (c *Config) engines() ([]Engine, error) {
	doc, err := jsonfile.Read[enginesDoc](filepath.Join(c.Dir, enginesFile))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", enginesFile, err)
	}
	if doc == nil {
		return nil, nil
	}
	return doc.Engines, nil
}

// SaveEngine adds an engine, or replaces the one with the same engine_id.
func (c *Config) SaveEngine(e Engine) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	list, err := c.engines()
	if err != nil {
		return err
	}
	replaced := false
	for i := range list {
		if list[i].EngineID == e.EngineID {
			list[i] = e
			replaced = true
		}
	}
	if !replaced {
		list = append(list, e)
	}
	return c.writeEngines(list)
}

func (c *Config) writeEngines(list []Engine) error {
	if list == nil {
		list = []Engine{}
	}
	return jsonfile.Write(filepath.Join(c.Dir, enginesFile), enginesDoc{Engines: list})
}

// FindEngine resolves --engine: an engine's name, its engine_id (or a
// unique prefix of it), or one of its host:port addresses. A host:port no
// paired engine has is accepted when exactly one engine is paired (the
// engine moved), and is put first in its addresses.
func (c *Config) FindEngine(ref string) (Engine, error) {
	list, err := c.Engines()
	if err != nil {
		return Engine{}, err
	}
	if len(list) == 0 {
		return Engine{}, errors.New("no engine paired yet: run `koecode client pair` first")
	}
	var byName, byPrefix []Engine
	for _, e := range list {
		switch {
		case strings.EqualFold(e.EngineID, ref):
			return e, nil
		case strings.EqualFold(e.Name, ref):
			byName = append(byName, e)
		case strings.HasPrefix(strings.ToLower(e.EngineID), strings.ToLower(ref)):
			byPrefix = append(byPrefix, e)
		}
		for _, a := range e.Addrs() {
			if a == ref {
				return e, nil
			}
		}
	}
	if len(byName) == 1 {
		return byName[0], nil
	}
	if len(byName) > 1 {
		return Engine{}, fmt.Errorf("several engines are named %q: use the engine_id", ref)
	}
	if len(byPrefix) == 1 {
		return byPrefix[0], nil
	}
	if host, port, err := net.SplitHostPort(ref); err == nil {
		if len(list) == 1 {
			e := list[0]
			p, err := strconv.Atoi(port)
			if err != nil {
				return Engine{}, fmt.Errorf("bad port in %q", ref)
			}
			e.Hosts = append([]string{host}, e.Hosts...)
			e.Port = p
			return e, nil
		}
		return Engine{}, fmt.Errorf("no paired engine at %s", ref)
	}
	return Engine{}, fmt.Errorf("no paired engine matches %q", ref)
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package tailcatnet makes the engine reachable through Tailcat
// (github.com/tailscale/tailcat): WireGuard over Tailscale's data plane,
// direct UDP when NAT traversal works and a DERP relay when it does not,
// with no Tailscale account or control plane. A device reaches the engine's
// TLS port from anywhere with the engine's Tailcat address, which the
// pairing link carries (pairlink.Link.Tailcat).
//
// Tailcat only carries bytes. What arrives is served with the TCP port's
// TLS and admission (transport.Server.WrapTLS): the device is still trusted
// by its client certificate, and the engine by its pinned SPKI.
package tailcatnet

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/tailscale/tailcat"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/platform"
)

// KeyFile is the node key, pre-shared key and relay region in the engine's
// state folder (0600): with them the address stays the same across
// restarts, so devices paired before keep reaching the engine.
const KeyFile = "tailcat.json"

// DefaultDERPMapURL points to KoeCode's relay map. The engine
// picks its region from this map unless
// told otherwise (KoeCodeRelays). The version in the name changes when a
// region is retired: an engine picks its region once per map URL.
const DefaultDERPMapURL = "https://koecode.ai/relays/derpmap-v1.json"

// RelayMap is a relay (DERP) map a start picks its region from.
type RelayMap struct {
	// URL is where the map is fetched from.
	URL string
	// BuiltIn is the copy used when the fetch fails and the state folder
	// keeps no newer one (nil: none, the start fails).
	BuiltIn []byte
}

// KoeCodeRelays is KoeCode's own map with the copy the engine was built
// with: the map the engine's command gives remote access. Nothing picks it
// by default, so a start (a test's too) reaches a public map only when its
// caller names it.
func KoeCodeRelays() RelayMap { return RelayMap{URL: DefaultDERPMapURL, BuiltIn: embeddedMap} }

// Config is what Start needs.
type Config struct {
	// StateDir holds KeyFile.
	StateDir string
	// Port is the port inside the tunnel (the engine's TLS port).
	Port int
	// Own selects a verified HTTPS source in preference to Region and Map.
	Own *RelaySource
	// Region is a fixed relay of our own, used over Map.
	Region *tailcfg.DERPRegion
	// Map is the relay map the region is picked from when there is no
	// Region (KoeCodeRelays in the engine). With neither, Start fails with
	// ErrNoRelayMap and reaches no network.
	Map RelayMap
	// AllowClient decides which node keys may open the tunnel (nil: any
	// that knows the address).
	AllowClient func(key.NodePublic) bool
	// Logger gets Tailcat's own log at debug level, and one info line
	// when the region is picked again (discarded when nil). It never
	// receives the address or the keys.
	Logger *slog.Logger
}

// Node is the engine's Tailcat server and its listener.
type Node struct {
	srv    *tailcat.Server
	l      net.Listener
	addr   string
	region string
	log    *slog.Logger
}

// keys is KeyFile's content.
type keys struct {
	Node     key.NodePrivate      `json:"node_key"`
	PSK      tailcat.PresharedKey `json:"psk"`
	RegionID int                  `json:"region_id,omitempty"`
	// RegionCode is RegionID's code (ams, nyc…), for remote.status.
	RegionCode string `json:"region_code,omitempty"`
	// MapURL is the DERP map RegionID was picked from: with another map
	// the region is picked again (and the address changes).
	MapURL string `json:"derp_map_url,omitempty"`
}

// The failures of Start that the remote access service tells apart.
var (
	// ErrBadKeys: KeyFile is there but cannot be read; it is never
	// overwritten.
	ErrBadKeys = errors.New("tailcat: the keys file cannot be read")
	// ErrNoRelay: no relay of the map, or the fixed relay, answers.
	ErrNoRelay = errors.New("tailcat: no relay answers")
	// ErrNoRelayMap: the start was given neither a relay (Config.Region)
	// nor a relay map (Config.Map).
	ErrNoRelayMap = errors.New("tailcat: no relay and no relay map were given")
)

// MapError is a DERP map that could not be fetched from URL.
type MapError struct {
	URL string
	Err error
}

func (e *MapError) Error() string { return fmt.Sprintf("tailcat: DERP map %s: %v", e.URL, e.Err) }
func (e *MapError) Unwrap() error { return e.Err }

// Start loads (or makes) the engine's Tailcat keys, connects to the relay
// and listens on cfg.Port inside the tunnel.
func Start(ctx context.Context, cfg Config) (*Node, error) {
	k, err := loadKeys(filepath.Join(cfg.StateDir, KeyFile))
	if err != nil {
		return nil, err
	}
	p, err := prepare(ctx, cfg, k)
	if err != nil {
		return nil, err
	}
	return p.start(ctx, cfg, k)
}

// Start consumes this exact selection without fetching or picking again.
// The caller must wait for the previous listener using these keys to close.
// Only StateDir, Port, AllowClient and Logger are taken from cfg.
func (p *Selection) Start(ctx context.Context, cfg Config) (*Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	k, err := loadKeys(filepath.Join(cfg.StateDir, KeyFile))
	if err != nil {
		return nil, err
	}
	return p.start(ctx, cfg, k)
}

func (p *Selection) start(ctx context.Context, cfg Config, k keys) (*Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	region := p.region.Clone()
	regionCode := region.RegionCode
	if p.source.Form == RelayMapURL && (k.MapURL != p.source.URL || k.RegionID != int(region.RegionID)) {
		had, oldCode := k.RegionID != 0, k.RegionCode
		k.RegionID, k.RegionCode, k.MapURL = int(region.RegionID), regionCode, p.source.URL
		if err := saveRegion(ctx, filepath.Join(cfg.StateDir, KeyFile), k); err != nil {
			if errors.Is(err, errKeysChanged) || ctx.Err() != nil {
				return nil, fmt.Errorf("tailcat: %w", cmp.Or(ctx.Err(), err))
			}
			log.Warn("cannot save the Tailcat relay region", "err", err)
		}
		if had {
			log.Info("remote access: the relay region was picked again from the relay map, which changes the address",
				"old_region", oldCode, "new_region", regionCode)
		}
	}
	srv := &tailcat.Server{
		Key:          k.Node,
		PresharedKey: k.PSK,
		Region:       region,
		AllowClient:  cfg.AllowClient,
		Logf: func(format string, args ...any) {
			log.Debug("tailcat: " + fmt.Sprintf(format, args...))
		},
	}
	l, err := srv.Listen(ctx, "tcp", ":"+strconv.Itoa(cfg.Port))
	if err != nil {
		srv.Close()
		return nil, fmt.Errorf("tailcat: %w", err)
	}
	addr := string(srv.TailcatAddr())
	if p.compact {
		if compact, err := p.Address(addr); err == nil {
			addr = compact
		}
	}
	return &Node{srv: srv, l: l, addr: addr, region: regionCode, log: log}, nil
}

// keysMu is the one lock of the keys files (KeyFile and ClientKeyFile):
// Start reads and saves KeyFile, Rotate replaces it, and neither may undo
// the other.
var keysMu sync.Mutex

// errKeysChanged: KeyFile has other keys than those a start read.
var errKeysChanged = errors.New("the keys changed while the relay region was picked")

// saveRegion saves the relay region a start picked in k, unless the start
// was cancelled or the file has other keys by now (a rotation): saving then
// would bring the old address back.
func saveRegion(ctx context.Context, path string, k keys) error {
	keysMu.Lock()
	defer keysMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	cur, err := readKeys(path)
	if err != nil {
		return err
	}
	if !cur.Node.Equal(k.Node) || cur.PSK != k.PSK {
		return errKeysChanged
	}
	return saveKeys(path, k)
}

// loadKeys reads path, or makes new keys and saves them there.
func loadKeys(path string) (keys, error) {
	keysMu.Lock()
	defer keysMu.Unlock()
	k, err := readKeys(path)
	if errors.Is(err, os.ErrNotExist) {
		k = keys{Node: key.NewNode(), PSK: tailcat.NewPresharedKey()}
		return k, saveKeys(path, k)
	}
	return k, err
}

// readKeys reads path; an error wraps os.ErrNotExist when there is none.
func readKeys(path string) (keys, error) {
	var k keys
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &k); err != nil {
			return keys{}, fmt.Errorf("%w: %s: %v", ErrBadKeys, filepath.Base(path), err)
		}
		if k.Node.IsZero() || k.PSK.IsZero() {
			return keys{}, fmt.Errorf("%w: %s has no keys", ErrBadKeys, filepath.Base(path))
		}
		return k, nil
	case errors.Is(err, os.ErrNotExist):
		return keys{}, err
	default:
		return keys{}, fmt.Errorf("%w: %v", ErrBadKeys, err)
	}
}

// Rotate makes a new node key and pre-shared key in stateDir's KeyFile,
// which gives the engine a new address: the old one leads nowhere once the
// node that used it is closed. The relay region stays: the next start
// keeps it, or picks it again when it came from another map than the one
// in use. A KeyFile that cannot be read is replaced: rotating is the way
// out of it.
func Rotate(stateDir string) error {
	keysMu.Lock()
	defer keysMu.Unlock()
	path := filepath.Join(stateDir, KeyFile)
	var k keys
	if b, err := os.ReadFile(path); err == nil {
		// A broken file only loses its region, picked again at the start.
		if json.Unmarshal(b, &k) != nil {
			k = keys{}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("tailcat: %w", err)
	}
	k.Node, k.PSK = key.NewNode(), tailcat.NewPresharedKey()
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("tailcat: %w", err)
	}
	return saveKeys(path, k)
}

// saveKeys writes k to path, 0600, atomically. Called with keysMu held.
func saveKeys(path string, k keys) error {
	b, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return err
	}
	return platform.WriteFileAtomic(path, b)
}

// RegionCode is the code of the address's relay region ("" when unknown).
func (n *Node) RegionCode() string { return n.region }

// Listener is the listener inside the tunnel, plain bytes: the caller serves
// TLS on it (transport.Server.WrapTLS).
func (n *Node) Listener() net.Listener { return n.l }

// Address is the engine's Tailcat address, a secret: whoever has it reaches
// the engine's TLS port.
func (n *Node) Address() string { return n.addr }

// PublicKey is the node key of the engine's address.
func (n *Node) PublicKey() key.NodePublic { return n.srv.Key.Public() }

// PeerKey is the node key of the device behind a connection's remote
// address.
func (n *Node) PeerKey(remote net.Addr) (key.NodePublic, bool) { return n.srv.PeerKey(remote) }

// Direct reports whether the tunnel of the device with node key k goes
// straight to it (a UDP path WireGuard found) rather than through a DERP
// relay; ok is false when the key has no tunnel now.
func (n *Node) Direct(k key.NodePublic) (direct, ok bool) {
	return peerDirect(n.srv.Status(), k)
}

func peerDirect(st *ipnstate.Status, k key.NodePublic) (direct, ok bool) {
	if st == nil {
		return false, false
	}
	p, ok := st.Peer[k]
	if !ok || p == nil {
		return false, false
	}
	return p.CurAddr != "", true
}

// Disconnect drops a device's tunnel (after AllowClient stops admitting
// its key).
func (n *Node) Disconnect(k key.NodePublic) bool { return n.srv.DisconnectClient(k) }

// Close closes the listener and the server.
func (n *Node) Close() error {
	n.l.Close()
	return n.srv.Close()
}

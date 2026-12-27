// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/tailscale/tailcat"
	"tailscale.com/derp"
	"tailscale.com/derp/derphttp"
	"tailscale.com/net/netmon"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
	"tailscale.com/util/dnsname"
)

// RelaySource identifies an own relay. Leave Form empty on a new proposal,
// then keep Source()'s resolved form (also for maps served at the origin).
type RelaySource struct {
	URL  string
	Form RelayForm
}

type RelayForm string

const (
	RelayOrigin RelayForm = "origin"
	RelayMapURL RelayForm = "map"
)

var ErrRelayURL = errors.New("tailcat: invalid HTTPS relay URL")

// Selection holds no node keys. The region is private so the address and
// the eventual listener always use the same validated snapshot.
type Selection struct {
	source  RelaySource
	region  *tailcfg.DERPRegion
	compact bool
}

func (p *Selection) Source() RelaySource { return p.source }
func (p *Selection) RegionCode() string  { return p.region.RegionCode }

// Address returns the secret address after moving the current keys.
func (p *Selection) Address(current string) (string, error) {
	ci, err := ParseAddress(current)
	if err != nil {
		return "", ErrBadAddress
	}
	ci.RegionID = 0
	ci.Region = []*tailcfg.DERPRegion{p.region}
	if p.compact {
		ci.RegionID = p.region.RegionID
		ci.Region = nil
	}
	return string(ci.Addr()), nil
}

// Prepare selects a relay without creating keys, writing a region or
// opening a tunnel. A missing keys file just means no remembered region.
func Prepare(ctx context.Context, cfg Config) (*Selection, error) {
	keysMu.Lock()
	k, err := readKeys(filepath.Join(cfg.StateDir, KeyFile))
	keysMu.Unlock()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return prepare(ctx, cfg, k)
}

func prepare(ctx context.Context, cfg Config, k keys) (*Selection, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch {
	case cfg.Own != nil:
		return cfg.Own.prepare(ctx, k)
	case cfg.Region != nil:
		if err := probeRelay(ctx, cfg.Region); err != nil {
			return nil, err
		}
		return &Selection{region: cfg.Region.Clone()}, nil
	case cfg.Map.URL == "":
		return nil, ErrNoRelayMap
	}
	source := RelaySource{URL: cfg.Map.URL, Form: RelayMapURL}
	if cfg.Map.BuiltIn == nil {
		// A legacy map is a map even when served at the root.
		return source.prepare(ctx, k)
	}
	dm, err := fetchMap(ctx, cfg.StateDir, cfg.Map)
	if err != nil {
		return nil, err
	}
	selection, err := source.selectRegion(ctx, k, dm)
	if err == nil && source.URL == DefaultDERPMapURL {
		selection.compact = matchesLinkRegion(selection.region)
	}
	return selection, err
}

func (s RelaySource) selectRegion(ctx context.Context, k keys, dm *tailcfg.DERPMap) (*Selection, error) {
	// Re-picking on every start would change the address as latency changes.
	r := dm.Regions[tailcfg.DERPRegionID(k.RegionID)]
	if k.RegionID == 0 || k.MapURL != s.URL || r == nil {
		id, err := tailcat.PickBestRegion(ctx, dm)
		if err != nil || id == 0 || dm.Regions[id] == nil {
			return nil, cmp.Or(ctx.Err(), ErrNoRelay)
		}
		r = dm.Regions[id]
	}
	return &Selection{source: s, region: r}, nil
}

func (s RelaySource) prepare(ctx context.Context, k keys) (*Selection, error) {
	u, err := s.parse()
	if err != nil {
		return nil, err
	}
	if s.Form != RelayMapURL && isOrigin(u) {
		p := &Selection{source: RelaySource{URL: s.URL, Form: RelayOrigin}, region: RelayRegion(u.Hostname(), portOf(u))}
		err := p.Probe(ctx)
		if err == nil {
			return p, nil
		}
		if s.Form == RelayOrigin || ctx.Err() != nil {
			return nil, err
		}
	}
	s.Form = RelayMapURL
	dm, err := fetchOwnMap(ctx, u)
	if err != nil {
		return nil, cmp.Or(ctx.Err(), err)
	}
	// A single-region map needs only the DERP handshake. Requiring a
	// separate latency probe would exclude relays behind some proxies.
	var p *Selection
	if len(dm.Regions) == 1 {
		p = &Selection{source: s, region: dm.Regions[dm.RegionIDs()[0]]}
	} else {
		p, err = s.selectRegion(ctx, k, dm)
		if err != nil {
			return nil, err
		}
	}
	if err := p.Probe(ctx); err != nil {
		return nil, err
	}
	return p, nil
}

// Probe checks the selected relay without consulting a map. Receiving the
// encrypted server info proves the server completed the DERP handshake.
func (p *Selection) Probe(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, relayProbeTimeout)
	defer cancel()
	for _, node := range p.region.Nodes {
		if ctx.Err() != nil {
			break
		}
		if !node.STUNOnly && probeDERP(ctx, p.region, node) {
			return ctx.Err()
		}
	}
	return cmp.Or(parent.Err(), ErrNoRelay)
}

func probeDERP(ctx context.Context, region *tailcfg.DERPRegion, node *tailcfg.DERPNode) bool {
	one := *region
	one.Nodes = []*tailcfg.DERPNode{node}
	c := derphttp.NewRegionClient(key.NewNode(), logger.Discard, netmon.NewStatic(), func() *tailcfg.DERPRegion { return &one })
	defer c.Close()
	c.IsProber = true
	if err := c.Connect(ctx); err != nil {
		return false
	}
	// TLS SNI is empty for IP literals. Check the expected name explicitly
	// as well as relying on the DERP client's chain verification.
	state, ok := c.TLSConnectionState()
	if !ok || len(state.PeerCertificates) == 0 || state.PeerCertificates[0].VerifyHostname(cmp.Or(node.CertName, node.HostName)) != nil {
		return false
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	msg, err := c.Recv()
	_, ok = msg.(derp.ServerInfoMessage)
	return ok && err == nil
}

// Validate checks a saved source without contacting it.
func (s RelaySource) Validate() error { _, err := s.parse(); return err }

// DisplayURL omits private queries and never echoes invalid input.
func (s RelaySource) DisplayURL() string {
	u, err := s.parse()
	if err != nil {
		return ""
	}
	return displayURL(*u)
}

func displayURL(u url.URL) string {
	u.RawQuery, u.ForceQuery = "", false
	return u.String()
}

func (s RelaySource) parse() (*url.URL, error) {
	raw := s.URL
	if len(raw) > 2048 || strings.ContainsAny(raw, "#\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return nil, ErrRelayURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || !validHost(u.Hostname()) {
		return nil, ErrRelayURL
	}
	if strings.HasPrefix(u.Host, "[") != strings.Contains(u.Hostname(), ":") || strings.HasSuffix(u.Host, ":") {
		return nil, ErrRelayURL
	}
	if port := portOf(u); u.Port() != "" && (port < 1 || port > 65535) {
		return nil, ErrRelayURL
	}
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return nil, ErrRelayURL
	}
	switch s.Form {
	case "", RelayMapURL:
	case RelayOrigin:
		if !isOrigin(u) {
			return nil, ErrRelayURL
		}
	default:
		return nil, ErrRelayURL
	}
	return u, nil
}

func isOrigin(u *url.URL) bool { return u.EscapedPath() == "" || u.EscapedPath() == "/" }
func portOf(u *url.URL) int    { n, _ := strconv.Atoi(u.Port()); return n }

func validHost(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Zone() == ""
	}
	return h != "" && !strings.HasPrefix(h, ".") && dnsname.ValidHostname(h) == nil
}

// RelayRegion constructs the same single-node region for HTTPS origins
// and the fixed host[:port] flag. Port zero selects HTTPS's default.
func RelayRegion(host string, port int) *tailcfg.DERPRegion {
	n := &tailcfg.DERPNode{Name: "900a", RegionID: 900, HostName: host, DERPPort: port, STUNPort: -1}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Is4() {
			n.IPv4 = host
		} else {
			n.IPv6 = host
		}
	}
	return &tailcfg.DERPRegion{RegionID: 900, RegionCode: "koecode", RegionName: "KoeCode", Nodes: []*tailcfg.DERPNode{n}}
}

// IDs alone are safe only for an exact match. A new endpoint under
// an existing ID must reach clients which still ship the older map.
func matchesLinkRegion(region *tailcfg.DERPRegion) bool {
	dm := linkRegions
	return dm != nil && region != nil && reflect.DeepEqual(dm.Regions[region.RegionID], region)
}

// Resolve before starting Tailcat so desktop forwards and CLI connections
// need no discovery request. Explicit regions always take precedence.
func expandAddress(addr string) string {
	ci, err := ParseAddress(addr)
	if err != nil || len(ci.Region) != 0 || ci.RegionID == 0 {
		return addr
	}
	dm := linkRegions
	if dm == nil || dm.Regions[ci.RegionID] == nil {
		return addr
	}
	ci.Region = []*tailcfg.DERPRegion{dm.Regions[ci.RegionID]}
	ci.RegionID = 0
	return string(ci.Addr())
}

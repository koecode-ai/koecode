// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/platform"
)

// embeddedMap is the relay map shipped with the engine and
// KoeCodeRelays' built-in copy: the engine fetches DefaultDERPMapURL only
// to pick up changes, and a new engine whose fetch fails (no network, the
// website down, a broken deploy) still picks a region from this copy.
//
//go:embed derpmap.json
var embeddedMap []byte

// Region IDs in compact links are a permanent wire contract. The working
// derpmap.json can evolve independently. Never extend or revise this table.
//
//go:embed link-regions-v1.json
var linkRegionTable []byte

var linkRegions = usableMap(linkRegionTable)

// MapCacheFile keeps the last relay map fetched, in the state folder, so a
// restart while the map's website is down uses that copy instead of an
// older one.
const MapCacheFile = "derpmap-cache.json"

// mapCache is the tailcat.DERPMapCache of a start: the last map fetched,
// kept in MapCacheFile, and for the start's map its built-in copy when
// nothing newer is kept. tailcat asks it first, uses an entry younger than
// an hour as it is, revalidates an older one (ETag), and falls back to it
// when the fetch fails: no answer, a status other than 200 or 304, or a
// body that is not a map.
type mapCache struct {
	path string
	m    RelayMap
}

type mapCacheEntry struct {
	URL      string          `json:"url"`
	ETag     string          `json:"etag,omitempty"`
	StoredAt time.Time       `json:"stored_at"`
	Map      json.RawMessage `json:"map"`
}

func (c mapCache) Get(url string) ([]byte, string, time.Time, bool) {
	if b, err := os.ReadFile(c.path); err == nil {
		var e mapCacheEntry
		if json.Unmarshal(b, &e) == nil && e.URL == url && usableMap(e.Map) != nil {
			return e.Map, e.ETag, e.StoredAt, true
		}
	}
	if url == c.m.URL && c.m.BuiltIn != nil {
		// Stored long ago: always revalidated, used when the fetch fails.
		return c.m.BuiltIn, "", time.Time{}, true
	}
	return nil, "", time.Time{}, false
}

func (c mapCache) Put(url string, data []byte, etag string) error {
	if usableMap(data) == nil {
		return errors.New("tailcat: not keeping a relay map with no region")
	}
	b, err := json.Marshal(mapCacheEntry{URL: url, ETag: etag, StoredAt: time.Now(), Map: data})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	return platform.WriteFileAtomic(c.path, b)
}

// usableMap decodes a relay map with at least one region, or returns nil.
func usableMap(data []byte) *tailcfg.DERPMap {
	var dm tailcfg.DERPMap
	if json.Unmarshal(data, &dm) != nil || len(dm.Regions) == 0 {
		return nil
	}
	return &dm
}

// fetchMap is the relay map m through the state folder's cache: the
// fetched map, else the last one kept, else m's built-in copy. Only a map
// with no copy to fall back on fails. A fetched map with no region is not
// one: the copy is used instead.
func fetchMap(ctx context.Context, stateDir string, m RelayMap) (*tailcfg.DERPMap, error) {
	url := m.URL
	cache := mapCache{path: filepath.Join(stateDir, MapCacheFile), m: m}
	dm, err := tailcat.FetchDERPMap(ctx, tailcat.DERPMapURL(url), tailcat.ExpandForServer, cache)
	if err != nil {
		return nil, &MapError{URL: url, Err: err}
	}
	if len(dm.Regions) == 0 {
		if data, _, _, ok := cache.Get(url); ok {
			if kept := usableMap(data); kept != nil {
				return kept, nil
			}
		}
		return nil, &MapError{URL: url, Err: errors.New("the map has no region")}
	}
	return dm, nil
}

// An own map is always fetched from its exact URL. It never consults or
// updates the built-in map cache, even when the URLs happen to match.
func fetchOwnMap(ctx context.Context, u *url.URL) (*tailcfg.DERPMap, error) {
	failure := &MapError{URL: displayURL(*u), Err: errors.New("cannot fetch relay map")}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, failure
	}
	req.Header.Set("Tailcat-Mode", "server")
	// RoundTrip does not follow redirects. Limit the decompressed bytes.
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, failure
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, failure
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, failure
	}
	if len(body) > limit {
		failure.Err = ErrInvalidMap
		return nil, failure
	}
	dm := usableMap(body)
	if !validOwnMap(dm) {
		failure.Err = ErrInvalidMap
		return nil, failure
	}
	return dm, nil
}

var ErrInvalidMap = errors.New("invalid relay map")

func validOwnMap(dm *tailcfg.DERPMap) bool {
	if dm == nil || len(dm.Regions) == 0 {
		return false
	}
	// Exercise Tailcat's encoder with fixed-width placeholders. An oversized
	// region would leave clients unable to parse the resulting address.
	ci := tailcat.ConnInfo{
		ServerDiscoPublic: tailcat.DiscoPublic{DiscoPublic: key.NewDisco().Public()},
		PresharedKey:      tailcat.PresharedKey{1},
	}
	names := make(map[string]bool)
	for id, r := range dm.Regions {
		if !id.IsValid() || r == nil || r.RegionID != id {
			return false
		}
		relay := false
		for _, n := range r.Nodes {
			if n == nil || n.RegionID != id || n.Name == "" || names[n.Name] || n.InsecureForTests || n.STUNTestIP != "" ||
				!validHost(n.HostName) || (n.CertName != "" && !validHost(n.CertName)) ||
				n.DERPPort < 0 || n.DERPPort > 65535 || n.STUNPort < -1 || n.STUNPort > 65535 ||
				!validIP(n.IPv4, true) || !validIP(n.IPv6, false) || (n.IPv4 == "none" && n.IPv6 == "none") {
				return false
			}
			names[n.Name] = true
			relay = relay || !n.STUNOnly
		}
		ci.Region = []*tailcfg.DERPRegion{r}
		if !relay || len(ci.Addr()) > MaxAddressLen {
			return false
		}
	}
	return true
}

func validIP(s string, v4 bool) bool {
	if s == "" || s == "none" {
		return true
	}
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Zone() == "" && ip.Is4() == v4
}

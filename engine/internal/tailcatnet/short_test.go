// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/tailscale/tailcat"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"
)

func TestCompactRelayAddress(t *testing.T) {
	r := linkRegions.Regions[902].Clone()
	ci := tailcat.ConnInfo{
		ServerPublic:      tailcat.NodePublic{NodePublic: key.NewNode().Public()},
		ServerDiscoPublic: tailcat.DiscoPublic{DiscoPublic: key.NewDisco().Public()},
		PresharedKey:      tailcat.NewPresharedKey(),
	}
	p := Selection{region: r, compact: matchesLinkRegion(r)}
	addr, err := p.Address(string(ci.Addr()))
	if err != nil {
		t.Fatal(err)
	}
	short, err := ParseAddress(addr)
	if err != nil || short.RegionID != 902 || len(short.Region) != 0 {
		t.Fatal("missing compact region")
	}
	full, err := ParseAddress(expandAddress(addr))
	if err != nil || len(full.Region) != 1 || full.Region[0].Nodes[0].HostName != "derp-eu.koecode.ai" ||
		ci.ServerPublic != full.ServerPublic || ci.ServerDiscoPublic != full.ServerDiscoPublic || ci.PresharedKey != full.PresharedKey {
		t.Fatal("offline expansion lost the relay or keys")
	}
	r.Nodes[0].HostName = "relay.example.org"
	if matchesLinkRegion(r) {
		t.Fatal("changed endpoint treated as built-in")
	}
	p.compact = false
	own, err := p.Address(addr)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseAddress(own)
	if err != nil || len(parsed.Region) != 1 || parsed.Region[0].Nodes[0].HostName != "relay.example.org" || expandAddress(own) != own {
		t.Fatal("custom region lost")
	}
}

// Published clients resolve a number without asking the engine for a map.
// Changing even one endpoint or adding an ID here would strand those clients.
// Update derpmap.json instead, leaving the format and this digest untouched.
func TestLinkRegionTableIsFrozen(t *testing.T) {
	const want = "ac4bb046562c3a9850bbcb4575f65e470de0ad960697f66f44e36669f306c79c"
	data := bytes.ReplaceAll(linkRegionTable, []byte("\r\n"), []byte("\n"))
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		t.Fatal("link-regions-v1.json is immutable, edit derpmap.json instead")
	}
}

func TestCompactRelayWithDifferentWorkingMap(t *testing.T) {
	for _, id := range []tailcfg.DERPRegionID{902, 955} {
		// A replacement at a known ID and a new region both need all nodes.
		r := linkRegions.Regions[902].Clone()
		r.RegionID = id
		r.Nodes[0].RegionID = id
		r.Nodes[0].HostName = "new.example.org"
		m := RelayMap{URL: DefaultDERPMapURL, BuiltIn: mapOf(t, r)}
		dir := t.TempDir()
		cache := mapCache{path: filepath.Join(dir, MapCacheFile), m: m}
		if err := cache.Put(m.URL, m.BuiltIn, ""); err != nil {
			t.Fatal(err)
		}
		p, err := prepare(t.Context(), Config{Map: m, StateDir: dir}, keys{RegionID: int(id), MapURL: m.URL})
		if err != nil {
			t.Fatal(err)
		}
		ci := tailcat.ConnInfo{ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()}, RegionID: 902}
		addr, err := p.Address(string(ci.Addr()))
		if err != nil {
			t.Fatal(err)
		}
		got, err := ParseAddress(addr)
		if err != nil || got.RegionID != 0 || len(got.Region) != 1 || len(got.Region[0].Nodes) != 1 ||
			got.Region[0].Nodes[0].HostName != r.Nodes[0].HostName {
			t.Fatalf("region %d did not carry its current endpoint", id)
		}
	}
}

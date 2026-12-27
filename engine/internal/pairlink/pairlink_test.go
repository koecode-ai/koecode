// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairlink

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/tailcatnet"
)

// testAddress is a well-formed Tailcat address with a fresh server key.
func testAddress() string {
	ci := tailcat.ConnInfo{ServerPublic: tailcat.NodePublic{NodePublic: key.NewNode().Public()}, RegionID: 900}
	return string(ci.Addr())
}

func TestLinkRoundTrip(t *testing.T) {
	l := Link{
		Hosts: []string{"192.168.1.20", "fd7a:115c:a1e0::1", "dev-box", "dev-box.tail1234.ts.net"},
		FP:    strings.Repeat("ab", 32),
		Token: "q1w2e3r4t5y6u7i8o9p0aZ",
		Name:  "Zoë's Mac & co",
	}
	s := l.String()
	if !strings.HasPrefix(s, "koecode://pair?h=192.168.1.20,fd7a%3A115c%3Aa1e0%3A%3A1,dev-box,dev-box.tail1234.ts.net&fp=") {
		t.Errorf("link %s", s)
	}
	got, err := ParseLink(s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, l) {
		t.Errorf("round trip %+v, want %+v", got, l)
	}
	if a := got.Addrs(); a[1] != "[fd7a:115c:a1e0::1]:8765" {
		t.Errorf("addrs %v", a)
	}
}

// The Tailcat address goes last, as tc, and round-trips; a link without it
// has none.
func TestLinkTailcat(t *testing.T) {
	tc := testAddress()
	l := Link{Hosts: []string{"10.0.0.2"}, FP: strings.Repeat("ab", 32), Token: "t", Name: "n", Tailcat: tc}
	s := l.String()
	if !strings.HasSuffix(s, "&n=n&tc="+url.QueryEscape(tc)) {
		t.Errorf("link %s", s)
	}
	got, err := ParseLink(s)
	if err != nil || !reflect.DeepEqual(got, l) {
		t.Errorf("round trip %+v %v, want %+v", got, err, l)
	}
	l.Tailcat = ""
	if s := l.String(); strings.Contains(s, "tc=") {
		t.Errorf("link without Tailcat %s", s)
	}
}

func TestParseLinkRejects(t *testing.T) {
	for _, s := range []string{
		"https://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c",
		"koecode://other?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c",
		"koecode://pair?fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c",
		"koecode://pair?h=a&t=c",
		"koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&p=99999",
	} {
		if _, err := ParseLink(s); err == nil {
			t.Errorf("%s parsed", s)
		}
	}
	l, err := ParseLink("koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c")
	if err != nil || l.Addrs()[0] != "a:8765" {
		t.Errorf("link without port: %+v %v", l, err)
	}
}

// A link is valid with fp, t and either h or tc; a tc that is not a
// Tailcat address (empty, too long, truncated, not CBOR) makes it invalid
// with an error that says so, never a panic.
func TestParseLinkTailcat(t *testing.T) {
	tc := url.QueryEscape(testAddress())
	if l, err := ParseLink("koecode://pair?h=&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&n=x&tc=" + tc); err != nil || len(l.Hosts) != 0 || l.Tailcat == "" {
		t.Errorf("link with only tc: %+v %v", l, err)
	}
	if _, err := ParseLink("koecode://pair?fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=" + tc); err != nil {
		t.Errorf("link with tc and no h: %v", err)
	}
	for name, bad := range map[string]string{
		"empty":     "",
		"truncated": tc[:len(tc)/2],
		"long":      "tc" + strings.Repeat("A", tailcatnet.MaxAddressLen),
		"not cbor":  "tcAAAA",
		"no prefix": "xx" + tc[2:],
	} {
		_, err := ParseLink("koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=" + url.QueryEscape(bad))
		if !errors.Is(err, ErrNotPairingLink) || (bad != "" && !errors.Is(err, tailcatnet.ErrBadAddress)) {
			t.Errorf("%s tc: %v, want a bad Tailcat address", name, err)
		}
	}
}

// FuzzParseLink: no link makes ParseLink panic, and a link it takes has
// fp, a token, a way in, and a tc that is a Tailcat address when present.
func FuzzParseLink(f *testing.F) {
	tc := url.QueryEscape(testAddress())
	for _, s := range []string{
		"koecode://pair?h=a&p=8765&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&n=x&tc=" + tc,
		"koecode://pair?fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=" + tc,
		"koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=" + tc[:len(tc)/3],
		"koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=",
		"koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=tc" + strings.Repeat("A", 1100),
		"koecode://pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c&tc=tcoWFwY2FiYw",
		"koecode:pair?h=a&fp=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&t=c",
		"",
	} {
		f.Add(s)
	}
	for _, v := range sharedLinks(f) {
		f.Add(v.Link)
	}
	f.Fuzz(func(t *testing.T, s string) {
		l, err := ParseLink(s)
		if err != nil {
			return
		}
		if l.FP == "" || l.Token == "" || (len(l.Hosts) == 0 && l.Tailcat == "") {
			t.Fatalf("%q parsed to %+v", s, l)
		}
		if l.Tailcat != "" {
			if _, err := tailcatnet.ParseAddress(l.Tailcat); err != nil {
				t.Fatalf("%q parsed with a bad tc: %v", s, err)
			}
		}
	})
}

func TestBridgeInterfacesStayOutOfTheLink(t *testing.T) {
	for _, name := range []string{"docker0", "br-3f2a9c1d7e44", "veth1a2b3c", "virbr0", "lxdbr0", "podman0", "cni0"} {
		if !isBridgeInterface(name) {
			t.Errorf("%s is a bridge", name)
		}
	}
	for _, name := range []string{"eth0", "enp3s0", "en0", "wlan0", "tailscale0", "utun4", "bridge100"} {
		if isBridgeInterface(name) {
			t.Errorf("%s is not a bridge", name)
		}
	}
}

func TestRenderQR(t *testing.T) {
	for _, v := range sharedLinks(t) {
		if v.Name != "Built-in Europe relay, no LAN or name" {
			continue
		}
		link, err := ParseLink(v.Link)
		if err != nil || link.String() != v.Link {
			t.Fatal("compact relay link did not round-trip")
		}
		link.Hosts = []string{"studio.local", "192.168.1.42", "100.64.10.11"}
		link.Port = DefaultPort
		link.Name = "MacBook Pro"
		var buf bytes.Buffer
		RenderQR(&buf, link.String())
		out := buf.String()
		if !strings.ContainsAny(out, "▀▄█") || strings.Count(out, "\n") != 33 ||
			len([]rune(strings.SplitN(out, "\n", 2)[0])) != 65 {
			t.Fatal("expected a 65-column, 33-row QR code")
		}
		return
	}
	t.Fatal("missing compact relay vector")
}

// sharedLink is one link of the clients' common vectors,
// ../protocol/schema/koewire/vectors/pairing-link.json.
type sharedLink struct {
	Name        string                     `json:"name"`
	Link        string                     `json:"link"`
	Expect      *linkFields                `json:"expect"`
	Differences map[string]json.RawMessage `json:"differences"`
}

type linkFields struct {
	Hosts []string `json:"hosts"`
	Port  int      `json:"port"`
	FP    string   `json:"fp"`
	Token string   `json:"token"`
	Name  *string  `json:"name"`
	TC    *string  `json:"tc"`
}

func sharedLinks(tb testing.TB) []sharedLink {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "protocol", "schema", "koewire", "vectors", "pairing-link.json"))
	if err != nil {
		tb.Fatal(err)
	}
	var file struct {
		Links []sharedLink `json:"links"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		tb.Fatal(err)
	}
	if len(file.Links) == 0 {
		tb.Fatal("no links")
	}
	return file.Links
}

// The engine reads every link of the common vectors as they say; it is the
// reference, so it has no differences.
func TestSharedLinkVectors(t *testing.T) {
	for _, v := range sharedLinks(t) {
		if _, ok := v.Differences["go"]; ok {
			t.Errorf("%s: the engine is the reference and has no differences", v.Name)
		}
		l, err := ParseLink(v.Link)
		if v.Expect == nil {
			if !errors.Is(err, ErrNotPairingLink) {
				t.Errorf("%s: %+v %v, want an invalid link", v.Name, l, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", v.Name, err)
			continue
		}
		port := l.Port
		if port == 0 {
			port = DefaultPort
		}
		got := linkFields{Hosts: l.Hosts, Port: port, FP: strings.ToLower(l.FP), Token: l.Token}
		if got.Hosts == nil {
			got.Hosts = []string{}
		}
		if l.Name != "" {
			got.Name = &l.Name
		}
		if l.Tailcat != "" {
			got.TC = &l.Tailcat
		}
		if !reflect.DeepEqual(got, *v.Expect) {
			t.Errorf("%s: read %+v, want %+v", v.Name, got, *v.Expect)
		}
	}
}

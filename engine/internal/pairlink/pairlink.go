// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package pairlink is the pairing link: its format, the
// addresses it lists and how they are found, and its QR code. The engine
// makes links (internal/pairing) and clients read them (internal/client).
package pairlink

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/mdp/qrterminal/v3"

	"koecode.ai/engine/internal/tailcatnet"
)

// LinkScheme and LinkPath make the pairing link koecode://pair?….
const (
	LinkScheme = "koecode"
	LinkPath   = "pair"
)

// DefaultPort is the engine's TCP port for devices, and the one a link or
// an address without a port means.
const DefaultPort = 8765

// Link is the pairing link a QR code carries:
// koecode://pair?h=<hosts>&fp=<base64url SPKI sha256>&t=<token>&n=<name>,
// plus &tc=<tailcat address> when the engine is reachable through Tailcat. The client connects to one of the hosts pinning fp, so there is no blind
// trust on first use, and sends the one-time token in pairing.claim.
type Link struct {
	// Hosts to try, in order (h, comma separated).
	Hosts []string
	// Port is the engine's TLS port (p; omitted for 0 or DefaultPort).
	Port int
	// FP is the SHA-256 of the engine's SPKI, lower-case hex.
	FP string
	// Token is the window's one-time token.
	Token string
	// Name is the engine's display name.
	Name string
	// Tailcat is the engine's Tailcat address (tc, absent when empty): a
	// bearer secret that reaches the engine's TLS port from anywhere
	// through Tailcat's relays, tried after Hosts.
	Tailcat string
}

// String encodes the link. Each host is escaped on its own and the commas
// between them are kept, so the list stays readable.
func (l Link) String() string {
	hosts := make([]string, len(l.Hosts))
	for i, h := range l.Hosts {
		hosts[i] = url.QueryEscape(h)
	}
	var b strings.Builder
	b.WriteString(LinkScheme + "://" + LinkPath + "?h=")
	b.WriteString(strings.Join(hosts, ","))
	if l.Port > 0 && l.Port != DefaultPort {
		b.WriteString("&p=" + strconv.Itoa(l.Port))
	}
	pin, err := hex.DecodeString(l.FP)
	if err != nil || len(pin) != 32 {
		return ""
	}
	b.WriteString("&fp=" + base64.RawURLEncoding.EncodeToString(pin))
	b.WriteString("&t=" + url.QueryEscape(l.Token))
	if l.Name != "" {
		b.WriteString("&n=" + url.QueryEscape(l.Name))
	}
	if l.Tailcat != "" {
		b.WriteString("&tc=" + url.QueryEscape(l.Tailcat))
	}
	return b.String()
}

// ErrNotPairingLink is returned by ParseLink for anything that is not a
// koecode://pair link with fp, a token and hosts or a Tailcat address.
var ErrNotPairingLink = errors.New("pairlink: not a pairing link")

// ParseLink reads a pairing link. A tc that is not a Tailcat address
// (tailcatnet.ParseAddress) makes the whole link invalid: the error wraps
// both ErrNotPairingLink and tailcatnet.ErrBadAddress.
func ParseLink(s string) (Link, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != LinkScheme || (u.Host != LinkPath && u.Opaque != LinkPath) {
		return Link{}, ErrNotPairingLink
	}
	q := u.Query()
	fp := q.Get("fp")
	pin, err := base64.RawURLEncoding.Strict().DecodeString(fp)
	if len(fp) != 43 || err != nil || len(pin) != 32 {
		return Link{}, ErrNotPairingLink
	}
	l := Link{FP: hex.EncodeToString(pin), Token: q.Get("t"), Name: q.Get("n"), Tailcat: q.Get("tc")}
	for _, h := range strings.Split(q.Get("h"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			l.Hosts = append(l.Hosts, h)
		}
	}
	if p := q.Get("p"); p != "" {
		port, err := strconv.Atoi(p)
		if err != nil || port <= 0 || port > 65535 {
			return Link{}, ErrNotPairingLink
		}
		l.Port = port
	}
	// A link needs at least one way in: hosts or a Tailcat address.
	if (len(l.Hosts) == 0 && l.Tailcat == "") || l.Token == "" {
		return Link{}, ErrNotPairingLink
	}
	if q.Has("tc") {
		if _, err := tailcatnet.ParseAddress(l.Tailcat); err != nil {
			return Link{}, fmt.Errorf("%w: tc: %w", ErrNotPairingLink, err)
		}
	}
	return l, nil
}

// Addrs are the host:port addresses to try, in the link's order.
func (l Link) Addrs() []string { return Addrs(l.Hosts, l.Port) }

// Addrs are the host:port addresses of hosts on port (DefaultPort when 0),
// in order.
func Addrs(hosts []string, port int) []string {
	if port == 0 {
		port = DefaultPort
	}
	out := make([]string, len(hosts))
	for i, h := range hosts {
		out[i] = net.JoinHostPort(h, strconv.Itoa(port))
	}
	return out
}

// LinkHosts holds raw system inputs for Addresses.
type LinkHosts struct {
	IPs      []string
	Hostname string
}

// DiscoverHosts reads the local DNS label and active interface addresses.
func DiscoverHosts(ctx context.Context) LinkHosts {
	name := Hostname()
	if runtime.GOOS == "darwin" {
		// The Bonjour label can differ from the Unix host name.
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--get", "LocalHostName").Output(); err == nil {
			name = strings.TrimSuffix(string(out), "\n")
		}
	}
	return LinkHosts{IPs: interfaceIPs(), Hostname: name}
}

func interfaceIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || isBridgeInterface(ifc.Name) {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ips = append(ips, ipn.IP.String())
		}
	}
	return ips
}

// bridgeInterfacePrefixes name the virtual interfaces of containers and
// VMs on this machine (Docker, Podman, libvirt, LXC/LXD, CNI). Their
// addresses are only reachable from the machine itself, so they stay out of
// the link: a test machine with Docker networks would otherwise list one
// per network, before its VPN address.
var bridgeInterfacePrefixes = []string{"docker", "br-", "veth", "virbr", "lxcbr", "lxdbr", "podman", "cni", "flannel", "vnet"}

func isBridgeInterface(name string) bool {
	for _, p := range bridgeInterfacePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// Hostname is the machine's host name, empty when it cannot be read.
func Hostname() string {
	h, _ := os.Hostname()
	return h
}

// RenderQR writes the link as a QR code of UTF-8 half blocks, for a
// terminal.
func RenderQR(w io.Writer, link string) {
	qrterminal.GenerateWithConfig(link, qrterminal.Config{
		Level:          qrterminal.L,
		Writer:         w,
		HalfBlocks:     true,
		BlackChar:      qrterminal.BLACK_BLACK,
		WhiteBlackChar: qrterminal.WHITE_BLACK,
		WhiteChar:      qrterminal.WHITE_WHITE,
		BlackWhiteChar: qrterminal.BLACK_WHITE,
		QuietZone:      2,
	})
}

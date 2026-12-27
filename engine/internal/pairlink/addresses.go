// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairlink

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/wire/koewire"
)

const MaxAddresses = 8

var ErrAddress = errors.New("pairlink: invalid direct address")

// ParseAddress validates the additional address without resolving it. Empty
// clears the setting. Port zero means to follow the listener's port.
func ParseAddress(s string) (string, int, error) {
	if s == "" {
		return "", 0, nil
	}
	if len(s) > 259 {
		return "", 0, ErrAddress
	}
	host, port := s, 0
	if strings.HasPrefix(s, "[") || strings.Count(s, ":") == 1 {
		h, p, err := net.SplitHostPort(s)
		if err != nil || len(p) > 5 || (strings.HasPrefix(s, "[") && !strings.Contains(h, ":")) {
			return "", 0, ErrAddress
		}
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return "", 0, ErrAddress
		}
		host, port = h, int(n)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if usableIP(ip) {
			return ip.Unmap().String(), port, nil
		}
		return "", 0, ErrAddress
	}
	if !validName(host) {
		return "", 0, ErrAddress
	}
	return strings.ToLower(host), port, nil
}

func usableIP(ip netip.Addr) bool {
	return ip.Zone() == "" && ip.Unmap().IsGlobalUnicast()
}

func validName(host string) bool {
	if len(host) == 0 || len(host) > 253 {
		return false
	}
	// Check ASCII before folding case, including for names from the OS.
	for i := 0; i < len(host); i++ {
		c := host[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return false
		}
	}
	host = strings.ToLower(host)
	numeric := true
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		switch label {
		case "localhost", "localhost4", "localhost6", "ip6-localhost", "ip6-loopback", "loopback":
			return false
		}
		// Some resolvers accept single integers, shortened IPv4, octal or hex.
		digits := "0123456789"
		if len(label) > 2 && strings.HasPrefix(label, "0x") {
			label = label[2:]
			digits += "abcdef"
		}
		if strings.Trim(label, digits) != "" {
			numeric = false
		}
	}
	return !numeric
}

// Addresses builds the whole ordered snapshot from raw system inputs.
// A forwarded port participates in deduplication even if the link omits it.
func (h LinkHosts) Addresses(enabled bool, port int, additional string) []koewire.DirectAddress {
	out := make([]koewire.DirectAddress, 0, MaxAddresses)
	if !enabled || port < 1 || port > 65535 {
		return out
	}
	add := func(kind koewire.DirectAddressKind, host string, p int) {
		for _, a := range out {
			if a.Host == host && a.Port == int64(p) {
				return
			}
		}
		out = append(out, koewire.DirectAddress{Kind: kind, Host: host, Port: int64(p)})
	}
	if validName(h.Hostname) {
		short, _, _ := strings.Cut(strings.ToLower(h.Hostname), ".")
		if validName(short) {
			add(koewire.DirectAddressKindLocalName, short+".local", port)
			add(koewire.DirectAddressKindShortName, short, port)
		}
	}
	if host, p, err := ParseAddress(additional); err == nil && host != "" {
		if p == 0 {
			p = port
		}
		add(koewire.DirectAddressKindAdditional, host, p)
	}
	ips := make([]netip.Addr, 0, len(h.IPs))
	for _, raw := range h.IPs {
		if ip, err := netip.ParseAddr(raw); err == nil && usableIP(ip) {
			ips = append(ips, ip.Unmap())
		}
	}
	slices.SortFunc(ips, netip.Addr.Compare)
	for _, ip := range ips {
		add(koewire.DirectAddressKindIP, ip.String(), port)
		if len(out) == MaxAddresses {
			break
		}
	}
	return out
}

// HostsForLink projects a snapshot onto the one port the QR can encode.
func HostsForLink(addresses []koewire.DirectAddress, port int) []string {
	var hosts []string
	for _, a := range addresses {
		if a.Port == int64(port) {
			hosts = append(hosts, a.Host)
		}
	}
	return hosts
}

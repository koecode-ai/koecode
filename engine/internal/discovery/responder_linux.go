// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/brutella/dnssd"
	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
	"golang.org/x/sys/unix"
)

// Include hardware-backed links (including guest NICs). Linux virtual links
// such as bridges, veth pairs and tunnels have no device, even when renamed.
func lanInterfaces() []string {
	links, err := net.Interfaces()
	if err != nil {
		return nil
	}
	return filterLAN(links, func(name string) bool {
		_, err := os.Stat("/sys/class/net/" + name + "/device")
		return err == nil
	})
}

func filterLAN(links []net.Interface, device func(string) bool) []string {
	var names []string
	const required = net.FlagUp | net.FlagRunning | net.FlagMulticast
	for _, link := range links {
		if link.Flags&required == required && link.Flags&(net.FlagLoopback|net.FlagPointToPoint) == 0 && device(link.Name) {
			names = append(names, link.Name)
		}
	}
	return names
}

type localResponder struct {
	interfaces func() []string
	run        func(context.Context, dnssd.Service, <-chan struct{}, func(string)) State
}

func (l localResponder) Run(ctx context.Context, r Request, network <-chan struct{}, confirmed func(string)) State {
	key, value, _ := strings.Cut(r.TXT, "=")
	for ctx.Err() == nil {
		names := l.interfaces()
		// An empty filter in dnssd means every interface.
		if len(names) == 0 {
			return waitForLAN
		}
		// Preserve literal parenthesized suffixes that NewService would strip.
		service, err := dnssd.NewService(dnssd.Config{
			Name: "KoeCode", Type: r.Service, Port: int(r.Port),
			Ifaces: names, Text: map[string]string{key: value},
		})
		if err != nil {
			return linuxFailure(err)
		}
		service.Name = r.Name
		// dnssd's collision suffix parser assumes non-empty parentheses.
		for strings.HasSuffix(service.Name, "()") {
			service.Name = instanceName(strings.TrimSuffix(service.Name, "()"))
		}
		if service.Host == "" {
			service.Host = "koecode"
		}
		state := l.run(ctx, service, network, confirmed)
		if state != Starting {
			return state
		}
	}
	return Off
}

// NewResponder joins all links before Add sees Service.Ifaces. Use dnssd's
// filtered probe and record builders with sockets scoped to individual links.
func runResponder(ctx context.Context, service dnssd.Service, network <-chan struct{}, confirmed func(string)) State {
	s, err := dnssd.ProbeService(ctx, service)
	if err != nil {
		return linuxFailure(err)
	}
	if s.Name == "" || len(s.Name) > 63 || len(s.Host) > 63 {
		return Conflict
	}
	select {
	case <-ctx.Done():
		return Off
	case <-network:
		return Starting
	default:
	}
	reads, stop := context.WithCancel(ctx)
	var readers sync.WaitGroup
	var links []*mdnsLink
	packets := make(chan mdnsPacket)
	defer func() {
		stop()
		for _, l := range links {
			l.conn.Close()
		}
		readers.Wait()
	}()
	var joinErr error
	for _, iface := range s.Interfaces() {
		for _, addr := range []*net.UDPAddr{dnssd.AddrIPv4LinkLocalMulticast, dnssd.AddrIPv6LinkLocalMulticast} {
			if !slices.ContainsFunc(s.IPsAtInterface(iface), func(ip net.IP) bool { return (ip.To4() == nil) == (addr.IP.To4() == nil) }) {
				continue
			}
			conn, err := joinLAN(iface, addr)
			if err != nil {
				joinErr = err
				continue
			}
			link := &mdnsLink{conn, addr, records(s, iface)}
			links = append(links, link)
			readers.Go(func() { link.read(reads, packets) })
		}
	}
	if len(links) == 0 {
		if joinErr != nil {
			return linuxFailure(joinErr)
		}
		return waitForLAN
	}
	return serveRecords(ctx, s, network, confirmed, links, packets)
}

func joinLAN(iface *net.Interface, addr *net.UDPAddr) (*net.UDPConn, error) {
	network := "udp4"
	if addr.IP.To4() == nil {
		network = "udp6"
	}
	conn, err := net.ListenMulticastUDP(network, iface, addr)
	if err != nil {
		return nil, err
	}
	// Linux normally delivers packets from groups joined by other sockets too.
	raw, err := conn.SyscallConn()
	if err == nil {
		var setErr error
		err = raw.Control(func(fd uintptr) { setErr = unix.BindToDevice(int(fd), iface.Name) })
		if err == nil {
			err = setErr
		}
	}
	if err == nil {
		if network == "udp4" {
			err = ipv4.NewPacketConn(conn).SetMulticastTTL(255)
		} else {
			err = ipv6.NewPacketConn(conn).SetMulticastHopLimit(255)
		}
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

type mdnsLink struct {
	conn   net.PacketConn
	group  *net.UDPAddr
	answer *dns.Msg
}
type mdnsPacket struct {
	link *mdnsLink
	msg  *dns.Msg
}

func (l *mdnsLink) read(ctx context.Context, out chan<- mdnsPacket) {
	buf := make([]byte, 9000)
	for {
		n, _, err := l.conn.ReadFrom(buf)
		var msg dns.Msg
		var packet *dns.Msg
		if err == nil {
			if msg.Unpack(buf[:n]) != nil {
				continue
			}
			packet = &msg
		}
		select {
		case <-ctx.Done():
			return
		case out <- mdnsPacket{l, packet}:
		}
		if err != nil {
			return
		}
	}
}

func records(s dnssd.Service, iface *net.Interface) *dns.Msg {
	m := &dns.Msg{MsgHdr: dns.MsgHdr{Response: true, Authoritative: true}, Compress: true}
	m.Answer = []dns.RR{dnssd.PTR(s), dnssd.SRV(s), dnssd.TXT(s)}
	for _, a := range dnssd.A(s, iface) {
		m.Answer = append(m.Answer, a)
	}
	for _, a := range dnssd.AAAA(s, iface) {
		m.Answer = append(m.Answer, a)
	}
	for _, rr := range m.Answer[1:] {
		rr.Header().Class |= 1 << 15
	}
	return m
}

func (l *mdnsLink) send() bool {
	data, err := l.answer.Pack()
	if err != nil {
		return false
	}
	l.conn.SetWriteDeadline(time.Now().Add(time.Second)) //nolint:errcheck // Best effort on the multicast socket. WriteTo reports a closed socket.
	_, err = l.conn.WriteTo(data, l.group)
	return err == nil
}

func serveRecords(ctx context.Context, s dnssd.Service, network <-chan struct{}, confirmed func(string), links []*mdnsLink, packets <-chan mdnsPacket) State {
	if ctx.Err() != nil {
		return Off
	}
	var active []*mdnsLink
	for _, link := range links {
		if link.send() {
			active = append(active, link)
		}
	}
	links = active
	if len(links) == 0 {
		return Unavailable
	}
	defer func() {
		for _, l := range links {
			for _, rr := range l.answer.Answer {
				rr.Header().Ttl = 0
			}
			l.send()
		}
	}()
	confirmed(s.Name)
	repeat := time.NewTimer(time.Second)
	defer repeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return Off
		case <-network:
			return Starting
		case <-repeat.C:
			for _, l := range links {
				l.send()
			}
		case p := <-packets:
			if !slices.Contains(links, p.link) {
				continue
			}
			if p.msg == nil {
				return Unavailable
			}
			if p.msg.Response {
				if serviceConflict(s, p.msg.Answer) || serviceConflict(s, p.msg.Extra) {
					return Conflict
				}
				continue
			}
			for _, q := range p.msg.Question {
				if slices.ContainsFunc(p.link.answer.Answer, func(rr dns.RR) bool {
					h := rr.Header()
					return strings.EqualFold(q.Name, h.Name) && (q.Qtype == dns.TypeANY || q.Qtype == h.Rrtype)
				}) {
					p.link.send()
					break
				}
			}
		}
	}
}

func serviceConflict(s dnssd.Service, records []dns.RR) bool {
	for _, rr := range records {
		srv, ok := rr.(*dns.SRV)
		if !ok || srv.Hdr.Ttl == 0 || !strings.EqualFold(srv.Hdr.Name, s.EscapedServiceInstanceName()) {
			continue
		}
		if srv.Port != uint16(s.Port) || !strings.EqualFold(srv.Target, s.Hostname()) { //nolint:gosec // The service advertises the port of a bound TCP listener (1..65535).
			return true
		}
	}
	return false
}

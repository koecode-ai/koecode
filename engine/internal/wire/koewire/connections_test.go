// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import (
	"reflect"
	"strings"
	"testing"
)

func TestConnectionSettingsCodecs(t *testing.T) {
	for name, encode := range map[string]func(Frame) ([]byte, error){"JSON": EncodeJSON, "MessagePack": Encode} {
		t.Run(name, func(t *testing.T) {
			for _, routes := range [][]DirectAddress{nil, {}, {{Kind: DirectAddressKindLocalName, Host: "box.local", Port: 8765}}} {
				status := LocalNetworkStatus{Tcp: TcpStatus{State: TcpStateOff}, Addresses: routes}
				if len(routes) > 0 {
					status.Enabled = true
					status.Tcp.State = TcpStateListening
				}
				for _, frame := range []Frame{
					NewFrame(&LocalNetworkChanged{Status: status}).WithSeq(1),
					NewFrame(RPCLocalNetworkStatus.NewResult("r", &LocalNetworkStatusResult{Status: status})),
				} {
					data, err := encode(frame)
					if err != nil {
						t.Fatal(err)
					}
					got, err := Decode(data)
					if err != nil {
						t.Fatal(err)
					}
					var actual []DirectAddress
					switch msg := got.Msg.(type) {
					case *LocalNetworkChanged:
						actual = msg.Status.Addresses
					case *RPCResult:
						result, err := RPCLocalNetworkStatus.ParseResult(msg)
						if err != nil {
							t.Fatal(err)
						}
						actual = result.Status.Addresses
					default:
						t.Fatalf("unexpected %T", msg)
					}
					if !reflect.DeepEqual(actual, routes) {
						t.Errorf("%s: addresses %#v, want %#v", got.Type, actual, routes)
					}
				}
			}
		})
	}
}

func TestConnectionSettingsBounds(t *testing.T) {
	a := DirectAddress{Kind: DirectAddressKindShortName, Host: "box", Port: 1}
	for _, tc := range []struct {
		name  string
		host  string
		port  int64
		count int
		valid bool
	}{
		{"minimum", "x", 1, 1, true}, {"maximum", strings.Repeat("x", 253), 65535, 8, true},
		{"empty host", "", 1, 1, false}, {"long host", strings.Repeat("x", 254), 1, 1, false},
		{"low port", "box", 0, 1, false}, {"high port", "box", 65536, 1, false}, {"too many", "box", 1, 9, false},
	} {
		a.Host, a.Port = tc.host, tc.port
		st := LocalNetworkStatus{Tcp: TcpStatus{State: TcpStateListening}, Enabled: true}
		for range tc.count {
			st.Addresses = append(st.Addresses, a)
		}
		r := RPCLocalNetworkStatus.NewResult("r", &LocalNetworkStatusResult{Status: st})
		if _, err := RPCLocalNetworkStatus.ParseResult(r); (err == nil) != tc.valid {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	for _, n := range []int{0, 259, 260} {
		r := RPCLocalNetworkSet.NewCall("r", &LocalNetworkSetParams{AdditionalAddress: new(strings.Repeat("x", n))})
		if _, err := RPCLocalNetworkSet.ParseParams(r); (err == nil) != (n <= 259) {
			t.Errorf("additional address length %d: %v", n, err)
		}
	}
	for _, n := range []int{0, 2048, 2049} {
		r := RPCRemoteSet.NewCall("r", &RemoteSetParams{Relay: &Relay{Kind: RelayKindOwn, URL: new(strings.Repeat("x", n))}})
		if _, err := RPCRemoteSet.ParseParams(r); (err == nil) != (n == 2048) {
			t.Errorf("relay URL length %d: %v", n, err)
		}
	}
}

func TestConnectionSettingsPatches(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		old := &RPC{Params: map[string]any{"enabled": enabled}}
		local, err := RPCLocalNetworkSet.ParseParams(old)
		if err != nil || local.Enabled == nil || *local.Enabled != enabled || local.AdditionalAddress != nil {
			t.Fatalf("local: %+v, %v", local, err)
		}
		remote, err := RPCRemoteSet.ParseParams(old)
		if err != nil || remote.Enabled == nil || *remote.Enabled != enabled || remote.Relay != nil {
			t.Fatalf("remote: %+v, %v", remote, err)
		}
	}
	local, err := RPCLocalNetworkSet.ParseParams(RPCLocalNetworkSet.NewCall("r", &LocalNetworkSetParams{AdditionalAddress: new("")}))
	if err != nil || local.Enabled != nil || local.AdditionalAddress == nil || *local.AdditionalAddress != "" {
		t.Fatalf("clear: %+v, %v", local, err)
	}
	remote, err := RPCRemoteSet.ParseParams(RPCRemoteSet.NewCall("r", &RemoteSetParams{Relay: &Relay{Kind: RelayKindNone}}))
	if err != nil || remote.Enabled != nil || remote.Relay == nil || remote.Relay.Kind != RelayKindNone {
		t.Fatalf("relay only: %+v, %v", remote, err)
	}
}

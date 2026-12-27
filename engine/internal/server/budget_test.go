// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// A KoeWire call gets its result budget (max_frame_bytes less the envelope and
// its id), and a result that does not fit in a frame is answered internal
// instead of being sent: the connection stays open.
func TestKoeWireResultBudgetAndFrameLimit(t *testing.T) {
	f := newFixture(t, nil)
	budgets := make(chan int, 4)
	// terminal.subscribe is not served by this fixture (no Dispatcher):
	// its result carries bytes of any size.
	rpc.Handle(f.srv.Registry(), koewire.RPCTerminalSubscribe, func(c rpc.Call, p *koewire.TerminalSubscribeParams) (*koewire.TerminalSubscribeResult, error) {
		budgets <- c.ResultBudget
		n := 16
		if p.Slot == "huge" {
			n = server.KoeWireMaxFrameBytes
		}
		return &koewire.TerminalSubscribeResult{Buffer: make([]byte, n), Cols: 80, Rows: 24}, nil
	})
	for _, binary := range []bool{true, false} {
		t.Run(map[bool]string{true: "msgpack", false: "json"}[binary], func(t *testing.T) {
			c := testclient.ConnectKoeWire(t, f.dialLocal(t), binary)
			res := c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: "s", Slot: "huge"})
			if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInternal {
				t.Fatalf("a result larger than a frame answered %+v", res)
			}
			b := <-budgets
			if b <= server.KoeWireMaxFrameBytes-8<<10 || b >= server.KoeWireMaxFrameBytes {
				t.Errorf("result budget %d, want a little below %d", b, server.KoeWireMaxFrameBytes)
			}
			res = c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: "s", Slot: "small"})
			if v, err := koewire.RPCTerminalSubscribe.ParseResult(res); err != nil || len(v.Buffer) != 16 {
				t.Fatalf("the connection after a large result: %+v %v", res, err)
			}
			<-budgets
		})
	}
}

// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestRPCAnsweredWhenTheClientQueueIsFull(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	// A round trip: the client's worker is running.
	c.Call(koewire.MethodEnginePing, nil)
	conns := f.srv.Conns()
	if len(conns) != 1 {
		t.Fatalf("%d connections", len(conns))
	}
	release := f.d.BlockWorker(conns[0])

	// project.list runs on the connection's queue (x-concurrency ordered);
	// engine.ping would be answered inline.
	n := server.ClientQueueSize + 1
	for i := range n {
		c.SendKoeWire(koewire.RPCProjectList.NewCall(fmt.Sprintf("p%d", i), &koewire.ProjectListParams{}))
	}
	// The one that finds the queue full is answered at once, with its id.
	last := fmt.Sprintf("p%d", n-1)
	res, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, c, nil)
	if res.ID != last || res.Error == nil {
		release()
	}
	if res.ID != last || res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable || res.Error.Message == "" {
		t.Fatalf("rpc_result %+v (error %+v), want %s unavailable", res, res.Error, last)
	}
	release()
	got := map[string]bool{}
	for len(got) < n-1 {
		r, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, c, nil)
		if r.Error != nil || r.ID == last {
			t.Fatalf("rpc_result %+v (error %+v)", r, r.Error)
		}
		got[r.ID] = true
	}
}

func TestMalformedRPCIsAnsweredWithItsID(t *testing.T) {
	f := newFixture(t, nil)
	for _, binary := range []bool{false, true} {
		c := testclient.ConnectKoeWire(t, f.dialLocal(t), binary)
		id := fmt.Sprintf("bad-%v", binary)
		// No method: it does not decode as an rpc.
		var data []byte
		if binary {
			data = []byte{0x82, 0xa4, 't', 'y', 'p', 'e', 0xa3, 'r', 'p', 'c', 0xa2, 'i', 'd'}
			data = append(data, byte(0xa0|len(id)))
			data = append(data, id...)
		} else {
			data = []byte(`{"type":"rpc","id":"` + id + `"}`)
		}
		if err := c.SendRaw(ctxT(t), data, binary); err != nil {
			t.Fatal(err)
		}
		res, _ := testclient.ExpectKoeWire[koewire.RPCResult](t, c, nil)
		if res.ID != id || res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
			t.Fatalf("rpc_result %+v (error %+v), want %s invalid_params", res, res.Error, id)
		}
		// One without a readable id is dropped, and the connection goes on.
		if err := c.SendRaw(ctxT(t), []byte(`{"type":"rpc","id":7}`), false); err != nil {
			t.Fatal(err)
		}
		c.SendKoeWire(koewire.RPCEnginePing.NewCall("alive", &koewire.EnginePingParams{}))
		fr, r, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatal(err)
		}
		if res, ok := fr.Msg.(*koewire.RPCResult); !ok || res.ID != "alive" || r.Binary != binary {
			t.Fatalf("got %s (binary %v), want the engine.ping result", fr.Type, r.Binary)
		}
	}
}

func TestQueuedPromptsSurviveTheirClient(t *testing.T) {
	turn := []script.Step{script.Say("R: {{prompt}}"), script.Stop()}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{turn, turn}})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	a.Call(koewire.MethodEnginePing, nil)
	conns := f.srv.Conns()
	if len(conns) != 1 {
		t.Fatalf("%d connections", len(conns))
	}
	conn := conns[0]
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, a, koewireCreateProject(t, a, f.cwd))

	// The first prompt is being typed (the worker is busy) when the client
	// goes away; the two it sent after wait in its queue.
	release := f.d.BlockWorker(conn)
	for i, text := range []string{"uno", "dos"} {
		a.SendKoeWire(koewire.RPCSessionSend.NewCall(fmt.Sprintf("q%d", i), &koewire.SessionSendParams{SessionID: id, MessageID: fmt.Sprintf("Q%d", i), Text: text}))
	}
	a.Close()
	testutil.Eventually(t, "the closed client's connection to end", 5*time.Second, func() bool { return conn.Context().Err() != nil })
	release()

	reply := func(text string) func(*koewire.ChatUpsert) bool {
		return func(m *koewire.ChatUpsert) bool {
			return m.Item.SessionID == id && m.Item.Assistant != nil && m.Item.Assistant.Text == text
		}
	}
	testclient.ExpectKoeWire(t, b, reply("R: uno"))
	testclient.ExpectKoeWire(t, b, reply("R: dos"))
}

// session.queue answers with the reader's entries, and an empty list
// without a reader.
func TestSessionQueueRPC(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	res := c.Call(koewire.MethodSessionQueue, &koewire.SessionQueueParams{SessionID: sessionA})
	if res.Error != nil {
		t.Fatalf("session.queue: %v", res.Error)
	}
	if es, ok := res.Result["entries"].([]any); !ok || len(es) != 0 {
		t.Fatalf("result %v, want no entries", res.Result)
	}
	f.d.SetQueueReader(func(id string) []koewire.QueueEntry {
		if id != sessionA {
			return nil
		}
		return []koewire.QueueEntry{{ID: "q1", Sender: koewire.QueueSender{Kind: koewire.QueueSenderKindKoe}, Kind: koewire.QueueEntryKindKoe, Excerpt: "hola", Waiting: koewire.QueueWaitingUser}}
	})
	res = c.Call(koewire.MethodSessionQueue, &koewire.SessionQueueParams{SessionID: strings.ToUpper(sessionA)})
	es, ok := res.Result["entries"].([]any)
	if res.Error != nil || !ok || len(es) != 1 || es[0].(map[string]any)["id"] != "q1" {
		t.Fatalf("result %v (%v), want q1", res.Result, res.Error)
	}
}

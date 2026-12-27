// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/recfile"
)

// A replay over ACP (`qwen --acp`) plays the recording's ACP start with
// recfile.RPCReplay, as fakeacp plays its recordings: each message of the
// client that matches the next recorded one gets what the CLI sent after
// it, its hooks posted in their place. The conversation is the one
// session/load names (or a new id at session/new), the project its cwd.
// The hooks the CLI posted before the client's first message are posted
// at the start, those after its last message once stdin ends (closing the
// CLI fires SessionEnd). A request that matches nothing is answered
// "method not found".

// acpReplay is a replay over ACP.
type acpReplay struct {
	log   *logger
	hooks hooks
	rpc   recfile.RPCReplay
	v     values
	out   *bufio.Writer
	// first and last are the hooks before the first message of the
	// client and after the CLI's last message.
	first, last []recordings.Line
}

func replayACP(rec *recordings.Recording, log *logger) int {
	seg := pick(segments(rec), recordings.TransportACP, false)
	if seg == nil {
		fakekit.Exit(errSetup, "fakeqwen: recording", rec.Meta.Name, "has no ACP start")
	}
	h, err := readHooks()
	if err != nil {
		fakekit.Exit(errSetup, "fakeqwen: system defaults:", err)
	}
	cwd, _ := os.Getwd()
	r := &acpReplay{log: log, hooks: h, v: newValues("", cwd, "", h.url(), ""), out: bufio.NewWriter(os.Stdout)}
	r.rpc = recfile.RPCReplay{Steps: r.steps(seg.lines), Expand: r.v.expandFunc()}
	log.printf("replay %s --acp pid %d", rec.Meta.Name, os.Getpid())
	r.fireAll(r.first)
	r.serve()
	r.fireAll(r.last)
	return 0
}

// steps are the recorded messages as recfile steps; a hook the CLI posted
// between two of its messages is one of the step's messages, its line
// whole (send tells it apart).
func (r *acpReplay) steps(lines []recordings.Line) []recfile.RPCStep {
	var steps []recfile.RPCStep
	var pending []json.RawMessage
	for _, l := range lines {
		switch {
		case l.Kind == recordings.KindACP && l.From == recordings.FromClient:
			if len(steps) > 0 {
				steps[len(steps)-1].Server = append(steps[len(steps)-1].Server, pending...)
			}
			pending = nil
			steps = append(steps, recfile.RPCStep{Client: l.Data})
		case l.Kind == recordings.KindACP:
			if len(steps) == 0 {
				continue
			}
			steps[len(steps)-1].Server = append(steps[len(steps)-1].Server, pending...)
			steps[len(steps)-1].Server = append(steps[len(steps)-1].Server, l.Data)
			pending = nil
		case l.Kind == recordings.KindHook && len(steps) == 0:
			r.first = append(r.first, l)
		case l.Kind == recordings.KindHook:
			b, _ := json.Marshal(l)
			pending = append(pending, b)
		}
	}
	for _, b := range pending {
		var l recordings.Line
		_ = json.Unmarshal(b, &l)
		r.last = append(r.last, l)
	}
	return steps
}

// expandFunc is Expand for recfile.RPCReplay: it reads v when it runs, so
// a session named later is in it.
func (v *values) expandFunc() func([]byte) []byte {
	return func(b []byte) []byte { return v.expand(b) }
}

// serve reads the client's messages from stdin until it ends.
func (r *acpReplay) serve() {
	br := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if t := bytes.TrimSpace(line); len(t) > 0 {
			r.handle(recfile.DecodeRPC(t))
		}
		if err != nil {
			r.log.printf("stdin closed")
			return
		}
	}
}

func (r *acpReplay) handle(m recfile.RPCMessage) {
	r.log.printf("acp %s %s", m.Method, m.ID)
	i, _ := r.rpc.Match(m)
	if i < 0 {
		if m.IsRequest() {
			r.send(fmt.Appendf(nil, `{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"not in the recording: %s"}}`, m.ID, jsonrpc.CodeMethodNotFound, m.Method))
		}
		return
	}
	if m.Method == "session/new" || m.Method == "session/load" {
		r.name(m)
	}
	for _, b := range r.rpc.Server(i) {
		var l recordings.Line
		if json.Unmarshal(b, &l) == nil && l.Kind == recordings.KindHook {
			r.hooks.fire(r.log, l.Hook, l.Body)
			continue
		}
		r.send(b)
	}
}

// name sets the replay's conversation, project and koecode server from
// session/new's or session/load's params.
func (r *acpReplay) name(m recfile.RPCMessage) {
	var p struct {
		Cwd        string `json:"cwd"`
		SessionID  string `json:"sessionId"`
		MCPServers []struct {
			Name    string `json:"name"`
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal(m.Params, &p)
	session := p.SessionID
	if session == "" {
		session = ids.UUID()
	}
	mcp := ""
	for _, s := range p.MCPServers {
		if s.Name == "koecode" {
			mcp = s.Command
		}
	}
	r.v.rep = newValues(session, p.Cwd, "", r.hooks.url(), mcp).rep
	r.log.printf("session %s", session)
}

// fireAll posts the hooks of lines.
func (r *acpReplay) fireAll(lines []recordings.Line) {
	for _, l := range lines {
		r.hooks.fire(r.log, l.Hook, r.v.expand(l.Body))
	}
}

func (r *acpReplay) send(b []byte) {
	r.out.Write(append(b, '\n'))
	r.out.Flush()
}

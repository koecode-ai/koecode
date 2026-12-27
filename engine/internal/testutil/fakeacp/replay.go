// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/testutil/fakeacp/recordings"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/recfile"
)

// replay plays a recording of a real agent ($FAKEACP_RECORDING): a
// message of the client that matches the next step of the recording (the
// same method, or a response with the same id) gets the messages the real
// agent sent after it, with the placeholders filled in. A step may be
// passed over when its client message is a notification or a request
// the agent answered with an error, so a client that does not send them
// still plays the rest. A request that matches nothing is answered
// "method not found", naming the method, and a notification is dropped.
//
// The recorded session ({{session}}) becomes a new id at session/new;
// {{dir}} is the cwd the client gave, {{koecode_mcp}} the command of its
// koecode MCP server, the root, home and installation folders are named
// after the cwd's parent, and recfile.Time is now. Every recfile.UUID(n)
// gets a new id, the same all along the replay. The agent's own requests
// keep their recorded ids, which the client's answers carry back; the
// agent's answer to a request of the client carries that request's id,
// in whichever step it comes (session/prompt's comes after the turn's
// permissions).
type replay struct {
	a   *agent
	rpc recfile.RPCReplay
	ids func(n int) string
	// rep fills in the placeholders but the ids, once session/new came.
	rep *strings.Replacer
}

func newReplay(a *agent, rec *recordings.Recording) *replay {
	rp := &replay{a: a, rep: strings.NewReplacer(),
		ids: recfile.NewIDs(func() string {
			var b [16]byte
			_, _ = rand.Read(b[:])
			b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
			h := hex.EncodeToString(b[:])
			return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
		})}
	rp.rpc = recfile.RPCReplay{Steps: rec.Steps, Expand: func(raw []byte) []byte { return []byte(rp.expand(raw)) }}
	return rp
}

// serve reads stdin until it ends, logging every line and playing it.
func (rp *replay) serve() {
	br := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if t := bytes.TrimSpace(line); len(t) > 0 {
			rp.a.logMessage(t)
			rp.handle(recfile.DecodeRPC(t))
		}
		if err != nil {
			return
		}
	}
}

func (rp *replay) handle(m recfile.RPCMessage) {
	if req, ok := rp.rpc.Asked(m); ok {
		got := &script.AnswerGot{Method: req.Method, Params: req.Params, Result: m.Result}
		if len(m.Error) > 0 {
			got.Error = &script.Error{}
			_ = json.Unmarshal(m.Error, got.Error)
		}
		rp.a.log(script.Received{Answer: got})
	}
	i, _ := rp.rpc.Match(m)
	if i < 0 {
		if m.IsRequest() {
			rp.send(fmt.Appendf(nil, `{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"not in the recording: %s"}}`, m.ID, jsonrpc.CodeMethodNotFound, m.Method))
		}
		return
	}
	if m.Method == "session/new" {
		rp.newSession(m.Params)
	}
	for _, out := range rp.rpc.Server(i) {
		rp.send(out)
	}
}

// newSession names the replay's session and folders after session/new's
// params.
func (rp *replay) newSession(params json.RawMessage) {
	var p struct {
		Cwd        string `json:"cwd"`
		MCPServers []struct {
			Name    string `json:"name"`
			Command string `json:"command"`
		} `json:"mcpServers"`
	}
	_ = json.Unmarshal(params, &p)
	mcp := ""
	for _, s := range p.MCPServers {
		if s.Name == "koecode" {
			mcp = s.Command
		}
	}
	root := filepath.Dir(p.Cwd)
	session := fmt.Sprintf("fakeacp-replay-%d", os.Getpid())
	rp.rep = recordings.Replacer(session, p.Cwd, filepath.Join(root, "home"), root, mcp, filepath.Join(root, "install"))
}

// expand is raw, recorded, with this replay's values in its placeholders.
func (rp *replay) expand(raw []byte) string {
	return recfile.Expand(rp.rep.Replace(string(raw)), func() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }, rp.ids)
}

func (rp *replay) send(b []byte) {
	_, _ = rp.a.out.Write(append(b, '\n'))
}

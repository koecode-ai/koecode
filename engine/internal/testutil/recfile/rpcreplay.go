// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import "encoding/json"

// RPCReplay plays the other side of a JSON-RPC recording (an ACP agent, an
// app-server) to a client: a message of the client that matches the next
// step (SameRPC: the same method, or a response with the same id) gets the
// messages the other side sent after it, with the placeholders filled in
// (Expand). A step may be passed over when its client message is a
// notification or a request answered with an error (SkippableRPC), so a
// client that does not send them still plays the rest.
//
// The other side's own requests keep their recorded ids, which the
// client's answers carry back; its answer to a request of the client
// carries that request's id, in whichever step it comes.
type RPCReplay struct {
	Steps []RPCStep
	// Expand is a recorded message with this replay's values in its
	// placeholders.
	Expand func(raw []byte) []byte

	next int
	// client is the client's own id of each recorded request id.
	client map[string]json.RawMessage
	// asked is each request of the other side sent, by id.
	asked map[string]RPCMessage
}

// Match matches m, the client's message now, to the next step: its index
// and its client message as recorded (placeholders filled in), or -1 when
// m matches none. The caller then sends Server(step).
func (rp *RPCReplay) Match(m RPCMessage) (step int, c RPCMessage) {
	if rp.client == nil {
		rp.client, rp.asked = map[string]json.RawMessage{}, map[string]RPCMessage{}
	}
	decode := func(raw json.RawMessage) RPCMessage { return DecodeRPC(rp.Expand(raw)) }
	i, c := NextRPCStep(rp.Steps, rp.next, m, decode, SameRPC, SkippableRPC)
	if i < 0 {
		return -1, RPCMessage{}
	}
	rp.next = i + 1
	if c.IsRequest() {
		rp.client[string(c.ID)] = m.ID
	}
	return i, c
}

// Server is the messages of step i, the one Match gave, expanded, with the
// client's id on the answers to its requests, in their order. Expand is
// read now, so a value Match's caller set (a session named at session/new)
// is in them.
func (rp *RPCReplay) Server(i int) [][]byte {
	var out [][]byte
	for _, raw := range rp.Steps[i].Server {
		b := rp.Expand(raw)
		switch r := DecodeRPC(b); {
		case r.IsResponse():
			if id, ok := rp.client[string(r.ID)]; ok {
				b = WithID(b, id)
			}
		case r.IsRequest():
			rp.asked[string(r.ID)] = r
		}
		out = append(out, b)
	}
	return out
}

// Asked is the request of the other side that m, a response of the
// client, answers (false when m answers none it sent).
func (rp *RPCReplay) Asked(m RPCMessage) (RPCMessage, bool) {
	if !m.IsResponse() {
		return RPCMessage{}, false
	}
	req, ok := rp.asked[string(m.ID)]
	return req, ok
}

// SkippableRPC reports whether a replay may pass over the recorded step st
// whose client message is c: a notification, or a request the other side
// answered with an error.
func SkippableRPC(c RPCMessage, st RPCStep) bool {
	if c.IsNotification() {
		return true
	}
	r, ok := RecordedAnswer(st, c)
	return ok && len(r.Error) > 0
}

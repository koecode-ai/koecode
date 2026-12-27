// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"encoding/json"
	"io"
)

// The JSON-RPC conversations recorded over a pipe (Codex's app-server, the
// ACP agents): every message the client sent, each followed by the
// messages the other side (the server, the agent) sent until the client's
// next one. A client message and the messages after it are an RPCStep.

// RPCLine is one message of a JSON-RPC recording.
type RPCLine struct {
	Kind string `json:"kind"`
	// Message is the JSON-RPC message as it crossed the pipe.
	Message json.RawMessage `json:"message"`
	// Lookup is set on a client line that is a lookup (a read the
	// recorder made to check the state, not a step): the whole response
	// message the other side answered it with.
	Lookup json.RawMessage `json:"lookup,omitempty"`
}

// RPCMessage is a decoded JSON-RPC message: a request (Method and ID), a
// notification (Method, no ID) or a response (ID with Result or Error).
type RPCMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

// IsRequest reports whether m is a request (it has a method and an id).
func (m RPCMessage) IsRequest() bool { return m.Method != "" && len(m.ID) > 0 }

// IsNotification reports whether m is a notification.
func (m RPCMessage) IsNotification() bool { return m.Method != "" && len(m.ID) == 0 }

// IsResponse reports whether m is a response.
func (m RPCMessage) IsResponse() bool { return m.Method == "" && len(m.ID) > 0 }

// DecodeRPC decodes raw as an RPCMessage (the zero one when it is not
// JSON).
func DecodeRPC(raw []byte) RPCMessage {
	var m RPCMessage
	_ = json.Unmarshal(raw, &m)
	return m
}

// RPCLookup is a read the recorder made and what the other side answered.
type RPCLookup struct {
	Request  json.RawMessage
	Response json.RawMessage
}

// RPCStep is one client message of a recording and the messages of the
// other side that followed it until the next one.
type RPCStep struct {
	Client  json.RawMessage
	Server  []json.RawMessage
	Lookups []RPCLookup
}

// ParseRPC reads a JSON-RPC recording from r: its meta line into meta,
// its lines of kind client (a step, or a lookup of the last one) and of
// kind server (a message of the last step) into steps.
func ParseRPC(r io.Reader, meta any, client, server string) ([]RPCStep, error) {
	var steps []RPCStep
	err := Read(r, meta, func(l RPCLine) string { return l.Kind }, map[string]func(RPCLine) error{
		client: func(l RPCLine) error {
			if len(l.Lookup) == 0 {
				steps = append(steps, RPCStep{Client: l.Message})
				return nil
			}
			return AddToLast(steps, "lookup", func(s *RPCStep) {
				s.Lookups = append(s.Lookups, RPCLookup{Request: l.Message, Response: l.Lookup})
			})
		},
		server: func(l RPCLine) error {
			return AddToLast(steps, server+" message", func(s *RPCStep) { s.Server = append(s.Server, l.Message) })
		},
	})
	return steps, err
}

// RPCServerMessages is every message of the other side in steps, in
// order.
func RPCServerMessages(steps []RPCStep) []RPCMessage {
	var out []RPCMessage
	for _, s := range steps {
		for _, raw := range s.Server {
			out = append(out, DecodeRPC(raw))
		}
	}
	return out
}

// NextRPCStep is the index of the step of steps, from next on, whose
// client message (decoded by decode, which fills in its placeholders)
// matches m, the message the client sent now, with that message; steps
// skip allows are passed over on the way. -1 when there is none.
func NextRPCStep(steps []RPCStep, next int, m RPCMessage, decode func(json.RawMessage) RPCMessage,
	match func(c, m RPCMessage) bool, skip func(c RPCMessage, st RPCStep) bool) (int, RPCMessage) {
	for i := next; i < len(steps); i++ {
		c := decode(steps[i].Client)
		if match(c, m) {
			return i, c
		}
		if !skip(c, steps[i]) {
			break
		}
	}
	return -1, RPCMessage{}
}

// SameRPC is the plain match of a recorded client message c and the
// client's m: the same method, or both responses with the same id.
func SameRPC(c, m RPCMessage) bool {
	if c.IsResponse() || m.IsResponse() {
		return c.IsResponse() && m.IsResponse() && string(c.ID) == string(m.ID)
	}
	return c.Method == m.Method
}

// RecordedAnswer is the response of the other side, in st, to the
// recorded client request c (false when c is no request or it was not
// answered in st).
func RecordedAnswer(st RPCStep, c RPCMessage) (RPCMessage, bool) {
	if !c.IsRequest() {
		return RPCMessage{}, false
	}
	for _, raw := range st.Server {
		if r := DecodeRPC(raw); r.IsResponse() && string(r.ID) == string(c.ID) {
			return r, true
		}
	}
	return RPCMessage{}, false
}

// WithID is the JSON-RPC message raw with id as its id.
func WithID(raw []byte, id json.RawMessage) []byte {
	var msg map[string]json.RawMessage
	if json.Unmarshal(raw, &msg) != nil {
		return raw
	}
	msg["id"] = id
	b, err := json.Marshal(msg)
	if err != nil {
		return raw
	}
	return b
}

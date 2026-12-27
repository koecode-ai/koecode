// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koewire

import "fmt"

// Hand-written helpers of the rpc envelope, and RPCMethod: each method's
// descriptor (RPCEngineInfo…) and the table RPCMethodByName reads are
// generated in rpc_gen.go.

func (e *RPCError) Error() string {
	return "rpc error " + string(e.Code) + ": " + e.Message
}

// NewRPCError builds the rpc_result that answers call id with an error.
func NewRPCError(id string, code RPCErrorCode, message string) *RPCResult {
	return &RPCResult{ID: id, Error: &RPCError{Code: code, Message: message}}
}

// rpcDecoder reads typed params and results. They travel as free values, so
// the frame's encoding is not known here: a bin field takes MessagePack bin
// ([]byte) or, as JSON text frames carry it, a base64 string.
func rpcDecoder() *decoder { return &decoder{json: true} }

// mappable is a generated struct: a message, a def, or the params or result
// of an rpc method.
type mappable interface{ toMap() map[string]any }

// ToMap is the frame map of v, a pointer to a generated struct (the params or
// result of an rpc method, a def…): what goes in rpc.params or
// rpc_result.result. ok is false for anything else; v must not be a nil
// pointer. It lets code outside this package (the rpc registry) encode a typed
// value without reflection.
func ToMap(v any) (m map[string]any, ok bool) {
	x, ok := v.(mappable)
	if !ok {
		return nil, false
	}
	return x.toMap(), true
}

// RPCMethod is an rpc method of the schema with its params and result
// types: the generated RPC<Name> (RPCSessionSend). Only those are valid; the
// zero RPCMethod names no method.
type RPCMethod[P, R any] struct {
	// name is the method's name on the wire (Method<Name>).
	name string
}

// AnyRPCMethod is an RPCMethod without its types, for the paths that go by
// the method's name: dispatch, the device rpcs the engine relays and the
// fixtures. Every RPCMethod is one.
type AnyRPCMethod interface {
	Name() string
	Info() MethodInfo
	// ParseParamsAny is ParseParams as a *P.
	ParseParamsAny(r *RPC) (any, error)
	// ParseResultAny is ParseResult as a *R.
	ParseResultAny(r *RPCResult) (any, error)
	// EncodeParams is the params map of v, which must be a *P; nil (or a
	// nil *P) is a nil map: the method called without params.
	EncodeParams(v any) (map[string]any, error)
}

// RPCMethodByName is the method name of the schema; ok is false for a name
// the schema does not list.
func RPCMethodByName(name string) (m AnyRPCMethod, ok bool) {
	m, ok = rpcByName[name]
	return m, ok
}

// generated is what every generated struct (params, result, def) can do.
type generated interface {
	mappable
	decode(d *decoder, m map[string]any) error
}

// asGenerated is p as the generated struct it is: P is always one in a
// generated RPCMethod.
func asGenerated[T any](p *T) generated { return any(p).(generated) }

// Name is the method's name on the wire.
func (m RPCMethod[P, R]) Name() string { return m.name }

// Info is what the schema says about the method: its entry in Methods.
func (m RPCMethod[P, R]) Info() MethodInfo { return Methods[m.name] }

// NewCall builds the rpc that calls the method with params; nil params is
// an rpc without them.
func (m RPCMethod[P, R]) NewCall(id string, params *P) *RPC {
	r := &RPC{ID: id, Method: m.name}
	if params != nil {
		r.Params = asGenerated(params).toMap()
	}
	return r
}

// ParseParams reads the params of an rpc that calls the method; absent
// params read as empty ones.
func (m RPCMethod[P, R]) ParseParams(r *RPC) (*P, error) {
	return decodeRPC[P](r.Params)
}

// NewResult builds the successful rpc_result of the method; a nil res is an
// empty result.
func (m RPCMethod[P, R]) NewResult(id string, res *R) *RPCResult {
	if res == nil {
		return &RPCResult{ID: id, Result: map[string]any{}}
	}
	return &RPCResult{ID: id, Result: asGenerated(res).toMap()}
}

// ParseResult reads the rpc_result of the method; an error result is
// returned as *RPCError.
func (m RPCMethod[P, R]) ParseResult(r *RPCResult) (*R, error) {
	if r.Error != nil {
		return nil, r.Error
	}
	return decodeRPC[R](r.Result)
}

func (m RPCMethod[P, R]) ParseParamsAny(r *RPC) (any, error) {
	p, err := m.ParseParams(r)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (m RPCMethod[P, R]) ParseResultAny(r *RPCResult) (any, error) {
	res, err := m.ParseResult(r)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (m RPCMethod[P, R]) EncodeParams(v any) (map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	p, ok := v.(*P)
	if !ok {
		return nil, fmt.Errorf("%s takes %T, not %T", m.name, (*P)(nil), v)
	}
	if p == nil {
		return nil, nil
	}
	return asGenerated(p).toMap(), nil
}

// decodeRPC reads a T, a generated struct, from the params or result map of
// a frame; an absent map is an empty one.
func decodeRPC[T any](v map[string]any) (*T, error) {
	if v == nil {
		v = map[string]any{}
	}
	t := new(T)
	if err := asGenerated(t).decode(rpcDecoder(), v); err != nil {
		return nil, err
	}
	return t, nil
}

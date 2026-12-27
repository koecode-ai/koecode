// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import type { Codec } from "./convert";
import { KoeWireError } from "./errors";
import type { RpcError } from "./generated/defs";
import type { Capability, RpcErrorCode } from "./generated/enums";
import type { Rpc, RpcResult } from "./generated/messages";
import type { Callee, Concurrency, Role } from "./generated/rpc";
import { KoeValue } from "./value";

/**
 * An rpc method of the KoeWire schema (schema/koewire/rpc/<method>.json), with its
 * metadata and its typed params and result. The generated
 * `RpcMethods.EngineInfo`… are these.
 */
export interface RpcMethod<P, R> {
  /** The wire name, `engine.info`. */
  readonly name: string;
  /** Who may call it (`x-auth`), in the schema's order. */
  readonly auth: readonly Role[];
  /** Who serves it (`x-callee`): the engine, or a client (device rpc). */
  readonly callee: Callee;
  /** How the engine runs it (`x-concurrency`). */
  readonly concurrency: Concurrency;
  /** The capability the method needs, if any (`x-capability`). */
  readonly capability?: Capability;
  /** Reads and writes its params. */
  readonly params: Codec<P>;
  /** Reads and writes its result. */
  readonly result: Codec<R>;
}

/** Any rpc method, for lists and lookups. */
export type AnyRpcMethod = RpcMethod<unknown, unknown>;

/** Builds a generated rpc method (frozen). */
export function rpcMethod<P, R>(m: RpcMethod<P, R>): RpcMethod<P, R> {
  return Object.freeze(m);
}

/** The typed value read from an rpc, or why it could not be read. */
export type RpcRead<T> =
  | { readonly ok: true; readonly value: T }
  | { readonly ok: false; readonly error: KoeWireError };

/** The answer to a call: its typed result, its error, or a result that could not be read. */
export type RpcOutcome<R> =
  | { readonly kind: "ok"; readonly result: R }
  | { readonly kind: "error"; readonly error: RpcError }
  | { readonly kind: "malformed"; readonly error: KoeWireError };

function read<T>(codec: Codec<T>, v: KoeValue): RpcRead<T> {
  try {
    return { ok: true, value: codec.fromValue(v) };
  } catch (e) {
    if (e instanceof KoeWireError) return { ok: false, error: e };
    return { ok: false, error: KoeWireError.malformed(e instanceof Error ? e.message : String(e)) };
  }
}

const emptyMap: ReadonlyMap<string, KoeValue> = new Map();

/** The rpc that calls `method` with `params`. */
export function rpcCall<P>(id: string, method: RpcMethod<P, unknown>, params: P): Rpc {
  return { type: "rpc", id, method: method.name, params: KoeValue.asMap(method.params.toValue(params)) ?? emptyMap };
}

/** The params of an rpc that calls `method` (it never throws). */
export function rpcParams<P>(rpc: Rpc, method: RpcMethod<P, unknown>): RpcRead<P> {
  return read(method.params, KoeValue.obj(rpc.params ?? emptyMap));
}

/** The successful rpc_result that answers call `id` of `method`. */
export function rpcSuccess<R>(id: string, method: RpcMethod<unknown, R>, result: R): RpcResult {
  return { type: "rpc_result", id, result: KoeValue.asMap(method.result.toValue(result)) ?? emptyMap };
}

/** The rpc_result that answers call `id` with an error. */
export function rpcFailure(id: string, code: RpcErrorCode, message: string): RpcResult {
  return { type: "rpc_result", id, error: { code, message } };
}

/** The answer of `method` in an rpc_result: its result, its error, or why the result could not be read (it never throws). */
export function rpcOutcome<R>(result: RpcResult, method: RpcMethod<unknown, R>): RpcOutcome<R> {
  if (result.error !== undefined) return { kind: "error", error: result.error };
  const r = read(method.result, KoeValue.obj(result.result ?? emptyMap));
  return r.ok ? { kind: "ok", result: r.value } : { kind: "malformed", error: r.error };
}

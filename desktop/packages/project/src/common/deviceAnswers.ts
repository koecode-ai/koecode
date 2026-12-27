/*
 * The pieces every device call of this package uses (`webview.*`, `editor.*`): its answers, its params as the iPhone
 * reads them, and the session it is for. The answers' texts are protocol text (English, never on screen).
 */
import type { DeviceAnswer, DeviceCall, RpcFields } from "@koe/koewire-client";
import { type SessionRef, sessionRef } from "@koe/state";
import { KoeValue, type RpcErrorCode } from "@koecode/koewire";

const UUID = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/;

/** A result with `fields` (nested objects and arrays become maps and lists; undefined fields are left out). */
export function result(fields: Record<string, unknown>): DeviceAnswer {
  return {
    kind: "result",
    value: new Map(Object.entries(fields).flatMap(([key, value]) => (value === undefined ? [] : [[key, KoeValue.of(value)] as const]))),
  };
}

export function failure(code: RpcErrorCode, message: string): DeviceAnswer {
  return { kind: "error", code, message };
}

/** A string param, undefined when missing, not a string or empty (the iPhone takes an empty one as missing). */
export function text(params: RpcFields | undefined, key: string): string | undefined {
  const value = params?.get(key);
  return value?.kind === "str" && value.value !== "" ? value.value : undefined;
}

/** An integer param over 0, undefined otherwise (the engine sends only those; the Mac drops the rest). */
export function positive(params: RpcFields | undefined, key: string): number | undefined {
  const value = params?.get(key);
  if (value?.kind !== "int") return undefined;
  const n = Number(value.value);
  return n > 0 ? n : undefined;
}

/** The session the call is for (`session_id` of the engine that calls); undefined when missing or not a UUID. */
export function sessionOf(call: DeviceCall): SessionRef | undefined {
  const id = text(call.params, "session_id");
  return id !== undefined && UUID.test(id) ? sessionRef(call.engineId, id.toLowerCase()) : undefined;
}

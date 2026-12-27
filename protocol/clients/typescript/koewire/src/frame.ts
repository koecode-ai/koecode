// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { KoeContext, Unknown } from "./convert";
import { KoeWireError } from "./errors";
import type { Capability } from "./generated/enums";
import { messageCodec, type Message } from "./generated/registry";
import { jsonRead, jsonWrite } from "./json";
import { msgpackRead, msgpackWrite } from "./msgpack";
import { KoeValue } from "./value";

/** Who sends a message. */
export type Direction = "s2c" | "c2s" | "both";

/** A message of the KoeWire catalog, as the schema describes it (extensions x-*). */
export interface MessageInfo {
  readonly direction: Direction;
  /** Not an event: carries no `seq` and is never replayed by resync. */
  readonly ephemeral: boolean;
  /** Documentation area. */
  readonly area: string;
  /** Capability the message needs, if any. */
  readonly capability?: Capability;
}

/**
 * A message of a type this version does not know (or of a known type that
 * failed to read; see {@link Frame.decodeError}): its type and its fields,
 * without `type` and `seq`.
 */
export interface UnknownMessage {
  readonly type: typeof Unknown;
  /** The frame's `type`, as it came. */
  readonly rawType: string;
  /** The frame's fields, without `type` and `seq`. */
  readonly fields: ReadonlyMap<string, KoeValue>;
}

/**
 * One protocol KoeWire frame: a flat map with `type` (`session.patch`), the
 * engine's sequence number `seq` (events only, at least 1), and the fields of
 * the message.
 */
export interface Frame {
  readonly message: Message;
  /** The engine's sequence number: present on events, absent on every other frame. */
  readonly seq?: number;
  /**
   * Set by {@link decodeFrame} when the frame has a known type but could not
   * be read as it (a required field missing, a field of the wrong type, a
   * nil): `message` is then an {@link UnknownMessage}, so the caller can log
   * it and go on.
   */
  readonly decodeError?: KoeWireError;
}

/** What {@link decodeFrame} read: a frame, or why the bytes are not one. */
export type DecodeResult =
  | { readonly ok: true; readonly frame: Frame }
  | { readonly ok: false; readonly error: KoeWireError };

/** The wire `type` of a message (the raw type of an unknown one). */
export function messageType(m: Message): string {
  return m.type === Unknown ? m.rawType : m.type;
}

/** The wire `type` of a frame. */
export function frameType(f: Frame): string {
  return messageType(f.message);
}

/**
 * Whether the bytes start like a MessagePack map (fixmap, map16 or map32):
 * binary frames are told from JSON ones this way.
 */
export function isMessagePack(bytes: Uint8Array): boolean {
  if (bytes.length === 0) return false;
  const c = bytes[0]!;
  return (c >= 0x80 && c <= 0x8f) || c === 0xde || c === 0xdf;
}

function isJsonObject(bytes: Uint8Array): boolean {
  for (const c of bytes) {
    if (c === 0x20 || c === 0x09 || c === 0x0a || c === 0x0d) continue;
    return c === 0x7b;
  }
  return false;
}

const utf8Decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
const utf8Encoder = new TextEncoder();

/**
 * Reads one frame: MessagePack bytes, or JSON (as text, or as its UTF-8
 * bytes), with the strict rules of schema/koewire/README.md «Encoding». It never
 * throws. A type this version does not know is an {@link UnknownMessage}
 * without error; a known type that fails to read is an {@link UnknownMessage}
 * with `decodeError` set. Only bytes that are not a frame at all (or whose
 * `type` or `seq` are wrong) give `ok: false`.
 */
export function decodeFrame(data: Uint8Array | string): DecodeResult {
  try {
    if (typeof data === "string") return decodeFrameValue(jsonRead(data), true);
    if (isMessagePack(data)) return decodeFrameValue(msgpackRead(data), false);
    if (isJsonObject(data)) {
      let text: string;
      try {
        text = utf8Decoder.decode(data);
      } catch {
        throw KoeWireError.malformed("json: not UTF-8");
      }
      return decodeFrameValue(jsonRead(text), true);
    }
    return { ok: false, error: KoeWireError.notAFrame() };
  } catch (e) {
    return { ok: false, error: asWireError(e) };
  }
}

/**
 * {@link decodeFrame} for a frame already read into a value. With `json`, bin
 * fields are read from base64 strings; without it, from MessagePack bin.
 */
export function decodeFrameValue(value: KoeValue, json: boolean): DecodeResult {
  if (value.kind !== "obj") return { ok: false, error: KoeWireError.notAFrame() };
  const all = value.value;
  const t = all.get("type");
  if (t?.kind !== "str" || t.value === "") return { ok: false, error: KoeWireError.noType() };
  const type = t.value;
  let seq: number | undefined;
  const s = all.get("seq");
  if (s !== undefined) {
    // A nil seq is an error like any other nil field.
    if (s.kind !== "int" || typeof s.value !== "number" || s.value < 1) {
      return { ok: false, error: KoeWireError.badSeq(type) };
    }
    seq = s.value;
  }
  const fields = new Map(all);
  fields.delete("type");
  fields.delete("seq");
  const rest = KoeValue.obj(fields);
  const unknown = (): UnknownMessage => ({ type: Unknown, rawType: type, fields });
  const codec = messageCodec(type);
  let message: Message;
  let decodeError: KoeWireError | undefined;
  if (codec === undefined) {
    message = unknown();
  } else {
    try {
      message = codec.read(rest, KoeContext.frame(json));
    } catch (e) {
      message = unknown();
      decodeError = asWireError(e);
    }
  }
  const frame: Frame = {
    message,
    ...(seq === undefined ? {} : { seq }),
    ...(decodeError === undefined ? {} : { decodeError }),
  };
  return { ok: true, frame };
}

function asWireError(e: unknown): KoeWireError {
  if (e instanceof KoeWireError) return e;
  // A RangeError of a value out of range, or a stack overflow: still a bad frame.
  return KoeWireError.malformed(e instanceof Error ? e.message : String(e));
}

/** The fields of a message as a map (without `type`). */
export function messageToValue(m: Message): KoeValue {
  if (m.type === Unknown) return KoeValue.obj(m.fields);
  const codec = messageCodec(m.type);
  if (codec === undefined) throw new TypeError(`koewire: no codec for message ${m.type}`);
  return codec.toValue(m);
}

/** The frame as one map: the message's fields, `type` and `seq`. */
export function frameToValue(f: Frame): KoeValue {
  if (f.seq !== undefined && !(Number.isSafeInteger(f.seq) && f.seq >= 1)) {
    throw new RangeError("koewire: seq must be an integer of at least 1");
  }
  const m = new Map(KoeValue.asMap(messageToValue(f.message)));
  m.set("type", KoeValue.str(frameType(f)));
  if (f.seq !== undefined) m.set("seq", KoeValue.int(f.seq));
  return KoeValue.obj(m);
}

/**
 * The frame as MessagePack: keys as the schema names them, absent optionals
 * omitted, integers in their shortest form, bin fields as bin, numbers as
 * float64, map keys sorted.
 */
export function encodeFrame(f: Frame): Uint8Array {
  return msgpackWrite(frameToValue(f));
}

/** The frame as JSON text (bin fields as base64 strings). */
export function encodeFrameJson(f: Frame): string {
  return jsonWrite(frameToValue(f));
}

/** The frame as JSON, in UTF-8 bytes. */
export function encodeFrameJsonBytes(f: Frame): Uint8Array {
  return utf8Encoder.encode(encodeFrameJson(f));
}

/** The frame of a message: `seq` only for the engine's events. */
export function frameOf(message: Message, seq?: number): Frame {
  return seq === undefined ? { message } : { message, seq };
}

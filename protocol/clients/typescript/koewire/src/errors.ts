// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

/** What went wrong while reading a frame. */
export type KoeWireErrorKind =
  /** The bytes are neither a MessagePack map nor a JSON object. */
  | "not_a_frame"
  /** The frame has no `type` string. */
  | "no_type"
  /** The frame's `seq` is not an integer of at least 1. */
  | "bad_seq"
  /** The MessagePack or JSON is broken. */
  | "malformed"
  /** A field could not be read: see `path` and `reason`. */
  | "field";

/**
 * An error of the codec. `message` is the text for logs; `kind` says what
 * failed, and a field error names the field with a dotted `path` from the
 * message (`sessions.3.state`).
 */
export class KoeWireError extends Error {
  readonly kind: KoeWireErrorKind;
  /** The dotted path of the field (kind `field`), or the frame's type (kind `bad_seq`). */
  readonly path: string;
  /** Why it failed: the detail of `malformed`, the reason of `field`. */
  readonly reason: string;

  constructor(kind: KoeWireErrorKind, message: string, path = "", reason = "") {
    super(message);
    this.name = "KoeWireError";
    this.kind = kind;
    this.path = path;
    this.reason = reason;
  }

  static notAFrame(): KoeWireError {
    return new KoeWireError("not_a_frame", "koewire: not a MessagePack map or JSON object");
  }

  static noType(): KoeWireError {
    return new KoeWireError("no_type", "koewire: frame without type");
  }

  static badSeq(type: string): KoeWireError {
    return new KoeWireError("bad_seq", `koewire: ${type}: seq is not an integer >= 1`, type);
  }

  static malformed(detail: string): KoeWireError {
    return new KoeWireError("malformed", `koewire: ${detail}`, "", detail);
  }

  static field(path: string, reason: string): KoeWireError {
    return new KoeWireError("field", `koewire: ${path}: ${reason}`, path, reason);
  }
}

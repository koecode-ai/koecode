// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

/**
 * A free MessagePack/JSON value of protocol KoeWire: the `x-any` fields of the
 * schema, the fields of an unknown message, and the middle step of the codecs.
 * `nil` is a value only inside free values: a typed field sent as nil is a
 * read error in KoeWire (absent fields are omitted).
 *
 * Integers are kept apart from doubles, so a value re-encodes byte for byte.
 * An integer is a `number` when it is a safe JavaScript integer
 * (±(2^53 − 1)) and an exact `bigint` otherwise (any int64 or uint64);
 * build them with {@link KoeValue.int}, which keeps that rule.
 *
 * Maps keep their keys as a `Map`, so any key (even `__proto__`) is safe.
 */
export type KoeValue =
  | KoeNil
  | KoeBool
  | KoeInt
  | KoeDouble
  | KoeStr
  | KoeBin
  | KoeArr
  | KoeObj;

export interface KoeNil {
  readonly kind: "nil";
}

export interface KoeBool {
  readonly kind: "bool";
  readonly value: boolean;
}

/** An integer: a safe `number`, or a `bigint` outside ±(2^53 − 1). */
export interface KoeInt {
  readonly kind: "int";
  readonly value: number | bigint;
}

export interface KoeDouble {
  readonly kind: "double";
  readonly value: number;
}

export interface KoeStr {
  readonly kind: "str";
  readonly value: string;
}

/** MessagePack bin (base64 text in JSON). */
export interface KoeBin {
  readonly kind: "bin";
  readonly value: Uint8Array;
}

export interface KoeArr {
  readonly kind: "arr";
  readonly value: readonly KoeValue[];
}

export interface KoeObj {
  readonly kind: "obj";
  readonly value: ReadonlyMap<string, KoeValue>;
}

/** The smallest and largest integers MessagePack can carry (int64 and uint64). */
const INT64_MIN = -(2n ** 63n);
const UINT64_MAX = 2n ** 64n - 1n;

const nilValue: KoeNil = Object.freeze({ kind: "nil" });

/**
 * Normalises an integer: a `number` when it is safe, a `bigint` otherwise.
 * It throws a RangeError for a non-integer number or a value outside
 * int64 … uint64.
 */
function normalInt(n: number | bigint): number | bigint {
  if (typeof n === "number") {
    if (!Number.isInteger(n)) throw new RangeError(`koewire: ${n} is not an integer`);
    if (Number.isSafeInteger(n)) return n;
    n = BigInt(n);
  }
  if (n < INT64_MIN || n > UINT64_MAX) throw new RangeError(`koewire: integer ${n} does not fit in 64 bits`);
  if (n >= BigInt(Number.MIN_SAFE_INTEGER) && n <= BigInt(Number.MAX_SAFE_INTEGER)) return Number(n);
  return n;
}

/** Constructors and readers of {@link KoeValue}. */
export const KoeValue = {
  nil: nilValue as KoeValue,
  bool: (value: boolean): KoeValue => ({ kind: "bool", value }),
  /** An integer; it throws a RangeError for a non-integer or one outside int64 … uint64. */
  int: (value: number | bigint): KoeValue => ({ kind: "int", value: normalInt(value) }),
  double: (value: number): KoeValue => ({ kind: "double", value }),
  str: (value: string): KoeValue => ({ kind: "str", value }),
  bin: (value: Uint8Array): KoeValue => ({ kind: "bin", value }),
  arr: (value: readonly KoeValue[]): KoeValue => ({ kind: "arr", value }),
  obj: (value: ReadonlyMap<string, KoeValue>): KoeValue => ({ kind: "obj", value }),

  /**
   * A value from plain JavaScript values, for tests and literals: null,
   * boolean, number (an integer is an int, anything else a double), bigint,
   * string, Uint8Array, arrays, Maps with string keys, plain objects, or a
   * KoeValue (an object with a known `kind` is taken as one).
   */
  of(v: unknown): KoeValue {
    if (v === null || v === undefined) return nilValue;
    switch (typeof v) {
      case "boolean":
        return KoeValue.bool(v);
      case "number":
        return Number.isInteger(v) ? KoeValue.int(v) : KoeValue.double(v);
      case "bigint":
        return KoeValue.int(v);
      case "string":
        return KoeValue.str(v);
      case "object":
        break;
      default:
        throw new TypeError(`koewire: KoeValue.of: unsupported ${typeof v}`);
    }
    if (v instanceof Uint8Array) return KoeValue.bin(v);
    if (Array.isArray(v)) return KoeValue.arr(v.map((e) => KoeValue.of(e)));
    if (v instanceof Map) {
      const m = new Map<string, KoeValue>();
      for (const [k, e] of v) {
        if (typeof k !== "string") throw new TypeError(`koewire: KoeValue.of: map key ${String(k)} is not a string`);
        m.set(k, KoeValue.of(e));
      }
      return KoeValue.obj(m);
    }
    if (isKoeValue(v)) return v;
    const m = new Map<string, KoeValue>();
    for (const [k, e] of Object.entries(v)) m.set(k, KoeValue.of(e));
    return KoeValue.obj(m);
  },

  /** The kind as a short text, for errors and logs. */
  kindName(v: KoeValue): string {
    switch (v.kind) {
      case "nil":
        return "null";
      case "bool":
        return "bool";
      case "int":
        return "integer";
      case "double":
        return "double";
      case "str":
        return "string";
      case "bin":
        return "binary";
      case "arr":
        return "array";
      case "obj":
        return "map";
    }
  },

  /** The map, or undefined when the value is not a map. */
  asMap: (v: KoeValue | undefined): ReadonlyMap<string, KoeValue> | undefined =>
    v?.kind === "obj" ? v.value : undefined,

  /** The array, or undefined when the value is not an array. */
  asList: (v: KoeValue | undefined): readonly KoeValue[] | undefined => (v?.kind === "arr" ? v.value : undefined),

  /** The string, or undefined when the value is not a string. */
  asString: (v: KoeValue | undefined): string | undefined => (v?.kind === "str" ? v.value : undefined),

  /** Deep equality: bin by content, maps regardless of key order, ints apart from doubles. */
  equals(a: KoeValue, b: KoeValue): boolean {
    if (a.kind !== b.kind) return false;
    switch (a.kind) {
      case "nil":
        return true;
      case "bool":
      case "int":
      case "str":
        return a.value === (b as typeof a).value;
      case "double":
        return Object.is(a.value, (b as typeof a).value) || a.value === (b as typeof a).value;
      case "bin":
        return bytesEqual(a.value, (b as typeof a).value);
      case "arr": {
        const y = (b as typeof a).value;
        return a.value.length === y.length && a.value.every((e, i) => KoeValue.equals(e, y[i]!));
      }
      case "obj": {
        const y = (b as typeof a).value;
        if (a.value.size !== y.size) return false;
        for (const [k, e] of a.value) {
          const f = y.get(k);
          if (f === undefined || !KoeValue.equals(e, f)) return false;
        }
        return true;
      }
    }
  },
} as const;

const kinds = new Set(["nil", "bool", "int", "double", "str", "bin", "arr", "obj"]);

function isKoeValue(v: object): v is KoeValue {
  const k = (v as { kind?: unknown }).kind;
  return typeof k === "string" && kinds.has(k);
}

/** Whether two byte arrays have the same content. */
export function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

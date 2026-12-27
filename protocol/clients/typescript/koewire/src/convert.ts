// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { base64Decode } from "./base64";
import { KoeWireError } from "./errors";
import { KoeValue } from "./value";

/*
 * The converters the generated code is built from: one per kind of the
 * schema, with the strict rules of schema/koewire/README.md «Encoding». Every value
 * has exactly the type the schema gives it.
 */

/**
 * The case of a value the schema does not list: the `type` of an unknown
 * message ({@link UnknownMessage}) and the `code` of an unknown catalog text.
 * A symbol, so it never matches a string of the wire and a `switch` on the
 * discriminant narrows to the known cases.
 */
export const Unknown: unique symbol = Symbol("koewire.unknown");

declare const unknownEnumBrand: unique symbol;

/**
 * A value of the enum `N` that this version does not know: kept as it came,
 * and written back as it came. It is a string, branded so that a plain string
 * is not taken for an enum value by mistake (read it with the enum's `of`).
 */
export type UnknownEnumValue<N extends string> = string & { readonly [unknownEnumBrand]: N };

/** The values of an enum the schema lists, without its unknown case. */
export type Known<E extends string> = Exclude<E, UnknownEnumValue<string>>;

/** How bin fields are written in the value being read. */
export type BinForm =
  /** A MessagePack frame: bin only. */
  | "msgpack"
  /** A JSON frame: base64 string only. */
  | "json"
  /** A free value (rpc params/result) whose frame encoding is unknown: either. */
  | "either";

/** The text of a field sent as nil: KoeWire omits absent fields instead. */
export const NULL_NOT_ALLOWED = "null is not allowed: omit the field";

/** What a converter knows about the value being read. */
export class KoeContext {
  /** Dotted path of the value being read, for errors. */
  readonly path: string;
  /** How bin fields are written. */
  readonly bin: BinForm;

  constructor(path: string, bin: BinForm) {
    this.path = path;
    this.bin = bin;
  }

  /** The context of `fromValue`: a value of unknown encoding. */
  static readonly root = new KoeContext("", "either");

  /** The context of a frame's fields. */
  static frame(json: boolean): KoeContext {
    return new KoeContext("", json ? "json" : "msgpack");
  }

  at(key: string): KoeContext {
    return new KoeContext(this.path === "" ? key : `${this.path}.${key}`, this.bin);
  }

  fail(reason: string): KoeWireError {
    return KoeWireError.field(this.path === "" ? "(value)" : this.path, reason);
  }
}

/**
 * Reads a value of one schema type and writes it back. `read` throws
 * {@link KoeWireError}; `write` throws a RangeError only for a value the
 * schema type cannot hold (a fractional integer).
 */
export interface Conv<T> {
  read(v: KoeValue, ctx: KoeContext): T;
  write(x: T): KoeValue;
}

/** The converter of a generated type (message, def, rpc params or result). */
export interface Codec<T> extends Conv<T> {
  /**
   * Reads the value with the strict rules of the protocol. Its wire encoding
   * is unknown here (it may come from the free `params`/`result` of an rpc,
   * of a MessagePack or a JSON frame), so a bin field takes MessagePack bin or
   * a base64 string. It throws {@link KoeWireError}.
   */
  fromValue(v: KoeValue): T;
  /** The value to write: absent optionals are left out. */
  toValue(x: T): KoeValue;
}

function str(v: KoeValue, ctx: KoeContext): string {
  if (v.kind !== "str") throw ctx.fail(`want string, got ${KoeValue.kindName(v)}`);
  return v.value;
}

/** The converters of the schema's kinds. */
export const C = {
  /** A str; a bin is an error. */
  string: {
    read: str,
    write: (x: string) => KoeValue.str(x),
  } satisfies Conv<string>,

  /**
   * Any integer width and signedness (MessagePack writes the shortest form);
   * JSON: an integer literal. An integer outside ±(2^53 − 1), which a
   * `number` cannot hold exactly, a float and a bool are errors.
   */
  int: {
    read(v: KoeValue, ctx: KoeContext): number {
      if (v.kind !== "int") throw ctx.fail(`want integer, got ${KoeValue.kindName(v)}`);
      if (typeof v.value === "bigint") throw ctx.fail(`integer ${v.value} is not a safe JavaScript integer`);
      return v.value;
    },
    write: (x: number) => {
      if (!Number.isSafeInteger(x)) throw new RangeError(`koewire: ${x} is not a safe integer`);
      return KoeValue.int(x);
    },
  } satisfies Conv<number>,

  /** A float or an integer. */
  double: {
    read(v: KoeValue, ctx: KoeContext): number {
      if (v.kind === "double") return v.value;
      if (v.kind === "int") return Number(v.value);
      throw ctx.fail(`want number, got ${KoeValue.kindName(v)}`);
    },
    write: (x: number) => KoeValue.double(x),
  } satisfies Conv<number>,

  /** A bool only (0 and 1 are integers, an error). */
  bool: {
    read(v: KoeValue, ctx: KoeContext): boolean {
      if (v.kind !== "bool") throw ctx.fail(`want boolean, got ${KoeValue.kindName(v)}`);
      return v.value;
    },
    write: (x: boolean) => KoeValue.bool(x),
  } satisfies Conv<boolean>,

  /**
   * A bin field: MessagePack bin in a MessagePack frame, a base64 string in a
   * JSON frame, and either in a value of unknown encoding.
   */
  bytes: {
    read(v: KoeValue, ctx: KoeContext): Uint8Array {
      if (v.kind === "bin" && ctx.bin !== "json") return v.value;
      if (v.kind === "str" && ctx.bin !== "msgpack") {
        const b = base64Decode(v.value);
        if (b === undefined) throw ctx.fail("want base64 bytes");
        return b;
      }
      throw ctx.fail(`want bytes, got ${KoeValue.kindName(v)}`);
    },
    write: (x: Uint8Array) => KoeValue.bin(x),
  } satisfies Conv<Uint8Array>,

  /** A free value, kept as it is (nil included). */
  any: {
    read: (v: KoeValue) => v,
    write: (x: KoeValue) => x,
  } satisfies Conv<KoeValue>,

  array<E>(elem: Conv<E>): Conv<readonly E[]> {
    return {
      read(v, ctx) {
        if (v.kind !== "arr") throw ctx.fail(`want array, got ${KoeValue.kindName(v)}`);
        return v.value.map((e, i) => elem.read(e, ctx.at(String(i))));
      },
      write: (x) => KoeValue.arr(x.map((e) => elem.write(e))),
    };
  },

  map<E>(elem: Conv<E>): Conv<ReadonlyMap<string, E>> {
    return {
      read(v, ctx) {
        if (v.kind !== "obj") throw ctx.fail(`want map, got ${KoeValue.kindName(v)}`);
        const out = new Map<string, E>();
        for (const [k, e] of v.value) out.set(k, elem.read(e, ctx.at(k)));
        return out;
      },
      write(x) {
        const out = new Map<string, KoeValue>();
        for (const [k, e] of x) out.set(k, elem.write(e));
        return KoeValue.obj(out);
      },
    };
  },
} as const;

/**
 * One field of a generated type: its key on the wire, its property, whether it
 * is required, and its converter.
 */
export type Field<T> = {
  readonly [K in keyof T & string]-?: readonly [wire: string, key: K, required: boolean, conv: Conv<Exclude<T[K], undefined>>];
}[keyof T & string];

function readFields<T>(
  fields: readonly Field<T>[],
  v: KoeValue,
  ctx: KoeContext,
  out: Record<string, unknown>,
): void {
  if (v.kind !== "obj") throw ctx.fail(`want map, got ${KoeValue.kindName(v)}`);
  for (const [wire, key, required, conv] of fields) {
    const f = v.value.get(wire);
    if (f === undefined) {
      if (required) throw ctx.at(wire).fail("required field missing");
      continue;
    }
    const fc = ctx.at(wire);
    if (f.kind === "nil") throw fc.fail(NULL_NOT_ALLOWED);
    out[key] = conv.read(f, fc);
  }
}

function writeFields<T>(fields: readonly Field<T>[], x: T): KoeValue {
  const out = new Map<string, KoeValue>();
  for (const [wire, key, , conv] of fields) {
    const f = x[key];
    if (f !== undefined) out.set(wire, (conv as Conv<unknown>).write(f));
  }
  return KoeValue.obj(out);
}

/**
 * The codec of a def or of rpc params/result. The fields come from a
 * function, read on first use, so the generated types can refer to each other
 * in any order.
 */
export function struct<T>(fields: () => readonly Field<T>[]): Codec<T> {
  let fs: readonly Field<T>[] | undefined;
  const get = () => (fs ??= fields());
  const read = (v: KoeValue, ctx: KoeContext): T => {
    const out: Record<string, unknown> = {};
    readFields(get(), v, ctx, out);
    return out as T;
  };
  const write = (x: T): KoeValue => writeFields(get(), x);
  return { read, write, fromValue: (v) => read(v, KoeContext.root), toValue: write };
}

/** The codec of a message: a struct whose `type` is the frame's, not a field. */
export function message<T extends { readonly type: string }>(
  type: T["type"],
  fields: () => readonly Field<Omit<T, "type">>[],
): Codec<T> {
  let fs: readonly Field<Omit<T, "type">>[] | undefined;
  const get = () => (fs ??= fields());
  const read = (v: KoeValue, ctx: KoeContext): T => {
    const out: Record<string, unknown> = { type };
    readFields(get(), v, ctx, out);
    return out as T;
  };
  const write = (x: T): KoeValue => writeFields(get(), x as Omit<T, "type">);
  return { read, write, fromValue: (v) => read(v, KoeContext.root), toValue: write };
}

/** A generated string enum: its known values, and how to read and write it. */
export interface EnumCodec<E extends string> extends Conv<E> {
  /** The values the schema lists, in its order. */
  readonly values: readonly Known<E>[];
  /** Whether the value is one the schema lists. */
  isKnown(v: string): v is Known<E>;
  /** The value of a raw string; one the schema does not list is kept as an unknown value. */
  of(raw: string): E;
}

/**
 * Builds a generated enum: `enumeration<ClientKind>()([values], {MacApp:
 * "mac_app", …})` gives the codec with one constant per value.
 */
export function enumeration<E extends string>() {
  return <const V extends Readonly<Record<string, Known<E>>>>(values: readonly Known<E>[], cases: V): EnumCodec<E> & V => {
    const known = new Set<string>(values);
    const codec: EnumCodec<E> = {
      values,
      isKnown: (v: string): v is Known<E> => known.has(v),
      of: (raw: string) => raw as E,
      read: (v, ctx) => str(v, ctx) as E,
      write: (x) => KoeValue.str(x),
    };
    return Object.freeze({ ...cases, ...codec });
  };
}

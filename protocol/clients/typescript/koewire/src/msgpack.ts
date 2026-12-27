// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { KoeWireError } from "./errors";
import { KoeValue } from "./value";

/*
 * MessagePack ⇄ KoeValue, with the KoeWire rules of schema/koewire/README.md «Encoding».
 *
 * Reading keeps every value with its MessagePack kind (str stays str, bin
 * stays bin) so the field converters can be strict. Every integer width is
 * accepted (and normalised, see KoeValue), float32 is read as a double, map
 * keys must be str, strings must be UTF-8, and ext values (which the protocol
 * never uses) are read as nil, so an unknown field that carries one is ignored
 * like any other (in a typed field it is a nil, hence an error). Declared
 * lengths are checked against the bytes left, so a hostile frame cannot make
 * it allocate more than its own size.
 *
 * Writing: integers in their shortest form, doubles as float64, bin as bin,
 * and map keys sorted so the output is deterministic: the bytes of the
 * fixtures.
 */

/** Nesting deeper than this is rejected, so a hostile frame cannot exhaust the stack. */
export const MSGPACK_MAX_DEPTH = 256;

const utf8Decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
const utf8Encoder = new TextEncoder();

function malformed(detail: string): KoeWireError {
  return KoeWireError.malformed(`msgpack: ${detail}`);
}

/** Reads exactly one value; trailing bytes are an error. It throws {@link KoeWireError}. */
export function msgpackRead(bytes: Uint8Array): KoeValue {
  const r = new Reader(bytes);
  const v = r.value(0);
  if (r.pos !== bytes.length) throw malformed(`${bytes.length - r.pos} trailing bytes`);
  return v;
}

/** Writes one value. */
export function msgpackWrite(value: KoeValue): Uint8Array {
  const w = new Writer();
  w.value(value);
  return w.bytes();
}

class Reader {
  pos = 0;
  private readonly bytes: Uint8Array;
  private readonly view: DataView;

  constructor(bytes: Uint8Array) {
    this.bytes = bytes;
    this.view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  }

  private get left(): number {
    return this.bytes.length - this.pos;
  }

  private need(n: number): void {
    if (n < 0 || n > this.left) throw malformed("unexpected end");
  }

  private u8(): number {
    this.need(1);
    return this.bytes[this.pos++]!;
  }

  private u16(): number {
    this.need(2);
    const v = this.view.getUint16(this.pos);
    this.pos += 2;
    return v;
  }

  private u32(): number {
    this.need(4);
    const v = this.view.getUint32(this.pos);
    this.pos += 4;
    return v;
  }

  private take(n: number): Uint8Array {
    this.need(n);
    const out = this.bytes.slice(this.pos, this.pos + n);
    this.pos += n;
    return out;
  }

  private text(n: number): string {
    this.need(n);
    const b = this.bytes.subarray(this.pos, this.pos + n);
    this.pos += n;
    try {
      return utf8Decoder.decode(b);
    } catch {
      throw malformed("string is not UTF-8");
    }
  }

  private int(n: number | bigint): KoeValue {
    return KoeValue.int(n);
  }

  private arr(n: number, depth: number): KoeValue {
    // Every element takes at least one byte: do not trust the count.
    if (n > this.left) throw malformed("unexpected end");
    const out: KoeValue[] = new Array<KoeValue>(n);
    for (let i = 0; i < n; i++) out[i] = this.value(depth + 1);
    return KoeValue.arr(out);
  }

  private map(n: number, depth: number): KoeValue {
    if (n > this.left / 2) throw malformed("unexpected end");
    const out = new Map<string, KoeValue>();
    for (let i = 0; i < n; i++) {
      const k = this.value(depth + 1);
      if (k.kind !== "str") throw malformed("map key is not a string");
      out.set(k.value, this.value(depth + 1));
    }
    return KoeValue.obj(out);
  }

  private ext(n: number): KoeValue {
    this.need(1 + n); // the ext type, then the data
    this.pos += 1 + n;
    return KoeValue.nil;
  }

  value(depth: number): KoeValue {
    if (depth > MSGPACK_MAX_DEPTH) throw malformed("nested too deep");
    const c = this.u8();
    if (c <= 0x7f) return this.int(c);
    if (c <= 0x8f) return this.map(c & 0x0f, depth);
    if (c <= 0x9f) return this.arr(c & 0x0f, depth);
    if (c <= 0xbf) return KoeValue.str(this.text(c & 0x1f));
    if (c >= 0xe0) return this.int(c - 0x100);
    switch (c) {
      case 0xc0:
        return KoeValue.nil;
      case 0xc2:
        return KoeValue.bool(false);
      case 0xc3:
        return KoeValue.bool(true);
      case 0xc4:
        return KoeValue.bin(this.take(this.u8()));
      case 0xc5:
        return KoeValue.bin(this.take(this.u16()));
      case 0xc6:
        return KoeValue.bin(this.take(this.u32()));
      case 0xc7:
        return this.ext(this.u8());
      case 0xc8:
        return this.ext(this.u16());
      case 0xc9:
        return this.ext(this.u32());
      case 0xca: {
        this.need(4);
        const v = this.view.getFloat32(this.pos);
        this.pos += 4;
        return KoeValue.double(v);
      }
      case 0xcb: {
        this.need(8);
        const v = this.view.getFloat64(this.pos);
        this.pos += 8;
        return KoeValue.double(v);
      }
      case 0xcc:
        return this.int(this.u8());
      case 0xcd:
        return this.int(this.u16());
      case 0xce:
        return this.int(this.u32());
      case 0xcf: {
        this.need(8);
        const v = this.view.getBigUint64(this.pos);
        this.pos += 8;
        return this.int(v);
      }
      case 0xd0: {
        this.need(1);
        return this.int(this.view.getInt8(this.pos++));
      }
      case 0xd1: {
        this.need(2);
        const v = this.view.getInt16(this.pos);
        this.pos += 2;
        return this.int(v);
      }
      case 0xd2: {
        this.need(4);
        const v = this.view.getInt32(this.pos);
        this.pos += 4;
        return this.int(v);
      }
      case 0xd3: {
        this.need(8);
        const v = this.view.getBigInt64(this.pos);
        this.pos += 8;
        return this.int(v);
      }
      case 0xd4:
        return this.ext(1);
      case 0xd5:
        return this.ext(2);
      case 0xd6:
        return this.ext(4);
      case 0xd7:
        return this.ext(8);
      case 0xd8:
        return this.ext(16);
      case 0xd9:
        return KoeValue.str(this.text(this.u8()));
      case 0xda:
        return KoeValue.str(this.text(this.u16()));
      case 0xdb:
        return KoeValue.str(this.text(this.u32()));
      case 0xdc:
        return this.arr(this.u16(), depth);
      case 0xdd:
        return this.arr(this.u32(), depth);
      case 0xde:
        return this.map(this.u16(), depth);
      case 0xdf:
        return this.map(this.u32(), depth);
      default:
        throw malformed("reserved byte");
    }
  }
}

class Writer {
  private buf = new Uint8Array(256);
  private view = new DataView(this.buf.buffer);
  private len = 0;

  bytes(): Uint8Array {
    return this.buf.slice(0, this.len);
  }

  private room(n: number): void {
    if (this.len + n <= this.buf.length) return;
    let size = this.buf.length * 2;
    while (size < this.len + n) size *= 2;
    const b = new Uint8Array(size);
    b.set(this.buf.subarray(0, this.len));
    this.buf = b;
    this.view = new DataView(b.buffer);
  }

  private u8(v: number): void {
    this.room(1);
    this.buf[this.len++] = v;
  }

  private head8(c: number, v: number): void {
    this.room(2);
    this.buf[this.len++] = c;
    this.buf[this.len++] = v & 0xff;
  }

  private head16(c: number, v: number): void {
    this.room(3);
    this.buf[this.len++] = c;
    this.view.setUint16(this.len, v);
    this.len += 2;
  }

  private head32(c: number, v: number): void {
    this.room(5);
    this.buf[this.len++] = c;
    this.view.setUint32(this.len, v);
    this.len += 4;
  }

  private raw(b: Uint8Array): void {
    this.room(b.length);
    this.buf.set(b, this.len);
    this.len += b.length;
  }

  /** The shortest form of an integer, as msgpack-core and the engine write it. */
  private int(n: number | bigint): void {
    if (typeof n === "bigint") {
      this.room(9);
      if (n < 0n) {
        this.buf[this.len++] = 0xd3;
        this.view.setBigInt64(this.len, n);
      } else {
        this.buf[this.len++] = 0xcf;
        this.view.setBigUint64(this.len, n);
      }
      this.len += 8;
      return;
    }
    if (n < -32) {
      if (n >= -0x80) {
        this.head8(0xd0, n);
      } else if (n >= -0x8000) {
        this.head16(0xd1, n & 0xffff);
      } else if (n >= -0x80000000) {
        this.head32(0xd2, n >>> 0);
      } else {
        this.room(9);
        this.buf[this.len++] = 0xd3;
        this.view.setBigInt64(this.len, BigInt(n));
        this.len += 8;
      }
    } else if (n < 0x80) {
      this.u8(n & 0xff);
    } else if (n < 0x100) {
      this.head8(0xcc, n);
    } else if (n < 0x10000) {
      this.head16(0xcd, n);
    } else if (n < 0x100000000) {
      this.head32(0xce, n);
    } else {
      this.room(9);
      this.buf[this.len++] = 0xcf;
      this.view.setBigUint64(this.len, BigInt(n));
      this.len += 8;
    }
  }

  private str(s: string): void {
    const b = utf8Encoder.encode(s);
    const n = b.length;
    if (n < 32) this.u8(0xa0 | n);
    else if (n < 0x100) this.head8(0xd9, n);
    else if (n < 0x10000) this.head16(0xda, n);
    else this.head32(0xdb, n);
    this.raw(b);
  }

  value(v: KoeValue): void {
    switch (v.kind) {
      case "nil":
        this.u8(0xc0);
        return;
      case "bool":
        this.u8(v.value ? 0xc3 : 0xc2);
        return;
      case "int":
        this.int(v.value);
        return;
      case "double":
        this.room(9);
        this.buf[this.len++] = 0xcb;
        this.view.setFloat64(this.len, v.value);
        this.len += 8;
        return;
      case "str":
        this.str(v.value);
        return;
      case "bin": {
        const n = v.value.length;
        if (n < 0x100) this.head8(0xc4, n);
        else if (n < 0x10000) this.head16(0xc5, n);
        else this.head32(0xc6, n);
        this.raw(v.value);
        return;
      }
      case "arr": {
        const n = v.value.length;
        if (n < 16) this.u8(0x90 | n);
        else if (n < 0x10000) this.head16(0xdc, n);
        else this.head32(0xdd, n);
        for (const e of v.value) this.value(e);
        return;
      }
      case "obj": {
        const n = v.value.size;
        if (n < 16) this.u8(0x80 | n);
        else if (n < 0x10000) this.head16(0xde, n);
        else this.head32(0xdf, n);
        for (const k of sortedKeys(v.value)) {
          this.str(k);
          this.value(v.value.get(k)!);
        }
        return;
      }
    }
  }
}

/** The keys of a map in the order of the canonical encoding (UTF-16 code units, like Kotlin's String order). */
export function sortedKeys(m: ReadonlyMap<string, unknown>): string[] {
  return [...m.keys()].sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
}

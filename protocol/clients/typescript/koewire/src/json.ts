// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { base64Encode } from "./base64";
import { KoeWireError } from "./errors";
import { sortedKeys } from "./msgpack";
import { KoeValue } from "./value";

/*
 * JSON text ⇄ KoeValue, with its own small reader: JSON.parse cannot tell
 * `1` from `1.0`, nor keep an integer above 2^53 exact, and the variant that
 * gives the source text cannot be taken for granted in every WebView.
 *
 * Reading (RFC 8259): an integer literal (no fraction, no exponent) that fits
 * in int64 or uint64 is an integer; `1.0`, `1e3` and any larger literal are
 * doubles. Nesting is limited like MessagePack. Duplicate keys: the last one
 * wins.
 *
 * Writing: map keys sorted, bin as base64, doubles always with a fraction or
 * an exponent (so they read back as doubles). NaN and the infinities have no
 * JSON form: writing one throws a RangeError.
 */

/** Nesting deeper than this is rejected. */
export const JSON_MAX_DEPTH = 256;

const INT64_MIN = -(2n ** 63n);
const UINT64_MAX = 2n ** 64n - 1n;

function malformed(detail: string): KoeWireError {
  return KoeWireError.malformed(`json: ${detail}`);
}

/** Parses JSON text into a value. It throws {@link KoeWireError}. */
export function jsonRead(text: string): KoeValue {
  const p = new Parser(text);
  p.ws();
  const v = p.value(0);
  p.ws();
  if (p.pos !== text.length) throw malformed(`unexpected ${p.describe()} at ${p.pos}`);
  return v;
}

/** Writes a value as JSON text. */
export function jsonWrite(value: KoeValue): string {
  const out: string[] = [];
  write(value, out);
  return out.join("");
}

const NUMBER = /-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?/y;

class Parser {
  pos = 0;
  private readonly s: string;

  constructor(s: string) {
    this.s = s;
  }

  describe(): string {
    return this.pos < this.s.length ? JSON.stringify(this.s[this.pos]) : "end";
  }

  ws(): void {
    for (;;) {
      const c = this.s.charCodeAt(this.pos);
      if (c === 0x20 || c === 0x09 || c === 0x0a || c === 0x0d) this.pos++;
      else return;
    }
  }

  private expect(c: string): void {
    if (this.s[this.pos] !== c) throw malformed(`want ${JSON.stringify(c)}, got ${this.describe()} at ${this.pos}`);
    this.pos++;
  }

  private literal(word: string, v: KoeValue): KoeValue {
    if (!this.s.startsWith(word, this.pos)) throw malformed(`bad literal at ${this.pos}`);
    this.pos += word.length;
    return v;
  }

  value(depth: number): KoeValue {
    if (depth > JSON_MAX_DEPTH) throw malformed("nested too deep");
    const c = this.s[this.pos];
    switch (c) {
      case "{":
        return this.object(depth);
      case "[":
        return this.array(depth);
      case '"':
        return KoeValue.str(this.string());
      case "t":
        return this.literal("true", KoeValue.bool(true));
      case "f":
        return this.literal("false", KoeValue.bool(false));
      case "n":
        return this.literal("null", KoeValue.nil);
      default:
        return this.number();
    }
  }

  private object(depth: number): KoeValue {
    this.pos++;
    const out = new Map<string, KoeValue>();
    this.ws();
    if (this.s[this.pos] === "}") {
      this.pos++;
      return KoeValue.obj(out);
    }
    for (;;) {
      this.ws();
      if (this.s[this.pos] !== '"') throw malformed(`want a key, got ${this.describe()} at ${this.pos}`);
      const k = this.string();
      this.ws();
      this.expect(":");
      this.ws();
      out.set(k, this.value(depth + 1));
      this.ws();
      if (this.s[this.pos] === ",") {
        this.pos++;
        continue;
      }
      this.expect("}");
      return KoeValue.obj(out);
    }
  }

  private array(depth: number): KoeValue {
    this.pos++;
    const out: KoeValue[] = [];
    this.ws();
    if (this.s[this.pos] === "]") {
      this.pos++;
      return KoeValue.arr(out);
    }
    for (;;) {
      this.ws();
      out.push(this.value(depth + 1));
      this.ws();
      if (this.s[this.pos] === ",") {
        this.pos++;
        continue;
      }
      this.expect("]");
      return KoeValue.arr(out);
    }
  }

  private string(): string {
    this.pos++; // the opening quote
    let out = "";
    let start = this.pos;
    for (;;) {
      if (this.pos >= this.s.length) throw malformed("unterminated string");
      const c = this.s.charCodeAt(this.pos);
      if (c === 0x22) {
        out += this.s.slice(start, this.pos);
        this.pos++;
        return out;
      }
      if (c < 0x20) throw malformed(`control character in string at ${this.pos}`);
      if (c !== 0x5c) {
        this.pos++;
        continue;
      }
      out += this.s.slice(start, this.pos);
      const e = this.s[this.pos + 1];
      this.pos += 2;
      switch (e) {
        case '"':
          out += '"';
          break;
        case "\\":
          out += "\\";
          break;
        case "/":
          out += "/";
          break;
        case "b":
          out += "\b";
          break;
        case "f":
          out += "\f";
          break;
        case "n":
          out += "\n";
          break;
        case "r":
          out += "\r";
          break;
        case "t":
          out += "\t";
          break;
        case "u": {
          const hex = this.s.slice(this.pos, this.pos + 4);
          if (!/^[0-9a-fA-F]{4}$/.test(hex)) throw malformed(`bad \\u escape at ${this.pos - 2}`);
          out += String.fromCharCode(parseInt(hex, 16));
          this.pos += 4;
          break;
        }
        default:
          throw malformed(`bad escape at ${this.pos - 2}`);
      }
      start = this.pos;
    }
  }

  private number(): KoeValue {
    NUMBER.lastIndex = this.pos;
    const m = NUMBER.exec(this.s);
    if (m === null || m[0] === "" || m[0] === "-") throw malformed(`unexpected ${this.describe()} at ${this.pos}`);
    const lit = m[0];
    this.pos += lit.length;
    // Integers stay integers; anything with a fraction or an exponent is a
    // double (1e3 is a double, so it is not read by an integer field).
    if (!/[.eE]/.test(lit)) {
      const n = BigInt(lit);
      if (n >= INT64_MIN && n <= UINT64_MAX) return KoeValue.int(n);
    }
    const d = Number(lit);
    if (!Number.isFinite(d)) throw malformed(`number ${lit} out of range`);
    return KoeValue.double(d);
  }
}

/** A double as JSON: always with a fraction or an exponent, like Kotlin writes it (`1.0`). */
function doubleText(d: number): string {
  if (!Number.isFinite(d)) throw new RangeError(`koewire: ${d} has no JSON form`);
  if (Object.is(d, -0)) return "-0.0";
  const s = String(d);
  return /[.eE]/.test(s) ? s : s + ".0";
}

function write(v: KoeValue, out: string[]): void {
  switch (v.kind) {
    case "nil":
      out.push("null");
      return;
    case "bool":
      out.push(v.value ? "true" : "false");
      return;
    case "int":
      out.push(String(v.value));
      return;
    case "double":
      out.push(doubleText(v.value));
      return;
    case "str":
      out.push(JSON.stringify(v.value));
      return;
    case "bin":
      out.push('"' + base64Encode(v.value) + '"');
      return;
    case "arr":
      out.push("[");
      v.value.forEach((e, i) => {
        if (i > 0) out.push(",");
        write(e, out);
      });
      out.push("]");
      return;
    case "obj": {
      out.push("{");
      let first = true;
      for (const k of sortedKeys(v.value)) {
        if (!first) out.push(",");
        first = false;
        out.push(JSON.stringify(k), ":");
        write(v.value.get(k)!, out);
      }
      out.push("}");
      return;
    }
  }
}

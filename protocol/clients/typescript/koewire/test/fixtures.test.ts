// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { readdirSync } from "node:fs";
import { describe, expect, test } from "vitest";
import {
  type AnyRpcMethod,
  type Frame,
  KoeValue,
  RpcMethods,
  Unknown,
  bytesEqual,
  decodeFrame,
  encodeFrame,
  encodeFrameJson,
  frameType,
  isMessagePack,
  messageInfo,
  rpcMethodByName,
  rpcOutcome,
  rpcParams,
} from "../src/index";
import { fixtureBytes, fixturesDir } from "./paths";

/*
 * The reference frames of schema/koewire/fixtures:
 * `<type>.json` and `<type>.msgpack`, or `<type>@<variant>.json/.msgpack`
 * (types contain dots, so the type is the part before `@`). Each `.msgpack` is
 * the canonical encoding of its `.json`: both must decode to the same frame,
 * survive re-encoding as MessagePack and as JSON, and our MessagePack must be
 * the same bytes. The params and results of `rpc@<method>` and
 * `rpc_result@<method>`, or `rpc@<method>@<case>` and `rpc_result@<method>@<case>`
 * for a second fixture of a method, are read with the method's typed helper;
 * `rpc_result@error` and `rpc_result@error_<case>` carry an error.
 */

const emptyMap: ReadonlyMap<string, KoeValue> = new Map();
const utf8 = new TextEncoder();

/** The fixture files, without hidden ones, sorted. */
function fixtureFiles(): string[] {
  return readdirSync(fixturesDir)
    .filter((f) => !f.startsWith("."))
    .sort();
}

/** The names (`<type>[@<variant>]`) of the files with this extension. */
function namesWith(files: readonly string[], ext: string): Set<string> {
  return new Set(files.filter((f) => f.endsWith(ext)).map((f) => f.slice(0, -ext.length)));
}

function decode(data: Uint8Array | string, what: string, type: string): Frame {
  const r = decodeFrame(data);
  if (!r.ok) throw new Error(`${what}: ${r.error.message}`);
  const f = r.frame;
  if (f.decodeError !== undefined) throw new Error(`${what}: ${f.decodeError.message}`);
  expect(frameType(f), what).toBe(type);
  if (f.message.type === Unknown) throw new Error(`${what}: decoded as unknown`);
  return f;
}

/** An error answer's variant: `error` or `error_<case>` (method names always have a dot). */
function isErrorVariant(variant: string): boolean {
  return variant === "error" || variant.startsWith("error_");
}

/** The method an rpc or rpc_result variant names: `<method>` or `<method>@<case>`. */
function variantMethod(variant: string): string {
  const at = variant.indexOf("@");
  return at < 0 ? variant : variant.slice(0, at);
}

function method(name: string): AnyRpcMethod {
  const m = rpcMethodByName(name);
  if (m === undefined) throw new Error(`unknown rpc method ${name}`);
  return m;
}

/**
 * The frame with the free params/result of an rpc replaced by the typed value
 * read from them: a bin field there is a bin in MessagePack and a base64
 * string in JSON, the same bytes once typed.
 */
function canonical(f: Frame, variant: string | undefined): Frame {
  const m = f.message;
  if (m.type === "rpc") {
    const codec = method(m.method).params;
    const params = KoeValue.asMap(codec.toValue(codec.fromValue(KoeValue.obj(m.params ?? emptyMap))));
    return { ...f, message: { ...m, ...(params === undefined ? {} : { params }) } };
  }
  if (m.type === "rpc_result" && variant !== undefined && !isErrorVariant(variant)) {
    const codec = method(variantMethod(variant)).result;
    const result = KoeValue.asMap(codec.toValue(codec.fromValue(KoeValue.obj(m.result ?? emptyMap))));
    return { ...f, message: { ...m, ...(result === undefined ? {} : { result }) } };
  }
  return f;
}

function checkRpc(frame: Frame, variant: string | undefined): void {
  const m = frame.message;
  if (m.type === "rpc") {
    if (variant === undefined) throw new Error("an rpc fixture is named rpc@<method>[@<case>]");
    expect(m.method, "the variant names the method").toBe(variantMethod(variant));
    const p = rpcParams(m, method(m.method));
    if (!p.ok) throw new Error(`params: ${p.error.message}`);
  } else if (m.type === "rpc_result") {
    if (variant === undefined) {
      throw new Error("an rpc_result fixture is named rpc_result@<method>[@<case>] or rpc_result@error[_<case>]");
    }
    if (isErrorVariant(variant)) {
      expect(m.error, "an error answer carries an error").toBeDefined();
      expect(m.result, "an error answer carries no result").toBeUndefined();
      expect(rpcOutcome(m, RpcMethods.EnginePing).kind).toBe("error");
    } else {
      expect(m.error, "a successful rpc_result carries no error").toBeUndefined();
      expect(m.result, "a successful rpc_result carries a result").toBeDefined();
      const r = rpcOutcome(m, method(variantMethod(variant)));
      if (r.kind !== "ok") throw new Error(`result: ${r.kind === "malformed" ? r.error.message : r.error.message}`);
    }
  }
}

function check(name: string): void {
  const at = name.indexOf("@");
  const type = at < 0 ? name : name.slice(0, at);
  const variant = at < 0 ? undefined : name.slice(at + 1);
  const mp = fixtureBytes(`${name}.msgpack`);
  const js = fixtureBytes(`${name}.json`);
  expect(isMessagePack(mp), `${name}.msgpack is not a MessagePack map`).toBe(true);

  const got = decode(mp, `${name}.msgpack`, type);
  const want = decode(js, `${name}.json`, type);
  // The JSON as text decodes the same as its bytes.
  expect(decode(new TextDecoder().decode(js), `${name}.json as text`, type)).toEqual(want);
  expect(canonical(got, variant), "msgpack and json differ").toEqual(canonical(want, variant));

  // Only events carry seq.
  const info = messageInfo(type);
  if (info === undefined) throw new Error(`${type} is not in the catalog`);
  expect(got.seq !== undefined, "seq present iff the frame is an event").toBe(!info.ephemeral);

  const reMp = decode(encodeFrame(got), "re-encoded msgpack", type);
  expect(reMp, "msgpack round trip differs").toEqual(got);
  const reJs = decode(encodeFrameJson(got), "re-encoded json", type);
  expect(canonical(reJs, variant), "json round trip differs").toEqual(canonical(got, variant));
  const reWant = decode(utf8.encode(encodeFrameJson(want)), "json re-encoded json", type);
  expect(canonical(reWant, variant)).toEqual(canonical(want, variant));

  // Our MessagePack is the canonical encoding (sorted keys, shortest ints).
  if (!bytesEqual(encodeFrame(got), mp)) throw new Error(`re-encoded msgpack is not byte-identical to ${name}.msgpack`);

  checkRpc(got, variant);
}

describe("fixtures", () => {
  const files = fixtureFiles();

  test("only json/msgpack pairs", () => {
    const stray = files.filter((f) => !f.endsWith(".json") && !f.endsWith(".msgpack"));
    expect(stray, `unknown files in ${fixturesDir}`).toEqual([]);
    const json = namesWith(files, ".json");
    const msgpack = namesWith(files, ".msgpack");
    expect([...json].sort(), "every fixture has a .json and a .msgpack").toEqual([...msgpack].sort());
    expect(json.size, `no fixtures in ${fixturesDir}`).toBeGreaterThan(0);
  });

  test("every fixture decodes, re-encodes and reads with its typed helper", () => {
    const names = [...namesWith(files, ".json")].sort();
    const failures: string[] = [];
    for (const name of names) {
      try {
        check(name);
      } catch (e) {
        failures.push(`${name}: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
    expect(failures, `${failures.length} of ${names.length} fixtures fail`).toEqual([]);
  });
});

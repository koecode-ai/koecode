// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, test } from "vitest";
import { type AnyRpcMethod, RpcMethods, rpcMethodByName, rpcMethodList, rpcMethodNames } from "../src/index";
import { schemaDir } from "./paths";

/*
 * The method catalog against the schema: one typed helper per
 * schema/koewire/rpc/<method>.json, with its metadata as the file declares it
 * (`x-auth`, `x-callee`, `x-concurrency`, `x-capability`), read here from the
 * JSON and not from koegen.
 */

interface SchemaMethod {
  readonly name: string;
  readonly auth: readonly string[];
  readonly callee: string;
  readonly concurrency: string;
  readonly capability?: string;
}

const rpcDir = join(schemaDir, "rpc");

function schemaMethods(): SchemaMethod[] {
  return readdirSync(rpcDir)
    .filter((f) => f.endsWith(".json"))
    .sort()
    .map((f) => {
      const doc = JSON.parse(readFileSync(join(rpcDir, f), "utf8")) as Record<string, unknown>;
      const name = f.slice(0, -".json".length);
      expect(doc["title"], `${f}: title`).toBe(name);
      const capability = doc["x-capability"];
      return {
        name,
        auth: doc["x-auth"] as string[],
        // The defaults of koegen (model.go) when the file leaves them out.
        callee: (doc["x-callee"] as string | undefined) ?? "engine",
        concurrency: (doc["x-concurrency"] as string | undefined) ?? "ordered",
        ...(typeof capability === "string" ? { capability } : {}),
      };
    });
}

function metadata(m: AnyRpcMethod): SchemaMethod {
  return {
    name: m.name,
    auth: m.auth,
    callee: m.callee,
    concurrency: m.concurrency,
    ...(m.capability === undefined ? {} : { capability: m.capability }),
  };
}

describe("rpc methods", () => {
  const schema = schemaMethods();

  test("the same methods as the schema", () => {
    expect(schema.length).toBeGreaterThan(0);
    expect([...rpcMethodNames].sort()).toEqual(schema.map((m) => m.name));
    // No method twice.
    expect(new Set(rpcMethodNames).size).toBe(rpcMethodNames.length);
  });

  test("every method has a typed helper in RpcMethods", () => {
    const helpers = Object.values(RpcMethods) as AnyRpcMethod[];
    expect(helpers.map((m) => m.name).sort()).toEqual(schema.map((m) => m.name));
    expect(new Set(helpers)).toEqual(new Set(rpcMethodList));
    for (const m of helpers) {
      expect(rpcMethodByName(m.name), m.name).toBe(m);
      // Params and result are codecs.
      expect(typeof m.params.fromValue, m.name).toBe("function");
      expect(typeof m.result.toValue, m.name).toBe("function");
    }
  });

  test("x-auth, x-callee, x-concurrency and x-capability as the schema declares them", () => {
    for (const want of schema) {
      const m = rpcMethodByName(want.name);
      expect(m, want.name).toBeDefined();
      expect(metadata(m!), want.name).toEqual(want);
    }
  });

  test("unknown methods", () => {
    expect(rpcMethodByName("future.method")).toBeUndefined();
    expect(rpcMethodNames).toContain(RpcMethods.SessionCreate.name);
  });
});

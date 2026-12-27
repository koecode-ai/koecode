// The window's one definition of a loopback host, against the common table of loopback URL cases
// (assets/loopback/url-cases.json, read where it is): the same table the core's tunnel proxy (`is_loopback_host`) and
// the other apps are tested against, so they cannot drift apart.
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import * as state from "../src/index";
import { isLoopbackHost, isLoopbackUrl } from "../src/index";

interface Table {
  readonly cases: readonly { readonly kind: string; readonly url: string; readonly loopback: boolean }[];
}

const TABLE = JSON.parse(readFileSync(new URL("../../../../assets/loopback/url-cases.json", import.meta.url), "utf8")) as Table;

/** `{alias}` of the table: the Mac's alias of a test engine. */
const ALIAS = "e-6f1c2b9a-0d3e-8f5a-9b7c-1e2d3c4b5a69.localhost";

/** How many rows of each kind the table has: removing a row fails here too. */
const COUNTS = { loopback: 19, outside: 10, port: 3, rebinding: 6 };

describe("EngineUrlTest", () => {
  it("isLoopbackUrl gives every row of the common table its verdict", () => {
    const counts: Record<string, number> = {};
    const wrong: string[] = [];
    for (const c of TABLE.cases) {
      counts[c.kind] = (counts[c.kind] ?? 0) + 1;
      const url = c.url.replaceAll("{alias}", ALIAS);
      if (!URL.canParse(url)) {
        // A port no URL can carry: nothing loads, nothing is tunneled.
        if (c.kind !== "port") wrong.push(`${url} does not parse`);
        continue;
      }
      if (isLoopbackUrl(url) !== c.loopback) wrong.push(`${url} should be loopback=${c.loopback}`);
    }
    expect(wrong).toEqual([]);
    expect(counts).toEqual(COUNTS);
  });

  it("isLoopbackHost takes the host forms a URL cannot carry", () => {
    for (const host of ["LocalHost", "a.b.localhost.", "127.0.0.1.", "0x7F000001", "0", "::1", "[::]", "[::ffff:7f00:2]", "[localhost]"]) {
      expect(isLoopbackHost(host), host).toBe(true);
    }
    for (const host of ["", ".", "[]", "127.0.0.256", "localhost-evil.com", "[::ffff:192.168.1.10]"]) {
      expect(isLoopbackHost(host), host).toBe(false);
    }
  });

  it("isLoopbackUrl reads the URL's literal host, never a lookalike, a path or a user", () => {
    for (const url of ["http://localhost:5173/app?x=1#y", "https://127.0.0.2:8443/", "http://[::1]:3000/", "http://0.0.0.0:8080", "http://app.localhost:5173/", "http://LOCALHOST./", "ws://127.1:9/"]) {
      expect(isLoopbackUrl(url), url).toBe(true);
    }
    for (const url of ["http://localhost.evil.com/", "http://127.0.0.1.nip.io/", "http://example.com/localhost", "http://localhost@example.com/", "http://192.168.1.10:5173/", "localhost:4200", "not a url", ""]) {
      expect(isLoopbackUrl(url), url).toBe(false);
    }
  });

  it("nothing rewrites a URL to the host an engine is reached at any more", () => {
    expect(Object.keys(state).filter((name) => /reachable|reached/i.test(name))).toEqual([]);
  });
});

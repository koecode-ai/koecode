// @vitest-environment node
/*
 * Android's `pairing/PinExchangeVectorsTest.kt`: the shared vectors of the PIN exchange, read from the engine's
 * `protocol/schema/koewire/vectors/pairing-pin.json` (never copied): the draft's appendix B.1, the low-order shares, the
 * generators through both Elligator2 branches and whole exchanges, the right one and the ones with a wrong PIN or a
 * machine in the middle. TypeScript must give exactly the engine's bytes.
 */
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { bytesToHex, hexToBytes } from "@noble/hashes/utils.js";
import { describe, expect, it } from "vitest";
import * as CPace from "../src/pairing/CPace";
import {
  InvalidShareError,
  PIN_PROTOCOL,
  PinExchangeUsedError,
  PinInitiator,
  PinResponder,
  SID_SIZE,
  channelId,
  exchangeSecrets,
} from "../src/pairing/PinExchange";

const VECTORS_PATH = fileURLToPath(new URL("../../../../protocol/schema/koewire/vectors/pairing-pin.json", import.meta.url));

type Json = Record<string, unknown>;
const vectors = JSON.parse(readFileSync(VECTORS_PATH, "utf8")) as Json;

const obj = (o: Json, key: string): Json => o[key] as Json;
const str = (o: Json, key: string): string => o[key] as string;
const hex = (o: Json, key: string): Uint8Array => hexToBytes(str(o, key));
const bool = (o: Json, key: string): boolean => o[key] as boolean;
const list = (o: Json, key: string): Json[] => o[key] as Json[];
const ascii = (text: string): Uint8Array => Uint8Array.from(text, (c) => c.charCodeAt(0));

function expectHex(expected: Uint8Array, actual: Uint8Array | null | undefined, what: string): void {
  expect(actual == null ? null : bytesToHex(actual), what).toBe(bytesToHex(expected));
}

describe("PinExchangeVectorsTest", () => {
  it("the file is the protocol of the engine", () => {
    expect(str(vectors, "protocol")).toBe(PIN_PROTOCOL);
    expect(str(vectors, "cpace")).toBe("CPACE-X25519-SHA512 draft-irtf-cfrg-cpace-21");
  });

  it("the draft's appendix B1", () => {
    const d = obj(vectors, "draft");
    const prs = hex(d, "prs");
    const ci = hex(d, "ci");
    const sid = hex(d, "sid");
    expectHex(hex(d, "generator_string"), CPace.generatorString(CPace.DSI, prs, ci, sid), "generator_string");
    expectHex(hex(d, "hash_generator_string"), CPace.hashGeneratorString(prs, ci, sid), "hash_generator_string");
    expectHex(hex(d, "decoded_field_element"), CPace.decodeEncode(hex(d, "hash_generator_string")), "decoded_field_element");
    const g = CPace.calculateGenerator(prs, ci, sid);
    expectHex(hex(d, "generator"), g, "generator");
    const ya = CPace.scalarMultVfy(hex(d, "ya"), g);
    const yb = CPace.scalarMultVfy(hex(d, "yb"), g);
    expectHex(hex(d, "share_a"), ya, "share_a");
    expectHex(hex(d, "share_b"), yb, "share_b");
    const k = CPace.scalarMultVfy(hex(d, "ya"), yb!);
    expectHex(hex(d, "k"), k, "K by A");
    expectHex(hex(d, "k"), CPace.scalarMultVfy(hex(d, "yb"), ya!), "K by B");
    expectHex(hex(d, "isk_ir"), CPace.isk(sid, k!, ya!, hex(d, "ada"), yb!, hex(d, "adb")), "ISK_IR");
  });

  it("a low-order share is refused by both sides", () => {
    const shares = (vectors["low_order_shares"] as string[]).map(hexToBytes);
    expect(shares.length).toBeGreaterThan(0);
    const cert = Uint8Array.of(1, 2, 3);
    for (const share of shares) {
      expect(CPace.scalarMultVfy(new Uint8Array(32).fill(0x55), share), `K for ${bytesToHex(share)}`).toBeNull();
      expect(() => PinResponder.create("123456", cert, cert, new Uint8Array(SID_SIZE), share), `engine with ${bytesToHex(share)}`).toThrow(
        InvalidShareError,
      );
      const client = PinInitiator.create("123456", cert, cert);
      expect(() => client.confirm(share), `client with ${bytesToHex(share)}`).toThrow(InvalidShareError);
      expect(client.used, "abandoned after a low-order share").toBe(true);
    }
  });

  it("scalar_mult_vfy on every point of B1_10", () => {
    const v = obj(vectors, "scalar_mult_vfy");
    const scalar = hex(v, "scalar");
    for (const c of list(v, "cases")) {
      const expected = str(c, "result");
      const actual = CPace.scalarMultVfy(scalar, hex(c, "u"));
      expect(actual === null ? null : bytesToHex(actual), `u = ${str(c, "u")}`).toBe(expected === "" ? null : expected);
    }
  });

  it("generators through both Elligator2 branches", () => {
    const generators = list(vectors, "generators");
    expect(generators.some((g) => bool(g, "gx1_is_square"))).toBe(true);
    expect(generators.some((g) => !bool(g, "gx1_is_square"))).toBe(true);
    for (const g of generators) {
      expectHex(hex(g, "generator"), CPace.calculateGenerator(hex(g, "prs"), hex(g, "ci"), hex(g, "sid")), `generator of sid ${str(g, "sid")}`);
    }
  });

  it("whole exchanges, right and wrong", () => {
    const exchanges = list(vectors, "exchanges");
    const names = exchanges.map((e) => str(e, "name"));
    expect(names).toEqual(expect.arrayContaining(["ok", "wrong_pin", "mitm_server_certificate", "mitm_client_certificate"]));
    for (const e of exchanges) {
      const name = str(e, "name");
      const sid = hex(e, "sid");
      const c = obj(e, "client");
      const b = obj(e, "engine");

      const ciA = channelId(hex(c, "server_certificate"), hex(c, "client_certificate"));
      expectHex(hex(c, "ci"), ciA, `${name}: client CI`);
      expectHex(hex(c, "generator"), CPace.calculateGenerator(ascii(str(c, "pin")), ciA, sid), `${name}: client generator`);
      const client = PinInitiator.of(str(c, "pin"), ciA, sid, hex(c, "ya"));
      expectHex(hex(c, "share"), client.share, `${name}: Ya`);
      expectHex(sid, client.sessionId, `${name}: sid`);

      const ciB = channelId(hex(b, "server_certificate"), hex(b, "client_certificate"));
      expectHex(hex(b, "ci"), ciB, `${name}: engine CI`);
      const engine = PinResponder.of(str(b, "pin"), ciB, sid, client.share, hex(b, "yb"));
      expectHex(hex(b, "share"), engine.share, `${name}: Yb`);
      const engineSecrets = exchangeSecrets(engine);
      expectHex(hex(b, "k"), engineSecrets.k, `${name}: engine K`);
      expectHex(hex(b, "isk"), engineSecrets.isk, `${name}: engine ISK`);
      expectHex(hex(b, "mac_key"), engineSecrets.macKey, `${name}: engine mac_key`);

      const ta = client.confirm(engine.share);
      const clientSecrets = exchangeSecrets(client);
      expectHex(hex(c, "k"), clientSecrets.k, `${name}: client K`);
      expectHex(hex(c, "isk"), clientSecrets.isk, `${name}: client ISK`);
      expectHex(hex(c, "mac_key"), clientSecrets.macKey, `${name}: client mac_key`);
      expectHex(hex(c, "confirmation"), ta, `${name}: Ta`);
      expectHex(hex(c, "expected_confirmation"), CPace.tag(clientSecrets.macKey!, engine.share), `${name}: Tb the client expects`);
      expectHex(hex(b, "expected_confirmation"), CPace.tag(engineSecrets.macKey!, client.share), `${name}: Ta the engine expects`);

      const tb = engine.verify(ta);
      expect(tb !== null, `${name}: engine accepts`).toBe(bool(e, "engine_accepts"));
      const sentTb = hex(b, "confirmation");
      if (tb !== null) expectHex(sentTb, tb, `${name}: Tb`);
      expect(client.verify(sentTb), `${name}: client accepts`).toBe(bool(e, "client_accepts"));
      expect(client.used && engine.used, `${name}: both wiped`).toBe(true);
      expect(exchangeSecrets(client).k).toBeNull();
      expect(exchangeSecrets(engine).macKey).toBeNull();
      // The arrays handed out before are zeroed too, not only dropped.
      expect(clientSecrets.k!.every((x) => x === 0), `${name}: client K zeroed`).toBe(true);
      expect(engineSecrets.macKey!.every((x) => x === 0), `${name}: engine mac_key zeroed`).toBe(true);
    }
  });

  it("a fresh exchange with the same PIN and certificates pairs, with other shares each time", () => {
    const server = Uint8Array.of(9, 8, 7);
    const device = Uint8Array.of(1, 2, 3);
    const first = PinInitiator.create("042137", server, device);
    const second = PinInitiator.create("042137", server, device);
    expect(bytesToHex(first.share)).not.toBe(bytesToHex(second.share));
    expect(bytesToHex(first.sessionId)).not.toBe(bytesToHex(second.sessionId));
    const engine = PinResponder.create("042137", server, device, first.sessionId, first.share);
    const tb = engine.verify(first.confirm(engine.share));
    expect(tb).not.toBeNull();
    expect(first.verify(tb!)).toBe(true);
    expect(second.toString()).toBe("PinInitiator(…)");
    expect(JSON.stringify({ second })).not.toContain("042137");
  });

  it("a party is used once", () => {
    const cert = Uint8Array.of(4);
    const client = PinInitiator.create("000000", cert, cert);
    const engine = PinResponder.create("000000", cert, cert, client.sessionId, client.share);
    client.confirm(engine.share);
    expect(() => client.confirm(engine.share)).toThrow(PinExchangeUsedError);
    expect(client.verify(new Uint8Array(64))).toBe(false);
    expect(() => client.verify(new Uint8Array(64))).toThrow(PinExchangeUsedError);
    expect(engine.verify(new Uint8Array(64))).toBeNull();
    expect(() => engine.verify(new Uint8Array(64))).toThrow(PinExchangeUsedError);
    expect(() => PinResponder.create("000000", cert, cert, new Uint8Array(15), client.share)).toThrow(InvalidShareError);
  });
});

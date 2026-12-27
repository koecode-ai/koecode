/* Android's `connection/engine/PairingLinkTest.kt`. */
import { base64Encode } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { PairingLink, PairingLinkError, Spki, toHex } from "../../src/index";

const pin = Uint8Array.from({ length: 32 }, (_, i) => (i * 7) & 0xff);

describe("PairingLinkTest", () => {
  it("reads every field of an engine's link", () => {
    const link = PairingLink.parse(`koecode://pair?h=192.168.1.10%2Cdev-box.ts.net&p=8767&fp=${toHex(pin)}&t=tok%2Ben&n=dev%20box`);
    expect(link.hosts).toEqual(["192.168.1.10", "dev-box.ts.net"]);
    expect(link.port).toBe(8767);
    expect(link.spkiSha256).toEqual(pin);
    expect(link.spkiPin).toBe(toHex(pin));
    expect(link.token).toBe("tok+en");
    expect(link.name).toBe("dev box");
  });

  it("the fingerprint may be base64, and the port defaults to 8765", () => {
    const b64 = base64Encode(pin);
    const link = PairingLink.parse(`koecode://pair?h=10.0.2.2&fp=${b64}&t=x`);
    expect(link.spkiSha256).toEqual(pin);
    expect(link.port).toBe(PairingLink.DEFAULT_PORT);
    expect(link.name).toBeUndefined();
    const url = b64.replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
    expect(PairingLink.parse(`KOECODE://PAIR?h=a,b&fp=${url}&t=x`).spkiSha256).toEqual(pin);
  });

  it("bad links say what is wrong", () => {
    const fp = toHex(pin);
    for (const bad of [
      `https://pair?h=a&fp=${fp}&t=x`,
      "koecode://session/a/b",
      `koecode://pair?fp=${fp}&t=x`,
      "koecode://pair?h=a&t=x",
      "koecode://pair?h=a&fp=abcd&t=x",
      `koecode://pair?h=a&fp=${fp}`,
      `koecode://pair?h=a&p=99999&fp=${fp}&t=x`,
      `koecode://pair?h=a&p=port&fp=${fp}&t=x`,
      "not a link",
    ]) {
      expect(() => PairingLink.parse(bad), bad).toThrow(PairingLinkError);
      expect(PairingLink.parseOrNull(bad), bad).toBeNull();
    }
  });

  it("the token stays out of logs", () => {
    const link = PairingLink.parse(`koecode://pair?h=a&fp=${toHex(pin)}&t=secret`);
    expect(String(link)).not.toContain("secret");
    expect(JSON.stringify(link)).not.toContain("secret");
  });

  it("a pin reads as hex or base64, and shows as a short fingerprint", () => {
    expect(Spki.parsePin(toHex(pin).toUpperCase())).toEqual(pin);
    expect(Spki.parsePin(` ${base64Encode(pin)} `)).toEqual(pin);
    expect(Spki.parsePin("abcd")).toBeNull();
    expect(Spki.parsePin("zz".repeat(32))).toBeNull();
    expect(Spki.shortFingerprint(pin)).toBe("0007 0E15 1C23 2A31");
  });
  const tc = "tcomRhc2VydmVyX3B1YmxpYy1rZXk_YWJj";

  it("reads the remote access address, and a link may come with it and no host", () => {
    const fp = toHex(pin);
    const both = PairingLink.parse(`koecode://pair?h=10.0.0.5&fp=${fp}&t=x&n=box&tc=${tc}`);
    expect(both.hosts).toEqual(["10.0.0.5"]);
    expect(both.tailcat).toBe(tc);
    const only = PairingLink.parse(`koecode://pair?fp=${fp}&t=x&tc=${tc}`);
    expect(only.hosts).toEqual([]);
    expect(only.tailcat).toBe(tc);
    expect(PairingLink.parse(`koecode://pair?h=a&fp=${fp}&t=x`).tailcat).toBeUndefined();
    expect(PairingLink.parse(`koecode://pair?h=a&fp=${fp}&t=x&zz=1&tc=${tc}`).tailcat).toBe(tc);
    expect(PairingLink.parse(`koecode://pair?fp=${fp}&t=x&tc=${"a".repeat(PairingLink.MAX_TAILCAT_LENGTH)}`).tailcat).toHaveLength(1024);
  });

  it("rejects bad remote access addresses", () => {
    const fp = toHex(pin);
    for (const bad of [
      `koecode://pair?fp=${fp}&t=x`,
      `koecode://pair?fp=${fp}&t=x&tc=`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=${"a".repeat(PairingLink.MAX_TAILCAT_LENGTH + 1)}`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=tc%2Fabc`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=tc+abc`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=tc%C3%B1`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=${tc}&tc=${tc}`,
      `koecode://pair?h=a&fp=${fp}&t=x&tc=${tc}%`,
    ]) {
      expect(() => PairingLink.parse(bad), bad).toThrow(PairingLinkError);
    }
    expect(() => new PairingLink([], 8765, pin, "x")).toThrow(PairingLinkError);
    expect(() => new PairingLink([], 8765, pin, "x", undefined, "")).toThrow(PairingLinkError);
    expect(new PairingLink([], 8765, pin, "x", undefined, tc).tailcat).toBe(tc);
  });

  it("the remote access address stays out of logs, like the token", () => {
    const link = PairingLink.parse(`koecode://pair?h=a&fp=${toHex(pin)}&t=secret&tc=${tc}`);
    for (const shown of [String(link), JSON.stringify(link), `${link}`]) {
      expect(shown).not.toContain(tc);
      expect(shown).not.toContain("secret");
    }
  });

  it("random input throws nothing but PairingLinkError", () => {
    let seed = 0x5eed;
    const next = (n: number): number => {
      seed = (seed * 1_103_515_245 + 12_345) & 0x7fffffff;
      return seed % n;
    };
    const fp = toHex(pin);
    const pieces = ["koecode://pair?", "h=", "tc=", "&", "=", "%", "%2", "%C3", "+", ",", "fp=", fp, "t=", "x", "p=", "8765", "n=", "#", "?", "tc", tc, "\u0000", "é", " "];
    for (let i = 0; i < 5_000; i++) {
      let text = next(4) === 0 ? "" : "koecode://pair?";
      const count = next(14);
      for (let j = 0; j < count; j++) {
        text += next(5) === 0 ? String.fromCharCode(next(0x3000)) : pieces[next(pieces.length)]!;
      }
      try {
        PairingLink.parse(text);
      } catch (e) {
        expect(e, text).toBeInstanceOf(PairingLinkError);
      }
    }
  });
});

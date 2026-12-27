/*
 * The pairing links every client reads the same way, from the engine's
 * `protocol/schema/koewire/vectors/pairing-link.json` (never copied), and the common corpus of Tailcat
 * addresses, `tailcat-address.json`. Where this app answers otherwise, the file says so and why.
 */
import { describe, expect, it } from "vitest";
import { PairingLink } from "../../src/index";
import linkFile from "../../../../../protocol/schema/koewire/vectors/pairing-link.json";
import addressFile from "../../../../../protocol/schema/koewire/vectors/tailcat-address.json";

interface Fields {
  hosts: string[];
  port: number;
  fp: string;
  token: string;
  name: string | null;
  tc: string | null;
}
interface Vector {
  name: string;
  link: string;
  expect: Fields | null;
  differences: Record<string, { expect: Fields | null; why: string }>;
}
interface Address {
  name: string;
  tc: string;
  valid: boolean;
  differences: Record<string, { valid: boolean; why: string }>;
}

const links = (linkFile as unknown as { links: Vector[] }).links;
const addresses = (addressFile as unknown as { addresses: Address[] }).addresses;

function read(text: string): Fields | null {
  const link = PairingLink.parseOrNull(text);
  if (link === null) return null;
  return { hosts: [...link.hosts], port: link.port, fp: link.spkiPin, token: link.token, name: link.name ?? null, tc: link.tailcat ?? null };
}

describe("PairingLinkVectorsTest", () => {
  it("has the shared files", () => {
    expect(links.length).toBeGreaterThan(0);
    expect(addresses.length).toBeGreaterThan(0);
  });

  it.each(links.map((v) => [v.name, v] as const))("reads %s", (_, v) => {
    const want = v.differences["typescript"]?.expect !== undefined ? v.differences["typescript"].expect : v.expect;
    expect(read(v.link)).toEqual(want);
  });

  it.each(addresses.map((a) => [a.name, a] as const))("checks the address %s", (_, a) => {
    const want = expectedValid(a);
    expect(PairingLink.isTailcatAddress(a.tc)).toBe(want);
  });
});

function expectedValid(a: Address): boolean {
  return a.differences["typescript"]?.valid ?? a.valid;
}

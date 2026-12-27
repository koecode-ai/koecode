import type { Tint } from "@koe/shell";

/** The Mac's and Android's area palette: blue, green, orange, pink, purple, teal, indigo, brown, mint, cyan. */
const PALETTE = [
  "blue",
  "green",
  "orange",
  "pink",
  "purple",
  "teal",
  "var(--koe-system-indigo)",
  "var(--koe-system-brown)",
  "var(--koe-system-mint)",
  "var(--koe-system-cyan)",
] as const satisfies readonly Tint[];

const OFFSET = 0xcbf29ce484222325n;
const PRIME = 0x100000001b3n;
const MASK = 0xffffffffffffffffn;

/**
 * An area's chip colour, the same on every device (the Mac's `TaskAreaChip.color`, Android's `areaColor`):
 * FNV-1a (64 bits) of its lower-cased UTF-8 name over the palette, as a system colour of the tokens.
 */
export function areaColor(area: string): Tint {
  let hash = OFFSET;
  for (const byte of new TextEncoder().encode(area.toLowerCase())) {
    hash ^= BigInt(byte);
    hash = (hash * PRIME) & MASK;
  }
  return PALETTE[Number(hash % BigInt(PALETTE.length))]!;
}

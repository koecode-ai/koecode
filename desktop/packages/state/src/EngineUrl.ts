/*
 * The window's one definition of a loopback host: a host that names the computer it is used on, whatever its textual
 * form. A URL of a remote engine's loopback is loaded as it is, and its loopback travels through that engine's tunnel
 * (the core's tunnel proxy); nothing is rewritten. This is the same definition as the proxy's `is_loopback_host`
 * (crates/koe-tunnel-proxy), and both, with the other apps', are tested against the common table of loopback URL
 * cases (assets/loopback/url-cases.json). It reads the literal name only and never asks DNS.
 */

/**
 * Whether `host` names this computer: `localhost` and its subdomains, any address of `127.0.0.0/8` in the forms a
 * browser reads (`127.0.0.2`, `127.1`, `0x7f.1`, `2130706433`), the unspecified addresses `0.0.0.0` and `::`, `::1`
 * and IPv4-mapped loopback (`::ffff:127.0.0.1`). Brackets, a trailing dot, an IPv6 zone and case do not matter.
 */
export function isLoopbackHost(host: string): boolean {
  let name = host.toLowerCase();
  if (name.length >= 2 && name.startsWith("[") && name.endsWith("]")) name = name.slice(1, -1);
  while (name.endsWith(".")) name = name.slice(0, -1);
  if (name === "") return false;
  if (name === "localhost" || name.endsWith(".localhost")) return true;
  if (name.includes(":")) return isLoopbackIpv6(name);
  const address = ipv4Number(name);
  return address !== null && isLoopbackIpv4(address);
}

/** Whether `url` is an address with a loopback host ({@link isLoopbackHost}); false when it is not a URL. */
export function isLoopbackUrl(url: string): boolean {
  try {
    const host = new URL(url).hostname;
    return host !== "" && isLoopbackHost(host);
  } catch {
    return false;
  }
}

function isLoopbackIpv4(address: number): boolean {
  return address >>> 24 === 127 || address === 0;
}

/** The canonical form the URL parser writes of an IPv4-mapped address (`[::ffff:7f00:1]`). */
const MAPPED = /^\[::ffff:([0-9a-f]{1,4}):([0-9a-f]{1,4})\]$/;

function isLoopbackIpv6(host: string): boolean {
  // A zone (`::1%lo0`) does not change the address.
  const address = host.split("%")[0] ?? "";
  let canonical: string;
  try {
    canonical = new URL(`http://[${address}]/`).hostname;
  } catch {
    return false;
  }
  if (canonical === "[::1]" || canonical === "[::]") return true;
  const mapped = MAPPED.exec(canonical);
  if (mapped === null) return false;
  return isLoopbackIpv4(((parseInt(mapped[1]!, 16) << 16) | parseInt(mapped[2]!, 16)) >>> 0);
}

/**
 * The address `inet_aton` (and a browser's URL parser) reads in `name`: one to four parts separated by dots, each
 * decimal, octal (a leading `0`) or hexadecimal (`0x`), the last one filling the bytes left. Null when it is not an
 * address (a name with letters, an empty part, a part too large).
 */
function ipv4Number(name: string): number | null {
  const parts = name.split(".");
  if (parts.length > 4) return null;
  const numbers: number[] = [];
  for (const part of parts) {
    const n = ipv4Part(part);
    if (n === null) return null;
    numbers.push(n);
  }
  const last = numbers.pop()!;
  if (numbers.some((n) => n > 255)) return null;
  const freeBits = 8 * (4 - numbers.length);
  if (last >= 2 ** freeBits) return null;
  let address = 0;
  numbers.forEach((n, i) => {
    address += n * 2 ** (24 - 8 * i);
  });
  return address + last;
}

function ipv4Part(part: string): number | null {
  let digits = part;
  let radix = 10;
  if (/^0x/i.test(part)) {
    digits = part.slice(2);
    radix = 16;
  } else if (part.length > 1 && part.startsWith("0")) {
    digits = part.slice(1);
    radix = 8;
  }
  // `0x` alone is 0, as `inet_aton` reads it; an empty part is not an address.
  if (digits === "") return radix === 16 ? 0 : null;
  const valid = radix === 16 ? /^[0-9a-f]+$/i : radix === 8 ? /^[0-7]+$/ : /^[0-9]+$/;
  if (digits.length > 12 || !valid.test(digits)) return null;
  return parseInt(digits, radix);
}

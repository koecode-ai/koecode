import { Spki, toHex } from "../Spki";

/** What is wrong with a text that should be a pairing link. */
export class PairingLinkError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PairingLinkError";
  }
}

function requirePort(port: number): void {
  if (!Number.isInteger(port) || port < 1 || port > 65_535) throw new PairingLinkError(`Bad port: ${port}`);
}

/**
 * A pairing link, from `koecode pair`, a QR code or the clipboard:
 * `koecode://pair?h=<hosts>&fp=<base64url SPKI SHA-256>&t=<one-time token>&n=<name>`.
 *
 * - `h`: the engine's addresses, comma separated, in the engine's order; the pairing and every later
 *   connection try them in that order.
 * - `fp`: the SHA-256 of the engine's SPKI, unpadded base64url of all 32 bytes; the connection
 *   pins it from the first byte (no trust on first use).
 * - `p`: the port, 8765 when absent; `n`: the engine's name, optional.
 * - `tc`: the engine's remote access address, optional and opaque to the app (its own engine forwards
 *   to it). A link needs `h`, `tc` or both. It is a bearer secret: like the token, it stays out of logs.
 */
export class PairingLink {
  static readonly DEFAULT_PORT = 8765;
  /** The longest remote access address the app keeps or hands to its engine. */
  static readonly MAX_TAILCAT_LENGTH = 1024;

  readonly hosts: readonly string[];
  readonly port: number;
  readonly spkiSha256: Uint8Array;
  readonly token: string;
  readonly name: string | undefined;
  /** The remote access address (`tc`), when the engine is reachable that way. */
  readonly tailcat: string | undefined;

  constructor(
    hosts: readonly string[],
    port: number,
    spkiSha256: Uint8Array,
    token: string,
    name?: string,
    tailcat?: string,
  ) {
    if (hosts.some((host) => host.trim() === "")) throw new PairingLinkError("Empty host");
    if (tailcat !== undefined && !PairingLink.isTailcatAddress(tailcat)) {
      throw new PairingLinkError("Bad remote access address (tc)");
    }
    if (hosts.length === 0 && tailcat === undefined) throw new PairingLinkError("No host (h) and no remote access address (tc)");
    requirePort(port);
    if (spkiSha256.length !== Spki.PIN_BYTES) throw new PairingLinkError("The fingerprint is not a SHA-256");
    if (token === "") throw new PairingLinkError("No token");
    this.hosts = [...hosts];
    this.port = port;
    this.spkiSha256 = spkiSha256;
    this.token = token;
    this.name = name;
    this.tailcat = tailcat;
  }

  /**
   * Whether `text` may be a remote access address: 1 to {@link MAX_TAILCAT_LENGTH} characters of the
   * base64url alphabet. The app does not look inside it; its engine checks the rest.
   */
  static isTailcatAddress(text: string): boolean {
    return text.length >= 1 && text.length <= PairingLink.MAX_TAILCAT_LENGTH && /^[A-Za-z0-9_-]+$/.test(text);
  }

  /** The pin as the registry and the core take it: 64 hex digits. */
  get spkiPin(): string {
    return toHex(this.spkiSha256);
  }

  /** Without the token and the remote access address: they stay out of logs. */
  toString(): string {
    const tailcat = this.tailcat === undefined ? "" : ", tc=…";
    return `PairingLink(hosts=${this.hosts.join(",")}, port=${this.port}, name=${this.name ?? "-"}, token=…${tailcat})`;
  }

  toJSON(): unknown {
    return { hosts: this.hosts, port: this.port, name: this.name, token: "…", ...(this.tailcat === undefined ? {} : { tailcat: "…" }) };
  }

  /** The link in `text`, or a {@link PairingLinkError} saying what is wrong with it. */
  static parse(text: string): PairingLink {
    const match = /^([a-zA-Z][a-zA-Z0-9+.-]*):\/\/([^/?#]*)([^?#]*)(?:\?([^#]*))?(?:#.*)?$/.exec(text.trim());
    if (match === null) throw new PairingLinkError("Not a link");
    const [, scheme = "", host = "", path = "", rawQuery = ""] = match;
    if (scheme.toLowerCase() !== "koecode" || host.toLowerCase() !== "pair" || (path !== "" && path !== "/")) {
      throw new PairingLinkError("Not a koecode://pair link");
    }
    const query = new Map<string, string>();
    for (const part of rawQuery.split("&")) {
      if (part === "") continue;
      const at = part.indexOf("=");
      const key = decode(at < 0 ? part : part.slice(0, at));
      // Two remote access addresses would leave the app guessing which one the engine meant.
      if (key === "tc" && query.has(key)) throw new PairingLinkError("Repeated remote access address (tc)");
      query.set(key, at < 0 ? "" : decode(part.slice(at + 1)));
    }
    const hosts = (query.get("h") ?? "").split(",").map((h) => h.trim()).filter((h) => h !== "");
    const tailcat = query.get("tc");
    if (tailcat !== undefined && !PairingLink.isTailcatAddress(tailcat)) {
      throw new PairingLinkError("Bad remote access address (tc)");
    }
    if (hosts.length === 0 && tailcat === undefined) throw new PairingLinkError("The link has no host (h)");
    const rawPort = query.get("p");
    let port = PairingLink.DEFAULT_PORT;
    if (rawPort !== undefined) {
      if (!/^[+-]?\d+$/.test(rawPort)) throw new PairingLinkError(`Bad port (p): ${rawPort}`);
      port = Number.parseInt(rawPort, 10);
    }
    // A base64 `fp` sent unencoded has its "+" read as a space by the query decoding.
    const rawFingerprint = query.get("fp");
    const fingerprint = rawFingerprint === undefined ? null : Spki.parsePin(rawFingerprint.replaceAll(" ", "+"));
    if (fingerprint === null) throw new PairingLinkError("Missing or bad fingerprint (fp)");
    const token = query.get("t");
    if (token === undefined || token === "") throw new PairingLinkError("The link has no token (t)");
    const name = query.get("n");
    const shownName = name === undefined || name.trim() === "" ? undefined : name;
    return new PairingLink(hosts, port, fingerprint, token, shownName, tailcat);
  }

  /** The link in `text`, or null when it is not a valid pairing link. */
  static parseOrNull(text: string): PairingLink | null {
    try {
      return PairingLink.parse(text);
    } catch (e) {
      if (e instanceof PairingLinkError) return null;
      throw e;
    }
  }
}

/** A query part as a form decodes it: `+` is a space, `%XX` a byte of UTF-8. */
function decode(text: string): string {
  try {
    return decodeURIComponent(text.replaceAll("+", " "));
  } catch {
    throw new PairingLinkError("Bad encoding");
  }
}

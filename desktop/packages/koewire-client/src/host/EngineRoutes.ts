import type { DirectAddress } from "@koecode/koewire";

export interface Endpoint {
  readonly host: string;
  readonly port: number;
}

export type EngineRoutes = {
  readonly version: 1;
  /** Only legacy rows await the one-time replacement. Desktop has no promotion candidate. */
  readonly source: "legacy" | "link" | "engine";
  readonly rows: readonly (Endpoint & { readonly kind?: DirectAddress["kind"] })[];
  readonly app?: Endpoint;
};

export function validPort(port: number): boolean {
  return Number.isInteger(port) && port > 0 && port <= 65535;
}

// The URL parser canonicalizes IPv6 literals locally. Never give it a DNS name
// (it would interpret numeric labels as abbreviated or octal IPv4 addresses).
function canonical(host: string): string {
  if (host.includes(":") && /^[0-9a-f:.]+$/i.test(host)) {
    try {
      return new URL(`http://[${host}]/`).hostname;
    } catch {
      return "";
    }
  }
  return host.toLowerCase().replace(/\.$/, "");
}

function validHost(host: string): boolean {
  if (typeof host !== "string" || host.length > 253 || !/^[a-z0-9.:-]+$/i.test(host)) return false;
  const name = canonical(host);
  if (host.includes(":")) return name.startsWith("[");
  const parts = name.split(".");
  if (/^[0-9.]+$/.test(name)) {
    return parts.length === 4 && parts.every(part => String(Number(part)) === part && Number(part) <= 255);
  }
  return parts.every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label));
}

export function endpoint({ host, port }: Endpoint): Endpoint {
  if (!validHost(host) || !validPort(port)) throw new Error("Invalid endpoint");
  return { host, port };
}

export function engineRows(rows: readonly DirectAddress[]): DirectAddress[] {
  if (!Array.isArray(rows) || rows.length > 8) throw new Error("Invalid address list");
  return rows.map(({ host, port, kind }: DirectAddress) => {
    if (kind !== "local_name" && kind !== "short_name" && kind !== "additional" && kind !== "ip") throw new Error("Invalid address kind");
    return { ...endpoint({ host, port }), kind };
  });
}

/** Copy the inputs so neither the registry nor a running round tracks edits to the other. */
export function directSnapshot(routes: EngineRoutes): EngineRoutes["rows"] {
  const seen = new Set<string>();
  const result = [];
  for (const row of [...routes.rows, ...(routes.app ? [routes.app] : [])]) {
    const key = JSON.stringify([canonical(row.host), row.port]);
    if (seen.has(key)) continue;
    seen.add(key);
    result.push({ ...row });
  }
  return result;
}

export function readRoutes(routes: EngineRoutes, port: number): EngineRoutes {
  const { version, source, rows, app } = routes;
  if (version !== 1 || !Array.isArray(rows)) throw new Error("Invalid routes");
  const extra = app === undefined ? {} : { app: endpoint(app) };
  if (source === "engine") return { version, source, rows: engineRows(rows as DirectAddress[]), ...extra };
  if (source !== "legacy" && source !== "link") throw new Error("Invalid route source");
  const original = rows.map(row => {
    if (typeof row.host !== "string" || !row.host.trim() || row.port !== port) throw new Error("Invalid stored host");
    return { host: row.host, port };
  });
  return { version, source, rows: original, ...extra };
}

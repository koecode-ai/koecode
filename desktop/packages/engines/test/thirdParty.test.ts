// @vitest-environment node
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

/*
 * The third-party list of this package and its crate, for the Licenses view and the Linux packaging: every library the
 * app ships because of this feature is there, with the version the lockfiles pin.
 */

const pkg = join(import.meta.dirname, "..");
const desktop = join(pkg, "..", "..");

interface Component {
  readonly name: string;
  readonly version: string;
  readonly kind: string;
  readonly license: string;
  readonly attribution: string;
  readonly source: string;
  readonly url: string;
  readonly delivery: string;
  readonly npm?: string;
  readonly crate?: string;
  readonly target?: string;
}

const list = JSON.parse(readFileSync(join(pkg, "third-party.json"), "utf8")) as { format: string; components: Component[] };
const packageJson = JSON.parse(readFileSync(join(pkg, "package.json"), "utf8")) as { dependencies: Record<string, string> };
const lock = JSON.parse(readFileSync(join(desktop, "package-lock.json"), "utf8")) as { packages: Record<string, { version?: string }> };
const cargoLock = readFileSync(join(desktop, "Cargo.lock"), "utf8");
const crateToml = readFileSync(join(desktop, "crates", "koe-engines", "Cargo.toml"), "utf8");

/** The versions of `name` in Cargo.lock. */
function lockedCrate(name: string): string[] {
  const versions: string[] = [];
  const re = new RegExp(`\\[\\[package\\]\\]\\nname = "${name.replace(/[-]/g, "\\-")}"\\nversion = "([^"]+)"`, "g");
  for (const m of cargoLock.matchAll(re)) versions.push(m[1]!);
  return versions;
}

describe("third-party.json", () => {
  it("has the koe-third-party/1 format and every field of each component", () => {
    expect(list.format).toBe("koe-third-party/1");
    for (const c of list.components) {
      for (const field of ["name", "version", "kind", "license", "attribution", "source", "url", "delivery"] as const) {
        expect(c[field], `${c.name}.${field}`).toBeTruthy();
      }
      expect(c.npm !== undefined || c.crate !== undefined, `${c.name}: npm or crate`).toBe(true);
      if (c.target !== undefined) expect(["linux", "macos"]).toContain(c.target);
    }
  });

  it("lists every npm dependency the app ships from this package, at the version package-lock.json pins", () => {
    const ours = Object.keys(packageJson.dependencies).filter((d) => !d.startsWith("@koe/") && !d.startsWith("@koecode/") && !d.startsWith("@tauri-apps/"));
    const listed = list.components.filter((c) => c.npm !== undefined);
    expect(listed.map((c) => c.npm).sort()).toEqual(ours.sort());
    for (const c of listed) {
      expect(packageJson.dependencies[c.npm!], `${c.npm} is pinned exactly`).toBe(c.version);
      expect(lock.packages[`node_modules/${c.npm}`]?.version, `${c.npm} in package-lock.json`).toBe(c.version);
    }
  });

  it("lists the crate's secret-store dependencies, each at the version Cargo.lock pins", () => {
    for (const name of ["keyring-core", "apple-native-keyring-store", "zbus-secret-service-keyring-store"]) {
      expect(crateToml, `${name} is a dependency of koe-engines`).toContain(name);
      expect(list.components.some((c) => c.crate === name), `${name} is listed`).toBe(true);
    }
    for (const c of list.components.filter((c) => c.crate !== undefined)) {
      expect(lockedCrate(c.crate!), `${c.crate} in Cargo.lock`).toContain(c.version);
    }
  });
});

import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { describe, expect, it } from "vitest";

/*
 * Remote access (Tailcat) in the code the desktop app ships. The app has no Tailcat of its own: a remote engine's
 * address goes to the own engine (`remote.forward`), which opens a local forward, and the Rust core dials that port
 * with the same TLS and pin as over TCP. So two things must hold in every shipped source, and these tests search for
 * them:
 *
 * - nothing can make the engine trust a test relay: the engine's `--tailcat-derp-insecure` (and any other relay
 *   option) is passed only by the test harness (scripts/real-engines.sh), never by the app, its crates or the
 *   sidecar's launcher;
 * - no log call of the window's code carries a remote access address or a link's token.
 */

const desktop = join(import.meta.dirname, "..", "..");

/** The sources that end up in the app: the window, the packages' sources, the crates' sources and the Tauri app. */
const SHIPPED_ROOTS = ["app/src", "packages", "crates", "src-tauri/src", "src-tauri"];

/** Folders that are not shipped code (tests, fixtures, generated or installed files). */
const SKIPPED_DIRS = new Set(["node_modules", "test", "tests", "real", "testing", "target", "dist", "gen", "icons", "licenses", "screens"]);

const SOURCE = /\.(ts|tsx|rs|json|toml|plist)$/;

function shippedFiles(): string[] {
  const files = new Set<string>();
  const walk = (dir: string, depth: number) => {
    for (const name of readdirSync(dir)) {
      const path = join(dir, name);
      if (statSync(path).isDirectory()) {
        if (!SKIPPED_DIRS.has(name) && depth > 0) walk(path, depth - 1);
      } else if (SOURCE.test(name) && !/\.test\.tsx?$/.test(name) && !name.endsWith("_test.rs")) {
        files.add(path);
      }
    }
  };
  for (const root of SHIPPED_ROOTS) walk(join(desktop, root), root === "src-tauri" ? 0 : 12);
  return [...files].sort();
}

/** `text` with its comments blanked (their lines kept, so line numbers still match). */
function withoutComments(text: string): string {
  return text.replace(/\/\*[\s\S]*?\*\//g, (c) => c.replace(/[^\n]/g, " ")).replace(/^(\s*)\/\/.*$/gm, "$1");
}

/** The text of each call to `callee(` in `text` (up to its closing parenthesis), with its line. */
function calls(text: string, callee: RegExp): { line: number; text: string }[] {
  const found: { line: number; text: string }[] = [];
  for (const match of text.matchAll(callee)) {
    let depth = 0;
    let end = match.index;
    for (; end < text.length; end++) {
      const c = text[end];
      if (c === "(") depth++;
      else if (c === ")" && --depth === 0) break;
    }
    found.push({ line: text.slice(0, match.index).split("\n").length, text: text.slice(match.index, end + 1) });
  }
  return found;
}

function sourceName(path: string): string {
  return path.replaceAll("\\", "/");
}

describe("remote access in the shipped sources", () => {
  const files = shippedFiles();

  it("uses the same source names for Windows scans and the PIN exception", () => {
    expect(sourceName(String.raw`packages\engines\src\pairing\EnginePairing.ts`)).toBe("packages/engines/src/pairing/EnginePairing.ts");
  });

  it("searches the window, the packages, the crates and the Tauri app", () => {
    const names = files.map((f) => sourceName(relative(desktop, f)));
    expect(names).toContain("packages/koewire-client/src/host/RemoteForwards.ts");
    expect(names).toContain("crates/koe-engine-supervisor/src/launcher.rs");
    expect(names).toContain("src-tauri/tauri.conf.json");
    expect(names.some((n) => n.includes("/test/") || n.includes("/real/"))).toBe(false);
  });

  it("no shipped source can make the engine trust a test relay, nor choose its relay", () => {
    const relayOptions = /tailcat-derp|derp-insecure|KOE_REAL_DERP|InsecureForTests|insecure_for_tests/i;
    const offenders = files.filter((f) => relayOptions.test(readFileSync(f, "utf8"))).map((f) => sourceName(relative(desktop, f)));
    expect(offenders).toEqual([]);
    // The harness passes it, so the search would see it there.
    expect(readFileSync(join(desktop, "scripts/real-engines.sh"), "utf8")).toMatch(relayOptions);
  });

  it("no log call of the window's code carries a remote access address or a link's token", () => {
    const logCall = /\b(?:this\.)?(?:logger|log|console\.(?:log|info|warn|error|debug))\s*\(/g;
    // What a call passes: its event name (a plain string) does not count, a value does.
    const secret = /tailcat|\baddress\b|\btoken\b|\btc\b|originalLink|\blink\b/i;
    /** The PIN pairing logs the host the user typed (a LAN address), never a remote access one. */
    const allowed = new Set(["packages/engines/src/pairing/EnginePairing.ts:pairing_pin_open"]);
    const offenders: string[] = [];
    let searched = 0;
    for (const file of files.filter((f) => /\.tsx?$/.test(f))) {
      const name = sourceName(relative(desktop, file));
      const code = withoutComments(readFileSync(file, "utf8"));
      for (const call of calls(code, logCall)) {
        searched++;
        const event = /^[^(]*\(\s*"([^"]*)"/.exec(call.text)?.[1];
        const values = call.text.replace(/^[^(]*\(\s*"[^"]*"/, "");
        if (secret.test(values) && !allowed.has(`${name}:${event}`)) offenders.push(`${name}:${call.line} ${call.text}`);
      }
    }
    expect(searched, "log calls searched").toBeGreaterThan(20);
    expect(offenders).toEqual([]);
  });
});

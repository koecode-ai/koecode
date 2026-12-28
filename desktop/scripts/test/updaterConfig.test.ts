/*
 * The updater's configuration as the builds read it (docs/updates.md): a normal build only takes https and the
 * production key; http and a test key are only for the test builds; and no signing key is ever in the repository.
 */
import { spawnSync } from "node:child_process";
import { chmodSync, cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";

function json(path: string): Record<string, unknown> {
  return JSON.parse(readFileSync(join(DESKTOP_ROOT, path), "utf8")) as Record<string, unknown>;
}

function updater(config: Record<string, unknown>): Record<string, unknown> | undefined {
  return (config["plugins"] as Record<string, Record<string, unknown>> | undefined)?.["updater"];
}

const DANGEROUS = ["dangerousInsecureTransportProtocol", "dangerousAcceptInvalidCerts", "dangerousAcceptInvalidHostnames"];

describe("the updater's configuration", () => {
  it("a normal build: https endpoints only, no dangerous switch, the production key, the signed version required", () => {
    const production = updater(json("src-tauri/tauri.conf.json"));
    expect(production).toBeDefined();
    const endpoints = production?.["endpoints"] as string[];
    expect(endpoints.length).toBeGreaterThan(0);
    for (const endpoint of endpoints) expect(endpoint).toMatch(/^https:\/\//);
    for (const flag of DANGEROUS) expect(production?.[flag]).toBeUndefined();
    // The production key: the base64 of a minisign public key file, whose comment names the key's own id.
    const [comment, key] = Buffer.from(production?.["pubkey"] as string, "base64").toString("utf8").split("\n");
    const bytes = Buffer.from(key ?? "", "base64");
    expect(bytes).toHaveLength(42);
    expect(bytes.subarray(0, 2).toString()).toBe("Ed");
    const id = Buffer.from(bytes.subarray(2, 10)).reverse().toString("hex").toUpperCase();
    expect(comment).toBe(`untrusted comment: minisign public key: ${id}`);
    expect(production?.["requireSignedVersion"]).toBe(true);
    // Windows has a separate release version and feed. It inherits the signing policy.
    for (const os of ["macos", "windows", "linux"]) {
      const config = json(`src-tauri/tauri.${os}.conf.json`);
      const allowed = ["$schema", "productName", "app"];
      if (os === "windows") {
        allowed.push("version", "plugins", "bundle");
        expect(config["version"]).toMatch(/^\d+\.\d+\.\d+$/);
        expect(config["plugins"]).toEqual({
          updater: { endpoints: ["https://get.koecode.ai/desktop/windows/latest.json"] },
        });
        // Only the installer hook that unpacks ConPTY. Signing and packaging stay in the shared configuration.
        expect(config["bundle"]).toEqual({ windows: { nsis: { installerHooks: "./conpty.nsh" } } });
      }
      expect(config["app"]).toBeDefined();
      expect(Object.keys(config).filter((key) => !allowed.includes(key))).toEqual([]);
    }
  });

  it("the test configuration: http to the local server and no key of its own (it comes from outside the repository)", () => {
    const test = updater(json("src-tauri/tauri.test-updates.conf.json"));
    expect(test?.["dangerousInsecureTransportProtocol"]).toBe(true);
    for (const endpoint of test?.["endpoints"] as string[]) expect(endpoint).toMatch(/^http:\/\/127\.0\.0\.1:/);
    expect(test?.["pubkey"]).toBeUndefined();
  });

  it("only test builds take the test configuration: the feature is off by default and package.sh enables it with it", () => {
    for (const manifest of ["src-tauri/Cargo.toml", "crates/koe-distribution/Cargo.toml"]) {
      const text = readFileSync(join(DESKTOP_ROOT, manifest), "utf8");
      expect(text).toMatch(/^test-updates = /m);
      expect(text).not.toMatch(/^default = .*test-updates/m);
    }
    const app = readFileSync(join(DESKTOP_ROOT, "src-tauri/Cargo.toml"), "utf8");
    expect(app).toMatch(/koe-distribution = \{[^}]*features = \["tauri"\]/);
    const script = readFileSync(join(DESKTOP_ROOT, "scripts/package.sh"), "utf8");
    const uses = script.split("\n").filter((line) => line.includes("--config src-tauri/tauri.test-updates.conf.json"));
    expect(uses).toHaveLength(1);
    expect(uses[0]).toContain("--features test-updates");
  });

  it.skipIf(process.platform === "win32")("package.sh stops a package to give out without the production key, before building", () => {
    const root = mkdtempSync(join(tmpdir(), "koe-package-key-"));
    try {
      for (const dir of ["scripts", "src-tauri", "bin", "packages"]) mkdirSync(join(root, dir));
      cpSync(join(DESKTOP_ROOT, "scripts/package.sh"), join(root, "scripts/package.sh"));
      // The build's first command: it stops there, which says the key was accepted.
      writeFileSync(join(root, "bin/npm"), "#!/bin/sh\necho building\nexit 1\n");
      chmodSync(join(root, "bin/npm"), 0o755);
      const build = (pubkey: string, env: Record<string, string> = {}): string => {
        writeFileSync(join(root, "src-tauri/tauri.conf.json"), JSON.stringify({ plugins: { updater: { pubkey } } }));
        const run = spawnSync("bash", [join(root, "scripts/package.sh"), "--inside", "amd64", "1.2.3", "1.2.3"], {
          encoding: "utf8",
          env: { PATH: `${join(root, "bin")}:${process.env["PATH"] ?? ""}`, KOE_PACKAGE_OUT: join(root, "packages"), ...env },
        });
        expect(run.status).toBe(1);
        return run.stdout + run.stderr;
      };
      for (const empty of ["", "  "]) {
        expect(build(empty)).toContain("no public key");
        expect(build(empty)).not.toContain("building");
      }
      expect(build("a key")).toBe("building\n");
      expect(build("", { KOECODE_EPHEMERAL_KEY: "1" })).toBe("building\n");
      expect(build("", { KOE_UPDATER_TEST_PUBKEY: "dGVzdA==" })).toBe("building\n");
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });

  it("no signing key is in the repository", () => {
    const root = resolve(DESKTOP_ROOT, "..");
    // A minisign secret key (Tauri's signer writes it as base64), in text or encoded.
    // Built here, so that this file does not carry the marker itself.
    const marker = ["untrusted comment:", "rsign", "encrypted", "secret", "key"].join(" ");
    const markers = [marker, Buffer.from(marker).toString("base64").slice(0, 40)];
    // git searches in parallel every tracked and new file, binaries included, but what git ignores.
    // Reading them one by one here took longer than a test may on a busy machine.
    const search = spawnSync("git", ["-C", root, "grep", "--untracked", "--text", "--files-with-matches", "--fixed-strings", ...markers.flatMap((m) => ["-e", m])], { encoding: "utf8" });
    // Status 1 is «nothing found»; a search that could not run answers another one.
    expect({ status: search.status, found: search.stdout, errors: search.stderr }).toEqual({ status: 1, found: "", errors: "" });
  });
});

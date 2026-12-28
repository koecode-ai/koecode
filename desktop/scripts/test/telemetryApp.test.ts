/*
 * The publisher's TelemetryDeck app of a build (scripts/telemetry-app.ts), and scripts/package.sh, which stops an
 * official release without its app id before compiling, and no other build.
 */
import { spawnSync } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";
import { telemetryApp } from "../telemetry-app.ts";

let repository = "";
let root = "";
beforeEach(() => {
  repository = mkdtempSync(join(tmpdir(), "koe-telemetry-"));
  root = join(repository, "desktop");
  mkdirSync(root);
});
afterEach(() => {
  rmSync(repository, { recursive: true, force: true });
});

const localFile = (id: string): void => writeFileSync(join(root, ".env.local"), `KOECODE_TELEMETRYDECK_APP_ID_DESKTOP=${id}\n`);

describe("the TelemetryDeck app of a build", () => {
  it("is the environment's, else .env.local's, else none", () => {
    expect(telemetryApp(root, {})).toEqual({ appId: "", namespace: "" });
    localFile("from-file");
    expect(telemetryApp(root, { KOECODE_TELEMETRYDECK_NAMESPACE: "space" })).toEqual({ appId: "from-file", namespace: "space" });
    expect(telemetryApp(root, { KOECODE_TELEMETRYDECK_APP_ID_DESKTOP: " from-env " }).appId).toBe("from-env");
    expect(telemetryApp(root, { KOECODE_TELEMETRYDECK_APP_ID_DESKTOP: "" }).appId).toBe("");
  });

  it.skipIf(process.platform === "win32")("package.sh stops an official release without it, before compiling", () => {
    for (const dir of ["scripts", "src-tauri", "bin", "packages"]) mkdirSync(join(root, dir));
    for (const script of ["package.sh", "telemetry-app.ts"]) cpSync(join(DESKTOP_ROOT, "scripts", script), join(root, "scripts", script));
    symlinkSync(join(DESKTOP_ROOT, "node_modules"), join(root, "node_modules"));
    writeFileSync(join(root, "src-tauri/tauri.conf.json"), JSON.stringify({ plugins: { updater: { pubkey: "a key" } } }));
    cpSync(join(DESKTOP_ROOT, "../release.json"), join(repository, "release.json"));
    writeFileSync(join(root, "bin/npm"), "#!/bin/sh\n", { mode: 0o755 });
    // The first thing the build compiles: it stops there.
    writeFileSync(join(root, "scripts/build-engine.sh"), "#!/bin/sh\necho compiling\nexit 1\n", { mode: 0o755 });
    const build = (env: Record<string, string>): string => {
      const run = spawnSync("bash", [join(root, "scripts/package.sh"), "--inside", "amd64", "1.2.3", "1.2.3"], {
        encoding: "utf8",
        env: { PATH: `${join(root, "bin")}:${process.env["PATH"] ?? ""}`, KOE_PACKAGE_OUT: join(root, "packages"), ...env },
      });
      expect(run.status).toBe(1);
      return run.stdout + run.stderr;
    };
    const official = { KOE_REQUIRE_TELEMETRY: "1" };
    expect(build({})).toBe("compiling\n");
    const stopped = build(official);
    expect(stopped).toContain("no TelemetryDeck app id");
    expect(stopped).not.toContain("compiling");
    localFile("from-file");
    expect(build(official)).toBe("compiling\n");
  });
});

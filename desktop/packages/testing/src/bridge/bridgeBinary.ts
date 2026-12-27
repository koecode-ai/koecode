import { execFileSync } from "node:child_process";
import { join, resolve } from "node:path";

/** `desktop/`, from `packages/testing/src/bridge`. */
const desktop = resolve(import.meta.dirname, "..", "..", "..", "..");

/** Where cargo builds: `CARGO_TARGET_DIR`, else `$KOECODE_BUILD_DIR/cargo-target` (as scripts/check.sh), else `desktop/target`. */
export function cargoTargetDir(env: NodeJS.ProcessEnv = process.env): string {
  const explicit = env["CARGO_TARGET_DIR"];
  if (explicit) return explicit;
  const buildDir = env["KOECODE_BUILD_DIR"];
  return buildDir ? join(buildDir, "cargo-target") : join(desktop, "target");
}

let built: string | undefined;

/**
 * The path of `koe-conn-bridge` (the test bridge of the core, in `koe-tunnel-proxy`): `KOE_CONN_BRIDGE` when set;
 * otherwise it is built with cargo (incremental: a moment when it is up to date) in {@link cargoTargetDir},
 * once per process. It throws with cargo's output when the build fails.
 */
export function bridgeBinary(env: NodeJS.ProcessEnv = process.env): string {
  const given = env["KOE_CONN_BRIDGE"];
  if (given) return given;
  if (built !== undefined) return built;
  const target = cargoTargetDir(env);
  try {
    execFileSync("cargo", ["build", "--locked", "-p", "koe-tunnel-proxy", "--bin", "koe-conn-bridge"], {
      cwd: desktop,
      env: { ...env, CARGO_TARGET_DIR: target },
      stdio: ["ignore", "pipe", "pipe"],
      encoding: "utf8",
    });
  } catch (e) {
    const output = (e as { stderr?: string }).stderr ?? String(e);
    throw new Error(`koe-conn-bridge did not build:\n${output}`);
  }
  built = join(target, "debug", process.platform === "win32" ? "koe-conn-bridge.exe" : "koe-conn-bridge");
  return built;
}

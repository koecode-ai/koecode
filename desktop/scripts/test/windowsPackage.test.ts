/*
 * The two halves of the Windows build (scripts/package.sh --windows-build and --windows-bundle), with stand-ins for
 * its tools: what the first leaves is all the second needs, and only the second can sign.
 */
import { spawnSync } from "node:child_process";
import { cpSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";

const APP = "koecode-desktop.exe";
const ENGINE = "koecode-x86_64-pc-windows-msvc.exe";
const INSTALLER = "KoeCode_1.2.3_x64-setup.exe";
const SIGN = '{"bundle":{"windows":{"signCommand":"sign %1"}}}';

let root = "";
beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "koe-windows-package-"));
});
afterEach(() => {
  rmSync(root, { recursive: true, force: true });
});

/** One half in a machine of its own, sharing only the packages' folder. */
function half(machine: string, option: string, env: Record<string, string> = {}) {
  writeFileSync(join(root, "release.json"), JSON.stringify({ build: 30005 }));
  const files: Record<string, string> = {
    "src-tauri/tauri.conf.json": JSON.stringify({ plugins: { updater: { pubkey: "a key" } } }),
    "scripts/build-engine.sh": `#!/bin/sh\nmkdir -p src-tauri/binaries\ncat >src-tauri/binaries/koecode-$1.exe <<EOF
#!/bin/sh
echo '{"version":"$KOE_ENGINE_VERSION","build":$KOE_BUILD_NUMBER,"os":"windows","arch":"amd64"}'
EOF\nchmod +x src-tauri/binaries/*\n`,
    "bin/npm": "#!/bin/sh\n",
    // Tauri: `build` compiles the app; `bundle` makes an installer of the app and the engine it finds.
    "bin/npx": `#!/bin/sh
echo "$@" >>calls
release="$CARGO_TARGET_DIR/release"
if [ "$2" = build ]; then mkdir -p "$release" && echo app >"$release/${APP}"; exit; fi
mkdir -p "$release/bundle/nsis" && cat "$release/${APP}" src-tauri/binaries/${ENGINE} >"$release/bundle/nsis/${INSTALLER}"
`,
  };
  for (const [name, content] of Object.entries(files)) {
    mkdirSync(dirname(join(root, machine, name)), { recursive: true });
    writeFileSync(join(root, machine, name), content, { mode: 0o755 });
  }
  cpSync(join(DESKTOP_ROOT, "scripts/package.sh"), join(root, machine, "scripts/package.sh"));
  const packages = join(root, machine, "packages");
  mkdirSync(packages, { recursive: true });
  const run = spawnSync("bash", [join(root, machine, "scripts/package.sh"), option, "1.2.3"], {
    encoding: "utf8",
    env: { PATH: `${join(root, machine, "bin")}:${process.env["PATH"] ?? ""}`, KOE_PACKAGE_OUT: packages, ...env },
  });
  const read = (name: string): string => readFileSync(join(root, machine, name), "utf8");
  return { output: run.stdout + run.stderr, status: run.status, packages, read };
}

describe.skipIf(process.platform === "win32")("the Windows build in two halves", () => {
  it("bundles, signing, what the build left unsigned, and compiles nothing", () => {
    const build = half("build", "--windows-build");
    expect({ status: build.status, output: build.output }).toMatchObject({ status: 0 });
    expect(readdirSync(build.packages).sort()).toEqual([APP, ENGINE].sort());
    expect(build.read("calls")).not.toContain("signCommand");

    cpSync(build.packages, join(root, "sign/packages"), { recursive: true });
    const bundle = half("sign", "--windows-bundle", { KOE_WINDOWS_SIGN_CONFIG: SIGN });
    expect({ status: bundle.status, output: bundle.output }).toMatchObject({ status: 0 });
    expect(bundle.read("calls")).toMatch(/^tauri bundle [^\n]*signCommand[^\n]*\n$/);
    expect(bundle.read(`packages/${INSTALLER}`)).toContain('"version":"1.2.3","build":30005');
  });

  it("makes no installer without a command to sign it", () => {
    for (const config of ["", "{}"]) {
      const bundle = half("sign", "--windows-bundle", { KOE_WINDOWS_SIGN_CONFIG: config });
      expect(bundle.status).toBe(1);
      expect(bundle.output).toContain("no signCommand");
    }
  });
});

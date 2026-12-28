/*
 * The updater's signature of the packages, checked with disposable keys made here: scripts/verify-signature.ts, and
 * scripts/package.sh, which leaves no package signed with a key its app does not trust.
 */
import { spawnSync } from "node:child_process";
import { createHash, generateKeyPairSync, randomBytes, sign, type KeyObject } from "node:crypto";
import { cpSync, mkdirSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { DESKTOP_ROOT } from "../check-plugins.ts";
import { signatureProblem } from "../verify-signature.ts";

interface Key {
  readonly id: Buffer;
  readonly secret: KeyObject;
  /** As `plugins.updater.pubkey` has it. */
  readonly pubkey: string;
}

const base64 = (text: string): string => Buffer.from(text).toString("base64");

function newKey(id: Buffer = randomBytes(8)): Key {
  const { publicKey, privateKey } = generateKeyPairSync("ed25519");
  const raw = publicKey.export({ format: "der", type: "spki" }).subarray(-32);
  const line = Buffer.concat([Buffer.from("Ed"), id, raw]).toString("base64");
  return { id, secret: privateKey, pubkey: base64(`untrusted comment: minisign public key\n${line}\n`) };
}

/** What Tauri writes in the .sig of a file with this content. */
function signed(key: Key, content: string, comment = "timestamp:1\tfile:x\tversion:1.2.3"): string {
  const signature = sign(null, createHash("blake2b512").update(content).digest(), key.secret);
  const global = sign(null, Buffer.concat([signature, Buffer.from(comment)]), key.secret);
  const line = Buffer.concat([Buffer.from("ED"), key.id, signature]).toString("base64");
  return base64(`untrusted comment: signature\n${line}\ntrusted comment: ${comment}\n${global.toString("base64")}\n`);
}

let root = "";
beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "koe-signature-"));
});
afterEach(() => {
  rmSync(root, { recursive: true, force: true });
});

describe("the signature of a package", () => {
  it("is good only with the key's private half, for that package and its comment", () => {
    const key = newKey();
    const file = join(root, "package");
    writeFileSync(file, "content");
    expect(signatureProblem(file, key.pubkey)).toContain("no .sig");
    writeFileSync(`${file}.sig`, signed(key, "content"));
    expect(signatureProblem(file, key.pubkey)).toBeNull();
    expect(signatureProblem(file, newKey().pubkey)).toContain("another key");
    expect(signatureProblem(file, newKey(key.id).pubkey)).toContain("not this package's");
    expect(signatureProblem(file, "")).toContain("not a minisign key");

    writeFileSync(file, "changed");
    expect(signatureProblem(file, key.pubkey)).toContain("not this package's");
    writeFileSync(file, "content");
    const text = Buffer.from(signed(key, "content"), "base64").toString().replace("version:1.2.3", "version:9.9.9");
    writeFileSync(`${file}.sig`, base64(text));
    expect(signatureProblem(file, key.pubkey)).toContain("comment");
    writeFileSync(`${file}.sig`, "nonsense");
    expect(signatureProblem(file, key.pubkey)).toContain("not a signature");
  });
});

describe.skipIf(process.platform === "win32")("package.sh with a signing key", () => {
  /** Runs the build with stand-ins for its tools: Tauri leaves packages signed by `signer`. */
  function build(trusted: Key, signer: Key, env: Record<string, string> = {}): { output: string; status: number | null; left: string[] } {
    const desktop = join(root, "desktop");
    writeFileSync(join(root, "release.json"), JSON.stringify({ build: 30005 }));
    const files: Record<string, string> = {
      "src-tauri/tauri.conf.json": JSON.stringify({ plugins: { updater: { pubkey: trusted.pubkey } } }),
      "packages/distribution/linux/copyright": "licenses",
      "tree/usr/share/doc/koecode/copyright": "licenses",
      "engine": `#!/bin/sh\necho '{"version":"1.2.3","build":30005,"os":"linux","arch":"amd64"}'\n`,
      "scripts/build-engine.sh": `#!/bin/sh\nmkdir -p src-tauri/binaries\ncp engine "src-tauri/binaries/koecode-$1"\n`,
      "bin/npm": "#!/bin/sh\n",
      "bin/npx": `#!/bin/sh\nmkdir -p "$CARGO_TARGET_DIR/release"\ncp -R '${desktop}/bundle' "$CARGO_TARGET_DIR/release/"\n`,
      "bin/dpkg-deb": `#!/bin/sh\ncp -R '${desktop}/tree' "$3"\n`,
    };
    const appImage = `#!/bin/sh\ncp -R '${desktop}/tree' squashfs-root\n`;
    for (const [name, content] of [
      ["deb/koecode_1.2.3_amd64.deb", "deb"],
      ["appimage/koecode_1.2.3_amd64.AppImage", appImage],
    ] as const) {
      files[`bundle/${name}`] = content;
      files[`bundle/${name}.sig`] = signed(signer, content);
    }
    for (const [name, content] of Object.entries(files)) {
      mkdirSync(join(desktop, name, ".."), { recursive: true });
      writeFileSync(join(desktop, name), content, { mode: 0o755 });
    }
    mkdirSync(join(desktop, "tree/usr/bin"), { recursive: true });
    cpSync(join(desktop, "engine"), join(desktop, "tree/usr/bin/koecode"));
    for (const script of ["package.sh", "verify-signature.ts"]) cpSync(join(DESKTOP_ROOT, "scripts", script), join(desktop, "scripts", script));
    mkdirSync(join(desktop, "out/packages"), { recursive: true });
    const run = spawnSync("bash", [join(desktop, "scripts/package.sh"), "--inside", "amd64", "1.2.3", "1.2.3"], {
      encoding: "utf8",
      env: {
        PATH: `${join(desktop, "bin")}:${process.env["PATH"] ?? ""}`,
        KOE_PACKAGE_OUT: join(desktop, "out/packages"),
        TAURI_SIGNING_PRIVATE_KEY: "stand-in",
        ...env,
      },
    });
    const left = readdirSync(join(desktop, "out/packages")).sort();
    return { output: run.stdout + run.stderr, status: run.status, left };
  }

  const packages = ["koecode_1.2.3_amd64.AppImage", "koecode_1.2.3_amd64.AppImage.sig", "koecode_1.2.3_amd64.deb", "koecode_1.2.3_amd64.deb.sig"];

  it("leaves the packages its app will accept", () => {
    const key = newKey();
    const run = build(key, key);
    expect({ ...run, output: run.status === 0 ? "" : run.output }).toEqual({ output: "", status: 0, left: packages });
  });

  it("fails and leaves none when the private key is not the one of tauri.conf.json", () => {
    const run = build(newKey(), newKey());
    expect(run.output).toContain("signed with another key");
    expect(run).toMatchObject({ status: 1, left: [] });
  });

  it("a test build is checked with its own public key", () => {
    const test = newKey();
    expect(build(newKey(), test, { KOE_UPDATER_TEST_PUBKEY: test.pubkey }).left).toEqual(packages);
  });
});

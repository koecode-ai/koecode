import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { main, ManifestError, writeManifest } from "../write-manifest.ts";

let root: string;
beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "koe-write-manifest-"));
});
afterEach(() => {
  rmSync(root, { recursive: true, force: true });
  vi.restoreAllMocks();
});

/** The text of a .sig as Tauri's signer writes it: the base64 of a minisign signature. */
function sig(file: string, version: string | null, key = "RUQMNTqhPf5k"): string {
  const trusted = `timestamp:1794871730\tfile:${file}${version === null ? "" : `\tversion:${version}`}`;
  const minisign = `untrusted comment: signature from tauri secret key\n${key}pvwu0HDEakNxj2W6tKm7+l1wou4UpGwl==\ntrusted comment: ${trusted}\n5mFnk/NyS4BcD9Z28nYR9KjYtk==\n`;
  return Buffer.from(minisign).toString("base64");
}

/** Packages of `version` for `arch` (scripts/package.sh's folder), signed unless said otherwise. */
function packages(arch: "amd64" | "arm64", version: string, options: { unsigned?: string[]; sigs?: Record<string, string> } = {}): string {
  const dir = join(root, "packages", arch);
  mkdirSync(dir, { recursive: true });
  const appimageArch = arch === "amd64" ? "x86_64" : "aarch64";
  for (const name of [`koecode_${version}_${arch}.deb`, `koecode_${version}_${appimageArch}.AppImage`]) {
    writeFileSync(join(dir, name), `package ${name}`);
    if (options.unsigned?.includes(name)) continue;
    writeFileSync(join(dir, `${name}.sig`), options.sigs?.[name] ?? sig(name, version));
  }
  return dir;
}

describe("write-manifest", () => {
  it("requires the signed build even when the file name uses a dash", () => {
    const name = "KoeCode_3.0.0-30005_x64-setup.exe";
    const options = { dirs: [root], baseUrl: "https://get.example.org/", version: "3.0.0+30005" };
    writeFileSync(join(root, name), "installer");
    for (const version of [null, "3.0.0", "3.0.0+30004"]) {
      writeFileSync(join(root, name + ".sig"), sig(name, version));
      expect(() => writeManifest(options)).toThrow(/signs version/);
    }
    writeFileSync(join(root, name + ".sig"), sig(name, options.version));
    expect(writeManifest(options).version).toBe(options.version);
  });

  it("uses the NSIS installer name and the Windows updater target", () => {
    const name = "KoeCode_3.0.1_x64-setup.exe";
    writeFileSync(join(root, name), "installer");
    writeFileSync(join(root, name + ".sig"), sig(name, "3.0.1"));
    const baseUrl = "https://get.example.org/desktop/windows/";
    expect(writeManifest({ dirs: [root], baseUrl }).platforms["windows-x86_64"]?.url).toBe(baseUrl + name);
  });

  it("writes version, date and one entry per package and architecture, with its URL and its signature", () => {
    const amd64 = packages("amd64", "1.4.0");
    const arm64 = packages("arm64", "1.4.0");
    const manifest = writeManifest({ dirs: [amd64, arm64], baseUrl: "https://get.example.org/desktop/1.4.0", pubDate: "2026-11-17T10:00:00Z" });
    expect(manifest.version).toBe("1.4.0");
    expect(manifest.pub_date).toBe("2026-11-17T10:00:00Z");
    expect(Object.keys(manifest.platforms)).toEqual(["linux-aarch64-appimage", "linux-aarch64-deb", "linux-x86_64-appimage", "linux-x86_64-deb"]);
    expect(manifest.platforms["linux-x86_64-deb"]).toEqual({
      url: "https://get.example.org/desktop/1.4.0/koecode_1.4.0_amd64.deb",
      signature: readFileSync(join(amd64, "koecode_1.4.0_amd64.deb.sig"), "utf8"),
    });
    expect(manifest.platforms["linux-aarch64-appimage"]?.url).toBe("https://get.example.org/desktop/1.4.0/koecode_1.4.0_aarch64.AppImage");
    expect("notes" in manifest).toBe(false);
  });

  it("writes only the architectures that were built, and the notes when given", () => {
    const arm64 = packages("arm64", "0.2.0-beta.1");
    const manifest = writeManifest({ dirs: [arm64], baseUrl: "http://127.0.0.1:8099/", notes: "Fixes" }, new Date("2026-11-17T10:00:00.123Z"));
    expect(manifest).toEqual({
      version: "0.2.0-beta.1",
      notes: "Fixes",
      pub_date: "2026-11-17T10:00:00Z",
      platforms: {
        "linux-aarch64-appimage": { url: "http://127.0.0.1:8099/koecode_0.2.0-beta.1_aarch64.AppImage", signature: sig("koecode_0.2.0-beta.1_aarch64.AppImage", "0.2.0-beta.1") },
        "linux-aarch64-deb": { url: "http://127.0.0.1:8099/koecode_0.2.0-beta.1_arm64.deb", signature: sig("koecode_0.2.0-beta.1_arm64.deb", "0.2.0-beta.1") },
      },
    });
  });

  it("takes the signature of a signer that does not record the version", () => {
    const arm64 = packages("arm64", "1.0.0", { sigs: { "koecode_1.0.0_arm64.deb": sig("koecode_1.0.0_arm64.deb", null) } });
    expect(writeManifest({ dirs: [arm64], baseUrl: "https://x.example" }).platforms["linux-aarch64-deb"]?.signature).toBe(sig("koecode_1.0.0_arm64.deb", null));
  });

  it("picks the version asked for among several, and asks when it is not said", () => {
    const dir = packages("arm64", "1.0.0");
    packages("arm64", "1.1.0");
    expect(() => writeManifest({ dirs: [dir], baseUrl: "https://x.example" })).toThrow(/several versions \(1\.0\.0, 1\.1\.0\)/);
    expect(writeManifest({ dirs: [dir], baseUrl: "https://x.example", version: "1.1.0" }).version).toBe("1.1.0");
    expect(() => writeManifest({ dirs: [dir], baseUrl: "https://x.example", version: "2.0.0" })).toThrow(/no package of version 2\.0\.0/);
  });

  it("fails naming the file: a package without its .sig, a .sig that is not a signature or signs something else", () => {
    const unsigned = packages("arm64", "1.0.0", { unsigned: ["koecode_1.0.0_aarch64.AppImage"] });
    expect(() => writeManifest({ dirs: [unsigned], baseUrl: "https://x.example" })).toThrow(/koecode_1\.0\.0_aarch64\.AppImage\.sig: missing/);
    rmSync(join(root, "packages"), { recursive: true });

    const garbage = packages("arm64", "1.0.0", { sigs: { "koecode_1.0.0_arm64.deb": "not base64 !" } });
    expect(() => writeManifest({ dirs: [garbage], baseUrl: "https://x.example" })).toThrow(/koecode_1\.0\.0_arm64\.deb\.sig: not a signature/);
    rmSync(join(root, "packages"), { recursive: true });

    const otherFile = packages("arm64", "1.0.0", { sigs: { "koecode_1.0.0_arm64.deb": sig("koecode_1.0.0_aarch64.AppImage", "1.0.0") } });
    expect(() => writeManifest({ dirs: [otherFile], baseUrl: "https://x.example" })).toThrow(/signs koecode_1\.0\.0_aarch64\.AppImage, not koecode_1\.0\.0_arm64\.deb/);
    rmSync(join(root, "packages"), { recursive: true });

    const otherVersion = packages("arm64", "1.0.0", { sigs: { "koecode_1.0.0_arm64.deb": sig("koecode_1.0.0_arm64.deb", "0.9.0") } });
    expect(() => writeManifest({ dirs: [otherVersion], baseUrl: "https://x.example" })).toThrow(/signs version 0\.9\.0, not 1\.0\.0/);
  });

  it("fails when two packages are the same entry, or there is none", () => {
    const one = packages("arm64", "1.0.0");
    const copy = join(root, "copy");
    mkdirSync(copy);
    writeFileSync(join(copy, "koecode_1.0.0_arm64.deb"), "x");
    writeFileSync(join(copy, "koecode_1.0.0_arm64.deb.sig"), sig("koecode_1.0.0_arm64.deb", "1.0.0"));
    expect(() => writeManifest({ dirs: [one, copy], baseUrl: "https://x.example" })).toThrow(/are both linux-aarch64-deb/);
    const empty = join(root, "empty");
    mkdirSync(empty);
    expect(() => writeManifest({ dirs: [empty], baseUrl: "https://x.example" })).toThrow(ManifestError);
    expect(() => writeManifest({ dirs: [join(root, "nowhere")], baseUrl: "https://x.example" })).toThrow(/not a folder/);
  });

  it("takes https, and http only for this machine's test server", () => {
    const dir = packages("amd64", "1.0.0");
    for (const url of ["http://127.0.0.1:8099", "http://localhost/x", "http://[::1]:8000/"]) {
      expect(() => writeManifest({ dirs: [dir], baseUrl: url })).not.toThrow();
    }
    for (const url of ["http://get.example.org/desktop", "ftp://x.example/", "not a url"]) {
      expect(() => writeManifest({ dirs: [dir], baseUrl: url })).toThrow(/--base-url/);
    }
    expect(() => writeManifest({ dirs: [dir], baseUrl: "https://x.example", pubDate: "yesterday" })).toThrow(/--pub-date/);
  });

  it("as a script: writes --out or stdout, exit 1 for the packages and 2 for the arguments", () => {
    const dir = packages("arm64", "1.0.0");
    vi.spyOn(console, "error").mockImplementation(() => {});
    const out = join(root, "latest.json");
    expect(main(["--base-url", "http://127.0.0.1:8099", "--out", out, dir])).toBe(0);
    expect(JSON.parse(readFileSync(out, "utf8")).platforms["linux-aarch64-deb"].url).toBe("http://127.0.0.1:8099/koecode_1.0.0_arm64.deb");
    let printed = "";
    expect(main(["--base-url", "https://x.example", dir], (text) => (printed += text))).toBe(0);
    expect(JSON.parse(printed).version).toBe("1.0.0");
    expect(main(["--base-url", "https://x.example", "--version", "3.0.0", dir], () => {})).toBe(1);
    expect(main([dir])).toBe(2);
    expect(main(["--base-url", "https://x.example"])).toBe(2);
    expect(main(["--base-url", "https://x.example", "--bogus", dir])).toBe(2);
  });
});

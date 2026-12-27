import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  COPYRIGHT_FILE,
  type CargoMetadata,
  copyrightText,
  expressionIds,
  generate,
  goPackages,
  identify,
  LIST_FILE,
  LicenseError,
  type LicenseList,
  main,
  npmPackages,
  readAttributions,
  readStandardTexts,
  rustPackages,
  type Sources,
  staleness,
} from "../licenses.ts";

const standard = readStandardTexts();
const MIT_TEXT = (holder: string) => standard.get("MIT")!.replace("<year> <copyright holders>", `2024 ${holder}`);
const BSD3_TEXT = standard.get("BSD-3-Clause")!.replace("<year> <owner>", "2009 The Go Authors");
const APACHE_NOTICE = "Copyright 2020 Notice Person\n\nLicensed under the Apache License, Version 2.0 (the \"License\");\nyou may not use this file except in compliance with the License.\n";

let root: string;
beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "koe-licenses-"));
});
afterEach(() => {
  rmSync(root, { recursive: true, force: true });
  vi.restoreAllMocks();
});

/** A folder with these files, under the test's root. */
function folder(path: string, files: Record<string, string> = {}): string {
  const dir = join(root, path);
  mkdirSync(dir, { recursive: true });
  for (const [name, text] of Object.entries(files)) writeFileSync(join(dir, name), text);
  return dir;
}

interface Crate {
  name: string;
  version: string;
  license: string | null;
  files?: Record<string, string>;
  kind?: "build" | "dev";
  authors?: string[];
}

/** cargo metadata of an app crate with these registry crates as its direct dependencies. */
function metadata(crates: Crate[]): CargoMetadata {
  const app = { id: "app", name: "koecode-desktop", version: "0.0.0", license: "GPL-3.0-or-later", license_file: null, authors: [], source: null, manifest_path: join(root, "src-tauri/Cargo.toml") };
  const own = { id: "own", name: "koe-own", version: "0.0.0", license: "GPL-3.0-or-later", license_file: null, authors: [], source: null, manifest_path: join(root, "crates/own/Cargo.toml") };
  const packages = crates.map((c) => {
    const dir = folder(`registry/${c.name}-${c.version}`, c.files ?? {});
    return { id: `${c.name}@${c.version}`, name: c.name, version: c.version, license: c.license, license_file: null, authors: c.authors ?? [], source: "registry+https://github.com/rust-lang/crates.io-index", manifest_path: join(dir, "Cargo.toml") };
  });
  return {
    packages: [app, own, ...packages],
    resolve: {
      nodes: [
        { id: "app", deps: [{ pkg: "own", dep_kinds: [{ kind: null }] }, ...crates.map((c) => ({ pkg: `${c.name}@${c.version}`, dep_kinds: [{ kind: c.kind ?? null }] }))] },
        { id: "own", deps: [] },
        ...packages.map((p) => ({ id: p.id, deps: [] })),
      ],
    },
  };
}

/** The workspace's lockfile: app → @koe/own (a workspace package) → dep-a; app → left-pad; vitest only for development. */
function npmTree(extra: Record<string, object> = {}): Sources["npm"] {
  const desktop = folder("desktop");
  const pkg = (name: string, files: Record<string, string>) => folder(`desktop/node_modules/${name}`, files);
  pkg("left-pad", { "package.json": JSON.stringify({ name: "left-pad", author: "Pad Author <pad@example.com>" }) });
  pkg("dep-a", { "package.json": JSON.stringify({ name: "dep-a", repository: "git+https://github.com/example/dep-a.git" }), LICENSE: MIT_TEXT("Dep A Authors") });
  pkg("vitest", { "package.json": "{}" });
  const lock = {
    packages: {
      "": { name: "koecode-desktop" },
      app: { dependencies: { "@koe/own": "*", "left-pad": "1.3.0" }, devDependencies: { vitest: "5.1.0" } },
      "node_modules/@koe/own": { link: true, resolved: "packages/own" },
      "packages/own": { dependencies: { "dep-a": "^1" }, devDependencies: { vitest: "5.1.0" } },
      "node_modules/left-pad": { version: "1.3.0", license: "WTFPL OR MIT" },
      "node_modules/dep-a": { version: "1.0.0", license: "MIT" },
      "node_modules/vitest": { version: "5.1.0", license: "MIT", dev: true },
      ...extra,
    },
  };
  return npmPackages(lock, desktop);
}

function sources(overrides: Partial<Sources> = {}): Sources {
  const rust = rustPackages(
    metadata([
      { name: "foo", version: "1.0.0", license: "MIT OR Apache-2.0", files: { "LICENSE-MIT": MIT_TEXT("Foo Person"), "Cargo.toml": "" } },
      { name: "bar", version: "2.0.0", license: "MIT/Apache-2.0", authors: ["Bar Author <bar@example.com>"] },
      { name: "apache-notice", version: "0.1.0", license: "Apache-2.0", files: { LICENSE: APACHE_NOTICE } },
      { name: "apache-full", version: "0.2.0", license: "Apache-2.0", files: { "LICENSE-APACHE": `${standard.get("Apache-2.0")!}\n\n   Copyright 2021 Full Person\n` } },
      { name: "cpal", version: "0.18.2", license: "Apache-2.0" },
      { name: "build-only", version: "1.0.0", license: "MIT", kind: "build" },
    ]),
  );
  const npm = npmTree({ "node_modules/left-pad": { version: "1.3.0", license: "MIT" } });
  const go = goPackages([
    { path: "golang.org/x/sys", version: "v0.50.0", dir: folder("gomod/sys", { LICENSE: BSD3_TEXT, PATENTS: "Additional IP Rights Grant (Patents)\n" }) },
  ]);
  const attributions = new Map([
    [
      "crates/koe-voice/third-party.json",
      JSON.stringify(
        {
          format: "koe-third-party/1",
          components: [
            { name: "Parakeet", version: "v3", kind: "model", license: "CC-BY-4.0", attribution: "Parakeet, by NVIDIA, CC BY 4.0.", source: "model card", url: "https://example.com/parakeet", delivery: "downloaded" },
            { name: "cpal", version: "0.18.2", kind: "library", license: "Apache-2.0", attribution: "CPAL, by the RustAudio contributors.", source: "LICENSE", url: "https://example.com/cpal", delivery: "bundled", crate: "cpal" },
            { name: "objc2", version: "0.6.5", kind: "library", license: "MIT", attribution: "objc2.", source: "LICENSE", url: "https://example.com/objc2", delivery: "bundled", crate: "objc2", target: "macos" },
            { name: "left-pad", version: "1.3.0", kind: "library", license: "MIT", attribution: "left-pad, by its authors.", source: "LICENSE", url: "https://example.com/left-pad", delivery: "bundled", npm: "left-pad" },
          ],
        },
        null,
        2,
      ),
    ],
  ]);
  return {
    rust,
    npm,
    go,
    engineDir: folder("daemon", { LICENSE: standard.get("GPL-3.0")! }),
    goStd: { version: "go1.26.11", dir: folder("goroot", { LICENSE: BSD3_TEXT }) },
    attributions,
    standard,
    ...overrides,
  };
}

const entry = (list: LicenseList, name: string) => {
  const found = list.entries.find((e) => e.name === name);
  if (found === undefined) throw new Error(`no entry ${name}`);
  return found;
};
const titles = (list: LicenseList, name: string) => entry(list, name).texts.map((key) => list.texts[key]!.title);

describe("the license list", () => {
  it("has the engine first, then the crates, npm packages, Go modules and attributions, each with its texts", () => {
    const list = generate(sources());
    expect(list.entries[0]).toMatchObject({ name: "KoeCode engine (koecode)", license: "GPL-3.0-or-later", copyright: "© 2026 Think Big Labs", origin: "engine", source: "engine/LICENSE" });
    expect(titles(list, "KoeCode engine (koecode)")).toEqual(["GPL-3.0"]);
    const names = list.entries.map((e) => e.name);
    // The workspace's own crates and packages, build-only crates and development packages are not there.
    expect(names).not.toContain("koe-own");
    expect(names).not.toContain("@koe/own");
    expect(names).not.toContain("build-only");
    expect(names).not.toContain("vitest");
    expect(names).toEqual(expect.arrayContaining(["foo", "bar", "left-pad", "dep-a", "golang.org/x/sys", "Go standard library", "Parakeet"]));
    for (const e of list.entries) for (const key of e.texts) expect(list.texts[key]?.text).toBeTruthy();
  });

  it("gives a dual license the texts of both: the package's own file and the standard text of the other", () => {
    const list = generate(sources());
    expect(entry(list, "foo")).toMatchObject({ license: "MIT OR Apache-2.0", copyright: "Copyright (c) 2024 Foo Person", origin: "rust", source: "Cargo.lock" });
    expect(titles(list, "foo")).toEqual(["MIT", "Apache-2.0"]);
    expect(list.texts[entry(list, "foo").texts[0]!]!.text).toContain("Foo Person");
    // Without files: the standard texts, and its authors as the copyright. The old Cargo style is shown as is.
    expect(entry(list, "bar")).toMatchObject({ license: "MIT/Apache-2.0", copyright: "Bar Author" });
    expect(titles(list, "bar")).toEqual(["MIT", "Apache-2.0"]);
  });

  it("writes each text once, and an Apache License with the standard terms as the standard text", () => {
    const list = generate(sources());
    const apache = Object.values(list.texts).filter((t) => t.text === standard.get("Apache-2.0"));
    expect(apache).toHaveLength(1);
    expect(entry(list, "apache-full")).toMatchObject({ copyright: "Copyright 2021 Full Person" });
    expect(titles(list, "apache-full")).toEqual(["Apache-2.0"]);
    // A notice that only names the license does not hold it: the full text goes with it.
    expect(titles(list, "apache-notice")).toEqual(["LICENSE", "Apache-2.0"]);
    expect(entry(list, "apache-notice").copyright).toBe("Copyright 2020 Notice Person");
  });

  it("reads npm packages' licenses from the lockfile and their texts and authors from node_modules", () => {
    const list = generate(sources());
    expect(entry(list, "dep-a")).toMatchObject({ license: "MIT", copyright: "Copyright (c) 2024 Dep A Authors", origin: "npm", source: "package-lock.json", url: "https://github.com/example/dep-a" });
    expect(entry(list, "left-pad")).toMatchObject({ copyright: "Pad Author", url: "https://www.npmjs.com/package/left-pad" });
  });

  it("identifies a Go module's license from its files, and lists Go's standard library", () => {
    const list = generate(sources());
    expect(entry(list, "golang.org/x/sys")).toMatchObject({ version: "v0.50.0", license: "BSD-3-Clause", copyright: "Copyright (c) 2009 The Go Authors.", origin: "go" });
    expect(titles(list, "golang.org/x/sys")).toEqual(["BSD-3-Clause", "PATENTS"]);
    expect(entry(list, "Go standard library")).toMatchObject({ version: "go1.26.11", license: "BSD-3-Clause", source: "engine/go.mod" });
  });

  it("adds the attribution files' components, a crate's or npm package's attribution to it, and leaves other systems' out", () => {
    const list = generate(sources());
    expect(entry(list, "Parakeet")).toMatchObject({ license: "CC-BY-4.0", attribution: "Parakeet, by NVIDIA, CC BY 4.0.", origin: "attribution", source: "crates/koe-voice/third-party.json", delivery: "downloaded" });
    expect(titles(list, "Parakeet")).toEqual(["CC-BY-4.0"]);
    expect(list.entries.filter((e) => e.name === "cpal")).toHaveLength(1);
    expect(entry(list, "cpal")).toMatchObject({ origin: "rust", attribution: "CPAL, by the RustAudio contributors." });
    expect(list.entries.filter((e) => e.name === "left-pad")).toHaveLength(1);
    expect(entry(list, "left-pad")).toMatchObject({ origin: "npm", attribution: "left-pad, by its authors." });
    expect(list.entries.map((e) => e.name)).not.toContain("objc2");
  });

  it("reads a Go module's copyright from its source files' headers when its license files have none", () => {
    const plainMit = standard.get("MIT")!.replace(/^.*<copyright holders>.*\n/m, "");
    const go = goPackages([
      {
        path: "example.com/wg",
        version: "v0.1.0",
        dir: folder("gomod/wg", {
          LICENSE: plainMit,
          "a_test.go": "// Copyright 1999 Test Person\npackage wg\n",
          "main.go": "/* SPDX-License-Identifier: MIT\n *\n * Copyright (C) 2017-2023 WireGuard LLC. All Rights Reserved.\n */\n\npackage main\n// Copyright 2001 Not The Header\n",
        }),
      },
      { path: "example.com/deep", version: "v0.2.0", dir: folder("gomod/deep", { LICENSE: standard.get("Apache-2.0")! }) },
    ]);
    folder("gomod/deep/testdata", { "x.go": "// Copyright 1998 Test Data\npackage x\n" });
    folder("gomod/deep/pkg/inner", { "inner.go": "/*\nCopyright 2020 The Deep Authors.\n\nLicensed under the Apache License.\n*/\n\npackage inner\n" });
    const list = generate(sources({ go }));
    expect(entry(list, "example.com/wg")).toMatchObject({ license: "MIT", copyright: "Copyright (C) 2017-2023 WireGuard LLC. All Rights Reserved." });
    expect(entry(list, "example.com/deep")).toMatchObject({ license: "Apache-2.0", copyright: "Copyright 2020 The Deep Authors." });
  });
});

describe("the repository's own Go modules", () => {
  it("leaves out a Go module in a folder of the repository with no licence file, and keeps the others", () => {
    const repo = folder("repo", { LICENSE: standard.get("GPL-3.0")! });
    const go = goPackages(
      [
        { path: "koecode.ai/guide", version: "v0.0.0", dir: folder("repo/assets/guide", { "README.md": "The guide.\n", "guide.go": "package guide\n" }) },
        { path: "koecode.ai/signed", version: "v0.0.0", dir: folder("repo/assets/signed", { LICENSE: MIT_TEXT("Think Big Labs") }) },
        { path: "example.com/outside", version: "v1.0.0", dir: folder("gomod/outside", { LICENSE: MIT_TEXT("Outside Person") }) },
      ],
      repo,
    );
    expect(go.map((p) => p.name)).toEqual(["koecode.ai/signed", "example.com/outside"]);
    const list = generate(sources({ go }));
    expect(list.entries.map((e) => e.name)).not.toContain("koecode.ai/guide");
    expect(entry(list, "koecode.ai/signed")).toMatchObject({ license: "MIT", origin: "go" });
  });

  it("still fails on a Go module outside the repository with no licence file", () => {
    const repo = folder("repo", { LICENSE: standard.get("GPL-3.0")! });
    const go = goPackages([{ path: "example.com/bare", version: "v1.0.0", dir: folder("gomod/bare", { "bare.go": "package bare\n" }) }], repo);
    expect(() => generate(sources({ go }))).toThrow("Go module example.com/bare v1.0.0 (engine/go.sum): license not identified (no license file)");
  });
});

describe("licenses it does not know", () => {
  it("fails naming the crate whose license has no known text", () => {
    const rust = rustPackages(metadata([{ name: "weird", version: "0.1.0", license: "MIT OR Foo-1.0" }]));
    expect(() => generate(sources({ rust }))).toThrow(new LicenseError('crate weird 0.1.0 (Cargo.lock): license "MIT OR Foo-1.0" is not identified ("Foo-1.0" has no text in scripts/licenses/texts/)'));
  });

  it("fails naming the npm package without a license", () => {
    const npm = npmTree({ "node_modules/left-pad": { version: "1.3.0" } });
    expect(() => generate(sources({ npm }))).toThrow('npm package left-pad 1.3.0 (package-lock.json): license not identified (no license file)');
  });

  it("fails naming the Go module whose license file it cannot identify", () => {
    const go = goPackages([{ path: "example.com/odd", version: "v1.0.0", dir: folder("gomod/odd", { LICENSE: "You may do some things with this.\n" }) }]);
    expect(() => generate(sources({ go }))).toThrow("Go module example.com/odd v1.0.0 (engine/go.sum): license not identified (LICENSE)");
  });

  it("knows the identifiers of an expression, its exceptions and the old Cargo style", () => {
    expect(expressionIds("(Apache-2.0 WITH LLVM-exception) OR MIT")).toEqual({ ids: ["Apache-2.0", "MIT"], exceptions: ["LLVM-exception"] });
    expect(expressionIds("MIT/Apache-2.0")).toEqual({ ids: ["MIT", "Apache-2.0"], exceptions: [] });
    expect(identify(standard.get("Unicode-3.0")!)).toEqual(["Unicode-3.0"]);
    expect(identify(APACHE_NOTICE)).toEqual([]);
    for (const id of ["MIT", "Apache-2.0", "BSD-3-Clause", "ISC", "Zlib", "MPL-2.0", "GPL-3.0", "CC-BY-4.0", "Unlicense", "0BSD"]) {
      expect(identify(standard.get(id)!)).toContain(id);
    }
  });
});

describe("attribution files", () => {
  const file = "packages/voice/third-party.json";
  const component = (fields: Record<string, string>) =>
    `{\n  "format": "koe-third-party/1",\n  "components": [\n    {\n      "name": "A model",\n      "version": "1",\n      "kind": "model",\n      "license": "${fields.license ?? "CC-BY-4.0"}",\n      "attribution": "By someone.",\n      "source": "card",\n      "url": "https://example.com",\n${fields.extra ?? ""}      "delivery": "bundled"\n    }\n  ]\n}\n`;

  it("reads a well-formed file", () => {
    expect(readAttributions(file, component({}), standard)).toEqual([expect.objectContaining({ name: "A model", line: 4, license: "CC-BY-4.0" })]);
  });

  it("names the file and line of what is malformed", () => {
    expect(() => readAttributions(file, '{\n  "format": "koe-third-party/1",\n  "components": [\n    { "name": "x", }\n  ]\n}\n', standard)).toThrow(`${file}:4: not valid JSON: a field name was expected`);
    expect(() => readAttributions(file, component({}).replace('      "url": "https://example.com",\n', ""), standard)).toThrow(`${file}:4: the component "A model" has no "url"`);
    expect(() => readAttributions(file, component({ extra: '      "licence": "MIT",\n' }), standard)).toThrow(`${file}:12: unknown field "licence"`);
    expect(() => readAttributions(file, component({ extra: '      "target": "beos",\n' }), standard)).toThrow(`${file}:12: "target" must be one of linux, macos, windows`);
    expect(() => readAttributions(file, component({ license: "CC-BY-NC-4.0" }), standard)).toThrow(`${file}:8: license "CC-BY-NC-4.0" of "A model" is not identified`);
    expect(() => readAttributions(file, '{ "format": "other", "components": [] }', standard)).toThrow(`${file}:1: "format" must be "koe-third-party/1"`);
    expect(() => readAttributions(file, '{\n  "format": "koe-third-party/1",\n  "components": [\n', standard)).toThrow(`${file}:4: not valid JSON: the file ends too soon`);
  });

  it("makes the whole list fail", () => {
    const attributions = new Map([[file, component({ license: "Nope" })]]);
    expect(() => generate(sources({ attributions }))).toThrow(LicenseError);
  });
});

describe("a stale list", () => {
  it("is up to date when both files are the generated ones", () => {
    const list = generate(sources());
    expect(staleness(list, `${JSON.stringify(list, null, 2)}\n`, copyrightText(list))).toBeNull();
  });

  it("says a new dependency of a lockfile is missing, and how to write the list again", () => {
    const before = generate(sources());
    const npm = npmTree({
      app: { dependencies: { "@koe/own": "*", "left-pad": "1.3.0", "new-dep": "2.0.0" } },
      "node_modules/left-pad": { version: "1.3.0", license: "MIT" },
      "node_modules/new-dep": { version: "2.0.0", license: "ISC" },
    });
    folder("desktop/node_modules/new-dep", { "package.json": "{}" });
    const after = generate(sources({ npm }));
    const message = staleness(after, `${JSON.stringify(before, null, 2)}\n`, copyrightText(before));
    expect(message).toContain("the third-party license list is not up to date with the lockfiles and attribution files");
    expect(message).toContain("new: npm package new-dep 2.0.0");
    expect(message).toContain("run `node scripts/licenses.ts`");
  });

  it("says a copyright file that is not the list's", () => {
    const list = generate(sources());
    expect(staleness(list, `${JSON.stringify(list, null, 2)}\n`, "edited by hand\n")).toContain(`${COPYRIGHT_FILE} is not the list's`);
    expect(staleness(list, null, null)).toContain("there is no list");
  });
});

describe("the script", () => {
  it("writes both files, then --check passes, and fails once a lockfile has a new dependency", () => {
    const desktop = folder("tree");
    vi.spyOn(console, "log").mockImplementation(() => {});
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    expect(main([], desktop, () => sources())).toBe(0);
    const list = JSON.parse(readFileSync(join(desktop, LIST_FILE), "utf8")) as LicenseList;
    expect(readFileSync(join(desktop, COPYRIGHT_FILE), "utf8")).toBe(copyrightText(list));
    expect(main(["--check"], desktop, () => sources())).toBe(0);

    const rust = rustPackages(metadata([{ name: "foo", version: "1.0.0", license: "MIT" }, { name: "added", version: "0.1.0", license: "MIT" }]));
    expect(main(["--check"], desktop, () => sources({ rust }))).toBe(1);
    expect(errors.mock.calls.flat().join("\n")).toContain("new: Rust crate added 0.1.0");
  });

  it("fails with the reason when a license is not identified, and with 2 for wrong arguments", () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => {});
    const rust = rustPackages(metadata([{ name: "weird", version: "0.1.0", license: "Foo-1.0" }]));
    expect(main(["--check"], folder("tree"), () => sources({ rust }))).toBe(1);
    expect(errors.mock.calls.flat().join("\n")).toContain("crate weird 0.1.0 (Cargo.lock)");
    expect(main(["--write"], folder("tree"))).toBe(2);
  });
});

describe("the committed list", () => {
  const desktop = join(import.meta.dirname, "..", "..");
  const list = JSON.parse(readFileSync(join(desktop, LIST_FILE), "utf8")) as LicenseList;

  it("is the packages' copyright file, text for text", () => {
    expect(readFileSync(join(desktop, COPYRIGHT_FILE), "utf8")).toBe(copyrightText(list));
  });

  it("has the engine, its Go modules, the app's crates and npm packages and the voice's models, all with texts", () => {
    expect(list.entries[0]).toMatchObject({ origin: "engine", license: "GPL-3.0-or-later" });
    for (const origin of ["rust", "npm", "go", "attribution"]) expect(list.entries.some((e) => e.origin === origin)).toBe(true);
    expect(list.entries.some((e) => e.name === "tauri" && e.origin === "rust")).toBe(true);
    expect(list.entries.some((e) => e.name === "react" && e.origin === "npm")).toBe(true);
    expect(list.entries.some((e) => e.license === "CC-BY-4.0")).toBe(true);
    // The engine's remote access (Tailcat), with license, copyright and texts.
    const remote: Record<string, string> = {
      "github.com/tailscale/tailcat": "BSD-3-Clause",
      "tailscale.com": "BSD-3-Clause",
      "github.com/tailscale/wireguard-go": "MIT",
      "gvisor.dev/gvisor": "Apache-2.0",
    };
    for (const [name, license] of Object.entries(remote)) {
      const found = list.entries.find((e) => e.name === name && e.origin === "go");
      expect(found, name).toBeDefined();
      expect(found!.license).toContain(license);
      expect(found!.copyright, name).not.toBe("");
      expect(found!.texts.map((key) => list.texts[key]!.title).join(" ")).toContain(license);
    }
    for (const e of list.entries) {
      expect(e.license).not.toBe("");
      expect(e.texts.length).toBeGreaterThan(0);
      for (const key of e.texts) expect(list.texts[key]?.text.length).toBeGreaterThan(0);
    }
  });
});

/*
 * The fake engine's folders, over KoeWire: `files.list` and `files.read` with the schema's order, filters, kinds and
 * errors, and a
 * working tree another double gives, read live. Then what Android's double lacks: `files.write`, and the same folders
 * on the window tests' fake host.
 *
 * The demo repository's tree and `git.status` are `FakeGitTest`'s, with the real `FakeGit` as the working tree; here a
 * stand-in working tree plays the repository's part.
 */
import { FakeEngine, FakeHost, FakeRpcError, FramePipe, KoeWireFixtures, storeRig } from "@koe/testing";
import { type FileEntry, RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { TestClient } from "../../testing/test/support";
import { FILES_TEXT_LIMIT, FakeFiles, type FakeWorkingTree, compareNatural, fileBytes, installFiles } from "../src/testing/index";

const S = "5f0c3a52-1b2d-4e3f-8a4b-5c6d7e8f9a0b";
const P = "c56a4180-65aa-42ec-a945-5fd21dec0538";
const ROOT = "/Users/dev/koecode";
const M = RpcMethods;
let sockets = 0;

/** A repository's working tree as a git double would give it: what it changes, the explorer shows. */
class StandInTree implements FakeWorkingTree {
  readonly content = new Map<string, Uint8Array>([
    [`${ROOT}/README.md`, fileBytes("# KoeCode\n")],
    [`${ROOT}/app/src/Main.kt`, fileBytes("fun step6() = 60\n")],
    [`${ROOT}/.gitignore`, fileBytes("build/\n")],
  ]);
  files() {
    return this.content;
  }
  write(path: string, data: Uint8Array) {
    if (!this.content.has(path)) return false;
    this.content.set(path, data);
    return true;
  }
}

/** A PNG of 3 × 2 pixels' header (enough for the kind). */
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 3, 0, 0, 0, 2]);

async function setUp() {
  const tree = new StandInTree();
  const files = new FakeFiles({ working: tree }).seed({
    [`${ROOT}/notas.txt`]: "notas\n",
    [`${ROOT}/LICENSE`]: "GPL-3.0\n",
    [`${ROOT}/assets/logo.png`]: PNG,
    [`${ROOT}/assets/voz.bin`]: new Uint8Array(512).fill(0xff),
  });
  const engine = new FakeEngine({
    sessions: [KoeWireFixtures.session(S, { name: "koecode", fullPath: ROOT, projectId: P })],
    projects: [{ ...KoeWireFixtures.project(P, { name: "KoeCode" }), rootDirectory: ROOT }],
    domains: [files.domain()],
  });
  const pipe = new FramePipe();
  const socket = { kind: "unix", path: `/tmp/koe-files-${++sockets}.sock` } as const;
  pipe.listen(socket, engine);
  const client = new TestClient(pipe, "client-1");
  await client.open(socket);
  await client.hello({});
  return { files, tree, client };
}

const list = (client: TestClient, path: string): Promise<FileEntry[]> => client.ok(M.FilesList, { sessionId: S, path }).then((r) => [...r.entries]);
const read = (client: TestClient, path: string) => client.ok(M.FilesRead, { sessionId: S, path });
const entry = (name: string, isDir: boolean): FileEntry => ({ name, isDir });

async function refusedCode(call: Promise<{ kind: string; error?: unknown }>): Promise<string> {
  const outcome = await call;
  if (outcome.kind !== "error") throw new Error(`not refused: ${outcome.kind}`);
  return (outcome.error as { code: string }).code;
}

describe("FakeFilesTest", () => {
  it("a folder lists folders first in natural order without hidden or skipped entries", async () => {
    const { files, client } = await setUp();
    files.seed(
      Object.fromEntries(["b10.txt", "B2.txt", "a.txt", ".env", "zeta/x", "Alfa/y", "node_modules/left-pad/index.js", ".git/HEAD", "build/out"].map((name) => [`${ROOT}/extra/${name}`, "x"])),
    );
    expect(await list(client, `${ROOT}/extra`)).toEqual([entry("Alfa", true), entry("zeta", true), entry("a.txt", false), entry("B2.txt", false), entry("b10.txt", false)]);
    expect(await list(client, `${ROOT}/nowhere`), "a folder that is not there lists nothing").toEqual([]);
    expect(await list(client, `${ROOT}/extra/a.txt`), "nor does a file").toEqual([]);
  });

  it("the folder is the repository's working tree and its other files", async () => {
    const { tree, client } = await setUp();
    expect(await list(client, `${ROOT}/`), ".gitignore is hidden").toEqual([
      entry("app", true),
      entry("assets", true),
      entry("LICENSE", false),
      entry("notas.txt", false),
      entry("README.md", false),
    ]);
    expect(await list(client, `${ROOT}/assets`)).toEqual([entry("logo.png", false), entry("voz.bin", false)]);

    // What git changes, the explorer shows.
    tree.content.set(`${ROOT}/docs/old.md`, fileBytes("old\n"));
    expect(await list(client, ROOT)).toContainEqual(entry("docs", true));
  });

  it("a read tells text, image, binary, folder and missing apart", async () => {
    const { client } = await setUp();
    const text = await read(client, `${ROOT}/app/src/Main.kt`);
    expect(text.kind).toBe("text");
    expect(text.content).toContain("fun step6() = 60");

    const image = await read(client, `${ROOT}/assets/logo.png`);
    expect(image.kind).toBe("image");
    expect([...image.data!]).toEqual([...PNG]);
    expect(image.bytes).toBe(PNG.length);

    const binary = await read(client, `${ROOT}/assets/voz.bin`);
    expect([binary.kind, binary.bytes]).toEqual(["binary", 512]);

    expect((await read(client, `${ROOT}/app`)).kind).toBe("directory");
    expect((await read(client, `${ROOT}/nada.txt`)).kind).toBe("unreadable");
  });

  it("over the limits is too large", async () => {
    const { files, client } = await setUp();
    const big = new Uint8Array(FILES_TEXT_LIMIT + 1).fill(0x61);
    files.seed({ [`${ROOT}/big.log`]: big, [`${ROOT}/fits.log`]: big.subarray(0, FILES_TEXT_LIMIT) });
    const tooLarge = await read(client, `${ROOT}/big.log`);
    expect([tooLarge.kind, tooLarge.bytes]).toEqual(["too_large", big.length]);
    expect((await read(client, `${ROOT}/fits.log`)).content?.length, "5 MB of text still travels").toBe(FILES_TEXT_LIMIT);
  });

  it("refused calls get the schema's codes", async () => {
    const { client } = await setUp();
    expect(await refusedCode(client.call(M.FilesList, { path: ROOT }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.FilesList, { sessionId: S, projectId: P, path: ROOT }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.FilesList, { sessionId: "nope", path: ROOT }))).toBe("not_found");
    expect(await refusedCode(client.call(M.FilesList, { sessionId: S, path: "/etc" }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.FilesList, { sessionId: S, path: `${ROOT}/../secret` }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.FilesRead, { sessionId: S, path: `${ROOT}-other/x` }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.FilesRead, { sessionId: S, path: "app/src/Main.kt" }))).toBe("invalid_params");
    expect(await refusedCode(client.call(M.FilesRead, { projectId: "nope", path: ROOT }))).toBe("not_found");
  });

  it("the project scope is its root directory", async () => {
    const { client } = await setUp();
    const result = await client.ok(M.FilesList, { projectId: P, path: `${ROOT}/assets` });
    expect(result.entries.map((e) => e.name)).toEqual(["logo.png", "voz.bin"]);
  });

  it("natural order: digits by their value, letters without case, the exact name last", () => {
    const sorted = ["file10", "File2", "file1", "file01", "a", "B", "b"].sort(compareNatural);
    expect(sorted).toEqual(["a", "B", "b", "file01", "file1", "File2", "file10"]);
  });
});

describe("files.write (beyond Android's double)", () => {
  it("replaces a file or creates one in an existing folder, and a read sees it", async () => {
    const { files, client } = await setUp();
    await client.ok(M.FilesWrite, { sessionId: S, path: `${ROOT}/notas.txt`, content: "nuevas notas\n" });
    await client.ok(M.FilesWrite, { sessionId: S, path: `${ROOT}/assets/nueva.txt`, content: "hola" });
    expect((await read(client, `${ROOT}/notas.txt`)).content).toBe("nuevas notas\n");
    expect((await read(client, `${ROOT}/assets/nueva.txt`)).content).toBe("hola");
    expect(files.writes).toEqual([
      { path: `${ROOT}/notas.txt`, content: "nuevas notas\n" },
      { path: `${ROOT}/assets/nueva.txt`, content: "hola" },
    ]);
  });

  it("a file of the working tree is written there", async () => {
    const { tree, client } = await setUp();
    await client.ok(M.FilesWrite, { sessionId: S, path: `${ROOT}/README.md`, content: "# Nuevo\n" });
    expect(new TextDecoder().decode(tree.content.get(`${ROOT}/README.md`))).toBe("# Nuevo\n");
    expect((await read(client, `${ROOT}/README.md`)).content).toBe("# Nuevo\n");
  });

  it("a missing folder is not_found, outside is invalid_params, and a refusal set by the test writes nothing", async () => {
    const { files, client } = await setUp();
    expect(await refusedCode(client.call(M.FilesWrite, { sessionId: S, path: `${ROOT}/no/hay/x.txt`, content: "x" }))).toBe("not_found");
    expect(await refusedCode(client.call(M.FilesWrite, { sessionId: S, path: "/tmp/x.txt", content: "x" }))).toBe("invalid_params");
    files.refuseWrites = new FakeRpcError("conflict", "disk full");
    expect(await refusedCode(client.call(M.FilesWrite, { sessionId: S, path: `${ROOT}/notas.txt`, content: "x" }))).toBe("conflict");
    expect(files.text(`${ROOT}/notas.txt`)).toBe("notas\n");
    expect(files.writes).toEqual([]);
  });
});

describe("the window tests' fake host", () => {
  it("answers files.* scoped by the host's sessions", async () => {
    const host = new FakeHost("engine-1");
    host.sessions = [KoeWireFixtures.session(S, { fullPath: ROOT })];
    const files = installFiles(host, new FakeFiles().seed({ [`${ROOT}/a.txt`]: "a" }));
    const rig = await storeRig(host);
    const listed = await rig.dispatcher.request("engine-1", M.FilesList, { sessionId: S, path: ROOT });
    expect(listed).toEqual({ kind: "done", value: { entries: [entry("a.txt", false)] } });
    const written = await rig.dispatcher.request("engine-1", M.FilesWrite, { sessionId: S, path: `${ROOT}/a.txt`, content: "b" });
    expect(written.kind).toBe("done");
    expect(files.text(`${ROOT}/a.txt`)).toBe("b");
  });
});

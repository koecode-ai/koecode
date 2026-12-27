/*
 * The Files tab's model without its view: what the window tests cannot reach easily. A read that
 * says `directory` expands the folder, an edit typed while a save travels keeps the mark, a failed list or read keeps
 * its result to show, and closing moves to the neighbour as on the Mac. A refresh never reads over a file with
 * changes, not even one edited while its read travelled, and forgets the folders that are collapsed.
 */
import type { ActionResult } from "@koe/state";
import type { FilesListResult, FilesReadResult, FilesWriteResult } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type FilesCalls, FilesModel, childPath, fileName } from "../src/index";

const ROOT = "/w";
const done = <T>(value: T): ActionResult<T> => ({ kind: "done", value });

function calls(o: { reads?: Record<string, FilesReadResult>; write?: () => Promise<ActionResult<FilesWriteResult>>; list?: (path: string) => ActionResult<FilesListResult> } = {}) {
  const listed: string[] = [];
  const written: [string, string][] = [];
  const api: FilesCalls = {
    list: async (path) => {
      listed.push(path);
      return o.list?.(path) ?? done({ entries: [] });
    },
    read: async (path) => (o.reads?.[path] === undefined ? { kind: "not_connected" } : done(o.reads[path])),
    write: (path, content) => {
      written.push([path, content]);
      return o.write?.() ?? Promise.resolve(done({}));
    },
    watch: () => ({ ready: Promise.resolve(false), leave: () => {} }),
    reached: () => {},
    status: async () => ({ kind: "not_connected" }),
    readRange: async () => ({ kind: "not_connected" }),
  };
  return { api, listed, written };
}

describe("FilesModel", () => {
  it("names and paths: a child of the root, and the last component", () => {
    expect(childPath("/", "etc")).toBe("/etc");
    expect(childPath("/w", "a")).toBe("/w/a");
    expect(fileName("/w/a/b.txt")).toBe("b.txt");
    expect(fileName("/w/a/")).toBe("a");
  });

  it("a read that finds a folder expands it in the tree", async () => {
    const c = calls({ reads: { "/w/src": { kind: "directory" } } });
    const model = new FilesModel(ROOT, c.api);
    await model.open("/w/src");
    expect(model.snapshot.open[0]?.view).toEqual({ kind: "directory" });
    expect(model.snapshot.expanded.has("/w/src")).toBe(true);
    expect(c.listed).toEqual(["/w/src"]);
  });

  it("a read that did not happen keeps its result; a list that failed is asked again when expanded", async () => {
    let fail = true;
    const c = calls({ list: () => (fail ? { kind: "not_connected" } : done({ entries: [{ name: "a", isDir: false }] })) });
    const model = new FilesModel(ROOT, c.api);
    await model.open("/w/gone.txt");
    expect(model.snapshot.open[0]?.view).toEqual({ kind: "failed", result: { kind: "not_connected" } });

    await model.toggle("/w/lib");
    expect(model.snapshot.folders.get("/w/lib")).toEqual({ kind: "failed", result: { kind: "not_connected" } });
    await model.toggle("/w/lib");
    fail = false;
    await model.toggle("/w/lib");
    expect(model.snapshot.folders.get("/w/lib")).toEqual({ kind: "loaded", entries: [{ name: "a", isDir: false }] });
  });

  it("an edit typed while the save travels keeps the mark; the saved text is the engine's", async () => {
    let finish!: (result: ActionResult<FilesWriteResult>) => void;
    const c = calls({ reads: { "/w/a.ts": { kind: "text", content: "a", version: "1" } }, write: () => new Promise((resolve) => (finish = resolve)) });
    const model = new FilesModel(ROOT, c.api);
    await model.open("/w/a.ts");
    expect(model.snapshot.open[0]?.view).toEqual({ kind: "text", saved: "a", language: "typescript" });
    model.markModified("/w/a.ts");
    const saving = model.save("/w/a.ts", "ab");
    expect(model.snapshot.open[0]?.saving).toBe(true);
    model.markModified("/w/a.ts");
    finish(done({}));
    expect(await saving).toBe(true);
    const file = model.snapshot.open[0]!;
    expect([file.dirty, file.saving, file.view]).toEqual([true, false, { kind: "text", saved: "ab", language: "typescript" }]);
  });

  it("closing moves to the neighbour; a file without changes closes without asking, one with changes asks", async () => {
    const c = calls({ reads: { "/w/a": { kind: "text", content: "" }, "/w/b": { kind: "text", content: "" }, "/w/c": { kind: "text", content: "" } } });
    const model = new FilesModel(ROOT, c.api);
    for (const path of ["/w/a", "/w/b", "/w/c"]) await model.open(path);
    await model.activate("/w/b");
    model.markModified("/w/b");
    model.requestClose("/w/b");
    expect(model.snapshot.closing).toBe("/w/b");
    model.cancelClose();
    expect(model.snapshot.closing).toBeUndefined();
    model.close("/w/b");
    expect([model.snapshot.open.map((f) => f.path), model.snapshot.active]).toEqual([["/w/a", "/w/c"], "/w/c"]);
    model.requestClose("/w/c");
    expect([model.snapshot.open.map((f) => f.path), model.snapshot.active]).toEqual([["/w/a"], "/w/a"]);
    model.close("/w/a");
    expect(model.snapshot.active).toBeUndefined();
  });

  it("what the editor kept: the text only of an edited file, the place of any", async () => {
    const c = calls({ reads: { "/w/a": { kind: "text", content: "x", version: "1" } } });
    const model = new FilesModel(ROOT, c.api);
    await model.open("/w/a");
    model.keep("/w/a", { draft: "x", viewState: "{}" });
    expect([model.snapshot.open[0]?.draft, model.snapshot.open[0]?.viewState]).toEqual([undefined, "{}"]);
    model.markModified("/w/a");
    model.keep("/w/a", { draft: "xy" });
    expect(model.snapshot.open[0]?.draft).toBe("xy");
  });

  it("a save that fails leaves what was typed and kept while it travelled, else keeps the text it sent", async () => {
    const c = calls({ reads: { "/w/a": { kind: "text", content: "x", version: "1" } } });
    let fail!: () => void;
    const model = new FilesModel(ROOT, { ...c.api, write: () => new Promise((resolve) => (fail = () => resolve({ kind: "not_connected" }))) });
    await model.open("/w/a");
    model.markModified("/w/a");
    const first = model.save("/w/a", "xy");
    fail();
    expect(await first).toBe(false);
    expect(model.snapshot.open[0]?.draft).toBe("xy");

    const second = model.save("/w/a", "xy");
    model.markModified("/w/a");
    model.keep("/w/a", { draft: "xyz" });
    fail();
    expect(await second).toBe(false);
    expect([model.snapshot.open[0]?.dirty, model.snapshot.open[0]?.draft]).toEqual([true, "xyz"]);
  });

  it("the file opened again by the agent loses the error of its last save, not its edits", async () => {
    const c = calls({ reads: { "/w/a": { kind: "text", content: "x", version: "1" } } });
    const model = new FilesModel(ROOT, { ...c.api, write: async () => ({ kind: "not_connected" }) });
    await model.open("/w/a");
    model.markModified("/w/a");
    await model.save("/w/a", "xy");
    await model.open("/w/a");
    expect(model.snapshot.open[0]?.saveError, "going to its tab is not opening it again").toEqual({ kind: "not_connected" });
    await model.open("/w/a", { read: { kind: "text", content: "x", version: "1" } });
    expect([model.snapshot.open[0]?.saveError, model.snapshot.open[0]?.dirty, model.snapshot.open[0]?.draft]).toEqual([undefined, true, "xy"]);
  });

  it("a refresh drops the answer for a file edited while it travelled, keeps a failed read's view, and counts the reloads", async () => {
    const texts: Record<string, string> = { "/w/a": "1", "/w/b": "1" };
    let gate: Promise<void> | undefined;
    let connected = true;
    const api: FilesCalls = {
      list: async () => done({ entries: [] }),
      read: async (path) => {
        await gate;
        return connected ? done({ kind: "text", content: texts[path] ?? "" }) : { kind: "not_connected" };
      },
      write: async () => done({}),
      watch: () => ({ ready: Promise.resolve(false), leave: () => {} }),
      reached: () => {},
      status: async () => ({ kind: "not_connected" }),
      readRange: async () => ({ kind: "not_connected" }),
    };
    const model = new FilesModel(ROOT, api);
    await model.open("/w/a");
    await model.open("/w/b");
    texts["/w/a"] = "2";
    texts["/w/b"] = "2";
    let open!: () => void;
    gate = new Promise((resolve) => (open = resolve));
    const refreshing = model.refresh();
    model.markModified("/w/a");
    open();
    await refreshing;
    const [a, b] = model.snapshot.open;
    expect([a?.view, a?.dirty, a?.reloads]).toEqual([{ kind: "text", saved: "1", language: "plaintext" }, true, 0]);
    expect([b?.view, b?.reloads]).toEqual([{ kind: "text", saved: "2", language: "plaintext" }, 1]);

    gate = undefined;
    connected = false;
    await model.refresh();
    expect(model.snapshot.open[1]?.view, "a read that did not happen leaves what it showed").toEqual({ kind: "text", saved: "2", language: "plaintext" });
  });

  it("start lists the root once; coming back refreshes, listing the expanded folders and forgetting the collapsed ones", async () => {
    const c = calls();
    const model = new FilesModel(ROOT, c.api);
    await model.start();
    await model.toggle("/w/a");
    await model.toggle("/w/b");
    await model.toggle("/w/b");
    expect(c.listed).toEqual(["/w", "/w/a", "/w/b"]);
    await model.start();
    expect(c.listed.slice(3).sort()).toEqual(["/w", "/w/a"]);
    expect([...model.snapshot.folders.keys()].sort()).toEqual(["/w", "/w/a"]);
    await model.toggle("/w/b");
    expect(c.listed.at(-1), "a collapsed folder is listed again when expanded").toBe("/w/b");
  });
});

it("remembers Markdown mode only for the lifetime of the open file", async () => {
  const paths = ["/w/a.MARKDOWN", "/w/b.md", "/w/c.txt"];
  const model = new FilesModel(ROOT, calls({ reads: Object.fromEntries(paths.map(path => [path, { kind: "text", content: "# Hi" }])) }).api);
  for (const path of paths) {
    await model.open(path);
    model.toggleMarkdown(path);
  }
  expect(model.snapshot.open.map(file => !!file.formatted)).toEqual([true, true, false]);
  model.requestClose("/w/b.md");
  await model.open("/w/b.md");
  expect(model.snapshot.open.map(file => !!file.formatted)).toEqual([true, false, false]);
});

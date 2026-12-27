/*
 * The Files tab's previews without the window: the model with the real download (`downloadCopy`) against the
 * fake engine's folders (`FakeFiles.readRange`), and a stand-in for the core's folder of copies that records what is
 * in it. (a) «Cancelar» half way leaves no copy and asks for no more chunks; (b) closing the tab removes the copy;
 * (c) another version half way starts again and never mixes two; (d) a type for «Abrir con…» asks for nothing until
 * the button; (e) the own engine makes no copy; (f) the
 * bar from 1 MB on. Also: the choice by extension, a refresh with and without another version, a failure half way,
 * a file the engine cannot read, and the session's memory forgetting the model (its engine leaves, or the engine no
 * longer lists the session).
 */
import { Emitter, StateValue } from "@koe/koewire-client";
import { type ClientStore, EngineState, type EngineStore, type SessionRef } from "@koe/state";
import { FakeRpcError } from "@koe/testing";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import {
  CHUNK_BYTES,
  type FilesCalls,
  FilesMemory,
  FilesModel,
  type OpenFile,
  type PreviewFile,
  type PreviewFolderApi,
  type PreviewPlace,
  previewOf,
  previewShowsProgress,
} from "../src/index";
import { FakeFiles } from "../src/testing/index";

const S = "5f0c3a52-1b2d-4e3f-8a4b-5c6d7e8f9a0b";
const ROOT = "/w";

/** `n` bytes that are not UTF-8 (so `files.read` says `binary`), different for each `seed`. */
function blob(n: number, seed = 1): Uint8Array {
  const data = new Uint8Array(n);
  for (let i = 0; i < n; i++) data[i] = (i * 31 + seed * 7) & 0xff | 0x80;
  return data;
}

/** The core's folder of copies, in memory: what is in it, by id. */
class StandInFolder {
  readonly files = new Map<string, { name: string; chunks: Uint8Array[]; length: number; done: boolean; original?: string }>();
  readonly opened: string[] = [];
  /** The ids the core was asked to remove (`preview_remove`), in order. */
  readonly removed: string[] = [];
  failAppend = false;
  private next = 0;

  /** The copies there are (not the own engine's originals). */
  copies() {
    return [...this.files.values()].filter((file) => file.original === undefined);
  }

  bytes(id: string): Uint8Array {
    const file = this.files.get(id)!;
    const all = new Uint8Array(file.length);
    let at = 0;
    for (const chunk of file.chunks) {
      all.set(chunk, at);
      at += chunk.length;
    }
    return all;
  }

  readonly api: PreviewFolderApi = {
    create: async (name: string): Promise<PreviewFile> => {
      const id = `c${++this.next}`;
      this.files.set(id, { name, chunks: [], length: 0, done: false });
      return { id, path: `/cache/previews/${id}/${name}` };
    },
    append: async (id: string, offset: number, data: Uint8Array) => {
      const file = this.files.get(id);
      if (file === undefined || file.done || offset !== file.length) throw { kind: "out_of_place", message: id };
      if (this.failAppend) throw { kind: "disk", message: "full" };
      file.chunks.push(data.slice());
      file.length += data.length;
      return file.length;
    },
    finish: async (id: string) => {
      const file = this.files.get(id);
      if (file === undefined) throw { kind: "unknown", message: id };
      file.done = true;
      return { id, path: `/cache/previews/${id}/${file.name}` };
    },
    allow: async (path: string) => {
      const id = `o${++this.next}`;
      this.files.set(id, { name: path, chunks: [], length: 0, done: true, original: path });
      return id;
    },
    read: async () => new ArrayBuffer(0),
    remove: async (id: string) => {
      this.removed.push(id);
      this.files.delete(id);
    },
    url: (id: string) => `koe-preview://localhost/${id}`,
  };

  place(own = false): PreviewPlace {
    return {
      own,
      folder: this.api,
      open: async (path) => {
        this.opened.push(path);
      },
    };
  }
}

function setup(o: { files: Record<string, Uint8Array>; own?: boolean }) {
  const fake = new FakeFiles({ scopes: { sessions: () => [{ id: S, fullPath: ROOT } as unknown as Session], projects: () => [] } }).seed(o.files);
  const answer = <T>(run: () => T) => {
    try {
      return Promise.resolve({ kind: "done" as const, value: run() });
    } catch (e) {
      if (e instanceof FakeRpcError) return Promise.resolve({ kind: "failed" as const, error: { code: e.code, message: e.message } as never });
      throw e;
    }
  };
  const calls: FilesCalls = {
    list: (path) => answer(() => fake.list({ sessionId: S, path })),
    read: (path) => answer(() => fake.read({ sessionId: S, path })),
    write: (path, content) => answer(() => fake.write({ sessionId: S, path, content })),
    watch: () => ({ ready: Promise.resolve(false), leave: () => {} }),
    reached: () => {},
    status: () => Promise.resolve({ kind: "not_connected" }),
    readRange: (path, offset, length) => answer(() => fake.readRange({ sessionId: S, path, offset, length })),
  };
  const folder = new StandInFolder();
  const model = new FilesModel(ROOT, calls, folder.place(o.own));
  const file = (path: string): OpenFile => model.snapshot.open.find((open) => open.path === path)!;
  return { fake, folder, model, file };
}

const MB3 = 3 * 1024 * 1024;

/** The app's engines as {@link FilesMemory} hears them: each engine's state, set by the test, and the registry's list and unpairings. */
function standInClient(stores: readonly EngineStore[] = []) {
  const registry = new StateValue<readonly EngineStore[]>(stores);
  const forgotten = new Emitter<string>();
  return { client: { engineStores: registry, forgotten } as unknown as ClientStore, forgotten };
}

/** An engine `engineId` whose session list (loaded) has `sessionIds`. */
function standInEngine(engineId: string, sessionIds: readonly string[]) {
  const listed = (ids: readonly string[]) =>
    new EngineState(engineId, { sessions: new Map(ids.map((id) => [id, { id, fullPath: ROOT } as unknown as Session])), sessionsSeq: 1 });
  const state = new StateValue(listed(sessionIds));
  return { store: { engineId, state } as unknown as EngineStore, list: (ids: readonly string[]) => state.set(listed(ids)) };
}

describe("the previews' choice by extension", () => {
  it("shows PDF, the images, video and audio inside, and offers the rest to the default app", () => {
    for (const name of ["a.pdf", "A.PDF", "f.png", "f.heic", "f.svg", "v.mp4", "v.mov", "v.webm", "v.ogv", "s.mp3", "s.flac", "s.opus", "s.oga"]) {
      expect(previewOf(name).mode, name).toBe("inside");
    }
    expect(previewOf("a.pdf")).toEqual({ mode: "inside", show: "pdf", mime: "application/pdf" });
    expect(previewOf("v.mp4").show).toBe("video");
    expect(previewOf("s.m4a").show).toBe("audio");
    for (const name of ["informe.docx", "x.xlsx", "x.pptx", "x.pages", "x.numbers", "x.key", "x.zip", "x.sqlite", "Makefile", ".pdf", "big.log"]) {
      expect(previewOf(name).mode, name).toBe("open_with");
    }
  });
});

describe("FilesModel previews", () => {
  it("brings a PDF chunk by chunk to a read-only copy with the same bytes, with its progress", async () => {
    const data = blob(MB3 + 123);
    const t = setup({ files: { "/w/doc.pdf": data } });
    const seen: number[] = [];
    t.model.subscribe(() => {
      const preview = t.model.snapshot.open[0]?.preview;
      if (preview?.kind === "downloading") seen.push(preview.received);
    });
    await t.model.open("/w/doc.pdf");
    const preview = t.file("/w/doc.pdf").preview;
    expect(preview?.kind).toBe("ready");
    if (preview?.kind !== "ready") return;
    expect(preview.source).toMatchObject({ copy: true, path: `/cache/previews/${preview.source.id}/doc.pdf`, url: `koe-preview://localhost/${preview.source.id}` });
    expect(t.folder.files.get(preview.source.id)?.done).toBe(true);
    expect(t.folder.bytes(preview.source.id)).toEqual(data);
    // Never more than a chunk per call, never joined: one append per chunk.
    expect(t.fake.ranges.every((range) => range.length === CHUNK_BYTES)).toBe(true);
    expect(t.folder.files.get(preview.source.id)?.chunks.length).toBe(Math.ceil(data.length / CHUNK_BYTES));
    expect(seen).toEqual([0, 0, ...Array.from({ length: 7 }, (_, i) => Math.min((i + 1) * CHUNK_BYTES, data.length))]);
  });

  it("(a) «Cancelar» half way: no more chunks, no copy left, the notice to try again", async () => {
    const t = setup({ files: { "/w/largo.mp4": blob(MB3) } });
    t.fake.beforeRange = (_path, offset) => {
      if (offset === 2 * CHUNK_BYTES) t.model.cancelPreview("/w/largo.mp4");
    };
    await t.model.open("/w/largo.mp4");
    expect(t.fake.ranges.length).toBe(3);
    expect(t.folder.files.size).toBe(0);
    expect(t.file("/w/largo.mp4").preview).toEqual({ kind: "offer", mode: "inside", show: "video", problem: "cancelled" });
    expect(t.file("/w/largo.mp4").view).toEqual({ kind: "binary", bytes: MB3 });

    // «Mostrar vista previa» starts again from the first byte.
    t.fake.beforeRange = undefined;
    t.fake.ranges.length = 0;
    await t.model.showPreview("/w/largo.mp4");
    expect(t.fake.ranges[0]?.offset).toBe(0);
    expect(t.file("/w/largo.mp4").preview?.kind).toBe("ready");
    expect(t.folder.copies().length).toBe(1);
  });

  it("(b) closing the tab removes the copy; closed while downloading, it stops and leaves nothing", async () => {
    const t = setup({ files: { "/w/doc.pdf": blob(2000), "/w/largo.mp4": blob(MB3) } });
    await t.model.open("/w/doc.pdf");
    expect(t.folder.copies().length).toBe(1);
    t.model.close("/w/doc.pdf");
    expect(t.folder.files.size).toBe(0);

    t.fake.ranges.length = 0;
    t.fake.beforeRange = (_path, offset) => {
      if (offset === CHUNK_BYTES) t.model.close("/w/largo.mp4");
    };
    await t.model.open("/w/largo.mp4");
    expect(t.fake.ranges.length).toBe(2);
    expect(t.folder.files.size).toBe(0);
    expect(t.model.snapshot.open).toEqual([]);
  });

  it("(c) another version half way: the half copy goes and it starts again; the copy is all of the new one", async () => {
    const t = setup({ files: { "/w/informe.pdf": blob(MB3, 1) } });
    t.fake.modified.set("/w/informe.pdf", 1000);
    const newer = blob(MB3 + 10, 2);
    let changed = false;
    t.fake.beforeRange = (path, offset) => {
      if (!changed && offset === 2 * CHUNK_BYTES) {
        changed = true;
        t.fake.seed({ [path]: newer });
        t.fake.modified.set(path, 2000);
      }
    };
    await t.model.open("/w/informe.pdf");
    const preview = t.file("/w/informe.pdf").preview;
    expect(preview?.kind).toBe("ready");
    if (preview?.kind !== "ready") return;
    expect(t.folder.copies().length).toBe(1);
    expect(t.folder.bytes(preview.source.id)).toEqual(newer);
    expect(preview.source.version).toEqual({ size: newer.length, modifiedAt: 2000 });
    expect(t.fake.ranges.map((range) => range.offset).slice(0, 4)).toEqual([0, CHUNK_BYTES, 2 * CHUNK_BYTES, 0]);
  });

  it("(c) the same with only another modification time", async () => {
    const t = setup({ files: { "/w/demo.webm": blob(MB3) } });
    t.fake.beforeRange = (path, offset) => {
      if (offset === CHUNK_BYTES && !t.fake.modified.has(path)) t.fake.modified.set(path, 5);
    };
    await t.model.open("/w/demo.webm");
    const preview = t.file("/w/demo.webm").preview;
    expect(preview?.kind === "ready" && preview.source.version).toEqual({ size: MB3, modifiedAt: 5 });
    expect(t.fake.ranges.filter((range) => range.offset === 0).length).toBe(2);
  });

  it("(d) a type for «Abrir con…» asks for no chunk until the button; then a copy opened, and opened again without downloading", async () => {
    const data = blob(4000);
    const t = setup({ files: { "/w/informe.docx": data } });
    await t.model.open("/w/informe.docx");
    expect(t.file("/w/informe.docx").preview).toEqual({ kind: "offer", mode: "open_with", show: undefined });
    expect(t.fake.ranges).toEqual([]);

    await t.model.openWithDefaultApp("/w/informe.docx");
    const preview = t.file("/w/informe.docx").preview;
    expect(preview?.kind).toBe("ready");
    if (preview?.kind !== "ready") return;
    expect(t.folder.opened).toEqual([`/cache/previews/${preview.source.id}/informe.docx`]);
    expect(t.folder.bytes(preview.source.id)).toEqual(data);
    const asked = t.fake.ranges.length;

    await t.model.openWithDefaultApp("/w/informe.docx");
    expect(t.fake.ranges.length).toBe(asked);
    expect(t.folder.opened.length).toBe(2);

    t.model.close("/w/informe.docx");
    expect(t.folder.files.size).toBe(0);
  });

  it("(d) a text over 5 MB is offered to the default app too; no program to open it says so", async () => {
    const t = setup({ files: { "/w/big.log": new Uint8Array(5_000_001).fill(0x61) } });
    const place = t.folder.place();
    const failing = new FilesModel(ROOT, (t.model as unknown as { calls: FilesCalls }).calls, { ...place, open: () => Promise.reject({ kind: "opener", message: "none" }) });
    await failing.open("/w/big.log");
    expect(failing.snapshot.open[0]?.view).toEqual({ kind: "too_large", bytes: 5_000_001 });
    expect(failing.snapshot.open[0]?.preview).toEqual({ kind: "offer", mode: "open_with", show: undefined });
    await failing.openWithDefaultApp("/w/big.log");
    expect(failing.snapshot.open[0]?.preview).toMatchObject({ kind: "ready", problem: "open_failed" });
  });

  it("(e) the own engine: no copy, no download; the original read where it is, and «Abrir con…» opens it", async () => {
    const t = setup({ files: { "/w/manual.pdf": blob(MB3), "/w/informe.docx": blob(3000) }, own: true });
    await t.model.open("/w/manual.pdf");
    const preview = t.file("/w/manual.pdf").preview;
    expect(preview).toMatchObject({ kind: "ready", mode: "inside", show: "pdf", source: { copy: false, path: "/w/manual.pdf" } });
    expect(t.folder.copies()).toEqual([]);
    // Only the version's one byte, never the file.
    expect(t.fake.ranges).toEqual([{ path: "/w/manual.pdf", offset: 0, length: 1 }]);

    await t.model.open("/w/informe.docx");
    await t.model.openWithDefaultApp("/w/informe.docx");
    expect(t.folder.opened).toEqual(["/w/informe.docx"]);
    expect(t.folder.copies()).toEqual([]);

    // Closing forgets the original's id.
    t.model.close("/w/manual.pdf");
    expect(t.folder.files.size).toBe(0);
  });

  it("(f) the bar from 1 MB on; under it, the loading note", () => {
    expect(previewShowsProgress(999_999)).toBe(false);
    expect(previewShowsProgress(1_000_000)).toBe(true);
    expect(previewShowsProgress(200_000_000)).toBe(true);
  });

  it("(f) a download's total is the file's size from the first answer", async () => {
    const t = setup({ files: { "/w/small.pdf": blob(500_000) } });
    const totals = new Set<number>();
    t.model.subscribe(() => {
      const preview = t.model.snapshot.open[0]?.preview;
      if (preview?.kind === "downloading") totals.add(preview.total);
    });
    await t.model.open("/w/small.pdf");
    expect([...totals]).toEqual([500_000]);
    expect(previewShowsProgress(500_000)).toBe(false);
  });

  it("a refresh: nothing brought when the version is the same; another version brought again and the old copy removed", async () => {
    const t = setup({ files: { "/w/informe.pdf": blob(5000, 1) } });
    t.fake.modified.set("/w/informe.pdf", 1);
    await t.model.open("/w/informe.pdf");
    const first = t.file("/w/informe.pdf").preview;
    expect(first?.kind).toBe("ready");
    const asked = t.fake.ranges.length;
    await t.model.refresh();
    expect(t.fake.ranges.length).toBe(asked + 1);
    expect(t.file("/w/informe.pdf").preview).toBe(first);

    const newer = blob(7000, 2);
    t.fake.seed({ "/w/informe.pdf": newer });
    t.fake.modified.set("/w/informe.pdf", 2);
    await t.model.refresh();
    const second = t.file("/w/informe.pdf").preview;
    expect(second?.kind).toBe("ready");
    if (second?.kind !== "ready" || first?.kind !== "ready") return;
    expect(second.source.id).not.toBe(first.source.id);
    expect(t.folder.copies().length).toBe(1);
    expect(t.folder.bytes(second.source.id)).toEqual(newer);
    expect(t.file("/w/informe.pdf").view).toEqual({ kind: "binary", bytes: 7000 });
  });

  it("the engine refusing half way, or the disk failing: the notice with its button, no partial copy", async () => {
    const t = setup({ files: { "/w/largo.mp4": blob(MB3), "/w/b.mp4": blob(MB3) } });
    t.fake.refuseRanges = { from: CHUNK_BYTES, error: new FakeRpcError("invalid_params", "gone") };
    await t.model.open("/w/largo.mp4");
    expect(t.file("/w/largo.mp4").preview).toEqual({ kind: "offer", mode: "inside", show: "video", problem: "download_failed" });
    expect(t.folder.files.size).toBe(0);

    t.fake.refuseRanges = undefined;
    t.folder.failAppend = true;
    await t.model.open("/w/b.mp4");
    expect(t.file("/w/b.mp4").preview).toMatchObject({ kind: "offer", problem: "download_failed" });
    expect(t.folder.files.size).toBe(0);
  });

  it("a file the engine cannot read from the start shows today's unreadable notice", async () => {
    const t = setup({ files: { "/w/doc.pdf": blob(2000) } });
    t.fake.beforeRange = (path) => t.fake.seed({ [`${path}x`]: blob(1) });
    await t.model.open("/w/doc.pdf");
    expect(t.file("/w/doc.pdf").view).toEqual({ kind: "unreadable" });
    expect(t.file("/w/doc.pdf").preview).toBeUndefined();
    expect(t.folder.files.size).toBe(0);
  });

  it("the window cannot show it: the notice with «Abrir con…», which opens the copy already here", async () => {
    const t = setup({ files: { "/w/raro.mov": blob(2000) } });
    await t.model.open("/w/raro.mov");
    t.model.cannotShow("/w/raro.mov");
    const preview = t.file("/w/raro.mov").preview;
    expect(preview).toMatchObject({ kind: "ready", problem: "cannot_show" });
    const asked = t.fake.ranges.length;
    await t.model.openWithDefaultApp("/w/raro.mov");
    expect(t.fake.ranges.length).toBe(asked);
    expect(t.folder.opened).toEqual([preview?.kind === "ready" ? preview.source.path : ""]);
  });

  it("the session's memory forgetting the model (its engine is unpaired) stops its downloads and removes its copies", async () => {
    const { client, forgotten } = standInClient();
    const memory = new FilesMemory(client);
    const t = setup({ files: { "/w/doc.pdf": blob(2000), "/w/largo.mp4": blob(MB3) } });
    const ref: SessionRef = { engineId: "e1", sessionId: S };
    expect(memory.model(ref, ROOT, () => t.model)).toBe(t.model);
    await t.model.open("/w/doc.pdf");
    t.fake.beforeRange = (_path, offset) => {
      if (offset === CHUNK_BYTES) forgotten.emit("e1");
    };
    await t.model.open("/w/largo.mp4");
    expect(memory.has(ref)).toBe(false);
    expect(t.fake.ranges.filter((range) => range.path === "/w/largo.mp4").length).toBe(2);
    expect(t.folder.files.size).toBe(0);
  });

  it("a session the engine no longer lists (removed) takes its model and copies; another session of the same engine keeps its own", async () => {
    const OTHER = "6a1d4b63-2c3e-4f40-9b5c-6d7e8f9a0b1c";
    const engine = standInEngine("e1", [S, OTHER]);
    const { client } = standInClient([engine.store]);
    const memory = new FilesMemory(client);
    const gone = setup({ files: { "/w/doc.pdf": blob(2000) } });
    const stays = setup({ files: { "/w/doc.pdf": blob(2000, 2) } });
    const goneRef: SessionRef = { engineId: "e1", sessionId: S };
    const staysRef: SessionRef = { engineId: "e1", sessionId: OTHER };
    memory.model(goneRef, ROOT, () => gone.model);
    memory.model(staysRef, ROOT, () => stays.model);
    await gone.model.open("/w/doc.pdf");
    await stays.model.open("/w/doc.pdf");
    const goneCopy = gone.file("/w/doc.pdf").preview;
    const staysCopy = stays.file("/w/doc.pdf").preview;
    expect(goneCopy?.kind).toBe("ready");
    expect(staysCopy?.kind).toBe("ready");

    engine.list([OTHER]);
    await Promise.resolve();
    expect(memory.has(goneRef)).toBe(false);
    expect(gone.folder.removed).toEqual(goneCopy?.kind === "ready" ? [goneCopy.source.id] : []);
    expect(gone.folder.copies()).toHaveLength(0);

    expect(memory.has(staysRef)).toBe(true);
    expect(stays.folder.removed).toEqual([]);
    expect(stays.folder.copies()).toHaveLength(1);
    // Coming back to the session that is still there gives its model, with its preview.
    expect(memory.model(staysRef, ROOT, () => setup({ files: {} }).model)).toBe(stays.model);
    expect(stays.file("/w/doc.pdf").preview).toBe(staysCopy);
  });
});

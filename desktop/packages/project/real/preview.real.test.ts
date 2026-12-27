import { createHash, randomUUID } from "node:crypto";
import { createReadStream, existsSync, mkdirSync, mkdtempSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs";
import { chmod, mkdir, open, rm, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import { basename, join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, hostOs, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { CHUNK_BYTES, FilesModel, type PreviewFile, type PreviewFolderApi, filesCalls, projectFeature } from "../src/index";

/*
 * A large file's preview against a real engine: a session in a temporary folder with `informe.pdf`, 12.5 MB of
 * made-up bytes, past the 10 MB of `files.read`. The Files tab's code (`FilesModel` over `filesCalls`, the dispatcher
 * with the session's `SessionRef`, through the Rust core by koe-conn-bridge) opens it as a remote engine's file:
 * `files.read` says it is too large, the preview brings it by `files.read_range` (`downloadCopy`), chunk by chunk,
 * into a folder of copies. The copy's SHA-256 is the original's, the bar went through the chunks, and closing the tab
 * removes the copy.
 *
 * The folder of copies is the core's in the app (crates/koe-project `preview`, tested by its Rust tests); here, with
 * no Tauri, a stand-in on this disk with the same rules: a copy in a folder of its own, each chunk written at its
 * offset as it arrives (in order), read only once complete.
 */

const composition = composeApp([coreFeature, projectFeature]);
const SIZE = 12 * 1024 * 1024 + 512 * 1024 + 123;

let engines: RealEngines | undefined;
let A: RealEngine;
let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let sessionId: string;
let folder: string;
let copies: string;
const log: string[] = [];

/** The made-up file: bytes that do not repeat by chunk, so a chunk out of place changes the hash. */
function sample(size: number): Buffer {
  const bytes = Buffer.alloc(size);
  let seed = 0x9e3779b9;
  for (let i = 0; i < size; i++) {
    seed ^= seed << 13;
    seed ^= seed >>> 17;
    seed ^= seed << 5;
    bytes[i] = seed & 0xff;
  }
  return bytes;
}

async function sha256(path: string): Promise<string> {
  const hash = createHash("sha256");
  for await (const chunk of createReadStream(path)) hash.update(chunk as Buffer);
  return hash.digest("hex");
}

/** A folder of copies on this disk with the core's rules (see the top). */
function diskFolder(root: string, chunks: number[]): PreviewFolderApi {
  const paths = new Map<string, string>();
  const known = (id: string) => {
    const path = paths.get(id);
    if (path === undefined) throw { kind: "unknown", message: id };
    return path;
  };
  return {
    create: async (name: string): Promise<PreviewFile> => {
      if (basename(name) !== name) throw { kind: "bad_name", message: name };
      const id = randomUUID();
      await mkdir(join(root, id));
      const path = join(root, id, name);
      await (await open(path, "wx")).close();
      paths.set(id, path);
      return { id, path };
    },
    append: async (id: string, offset: number, data: Uint8Array): Promise<number> => {
      const path = known(id);
      if ((await stat(path)).size !== offset) throw { kind: "out_of_place", message: `${offset}` };
      const file = await open(path, "r+");
      try {
        await file.write(data, 0, data.length, offset);
      } finally {
        await file.close();
      }
      chunks.push(data.length);
      return offset + data.length;
    },
    finish: async (id: string): Promise<PreviewFile> => {
      const path = known(id);
      await chmod(path, 0o444);
      return { id, path };
    },
    allow: async () => {
      throw { kind: "unknown", message: "no own engine here" };
    },
    read: async () => {
      throw { kind: "unknown", message: "no PDF viewer here" };
    },
    remove: async (id: string): Promise<void> => {
      const path = paths.get(id);
      if (path === undefined) return;
      paths.delete(id);
      await rm(join(root, id), { recursive: true, force: true });
    },
    url: (id: string) => `koe-preview://localhost/${id}`,
  };
}

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  folder = join(engines.root, "projects", "preview-sc001");
  mkdirSync(folder, { recursive: true });
  writeFileSync(join(folder, "informe.pdf"), sample(SIZE));
  copies = mkdtempSync(join(tmpdir(), "koe-previews-"));
  await A.clientJson("project", "create", "preview-sc001", folder);
  const session = await A.clientJson<{ id: string }>("session", "create", "preview-sc001", "--name", "preview-sc001");
  sessionId = session.id;
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
  if (copies !== undefined) rmSync(copies, { recursive: true, force: true });
}, 60_000);

/** Waits for `condition`, polling; fails with `what` after `ms`. */
async function within(ms: number, what: string, condition: () => boolean): Promise<void> {
  const until = Date.now() + ms;
  while (!condition()) {
    if (Date.now() > until) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

describe("a file past files.read's 10 MB brought by the preview's download from a real engine", () => {
  it("informe.pdf (12.5 MB) arrives by files.read_range chunks into a copy with the original's SHA-256, removed on close", async () => {
    onTestFailed(() => {
      console.log(`--- log ---\n${log.join("\n")}`);
    });
    const name = "Vitest (SC-001 preview)";
    bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: name });
    const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
    const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
    registry.setOwnSocket(A.socket);
    connections = EngineConnections.create({
      registry,
      dialer: new TransportDialer(bridge),
      client: () => composition.protocol.describe({ deviceName: name, appVersion: "0.0.0" }),
      deviceRpc: composition.protocol.deviceRpc.answer,
      logger,
    });
    client = ClientStore.following(connections, registry, { logger, os: hostOs() });
    const dispatcher = new ClientDispatcher(client, { logger });
    connections.start();
    await within(30_000, "the app connected", () => client!.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const ref = sessionRef(OWN_ENGINE_ID, sessionId);
    await within(10_000, "the session in the app's state", () => client!.state.value.session(ref) !== undefined);
    const root = client.state.value.session(ref)!.fullPath;
    // The engine offers the method.
    expect(dispatcher.canCall(OWN_ENGINE_ID, RpcMethods.FilesReadRange.name)).toBe(true);

    // The tab, as with a remote engine (`own: false`): the file goes to a copy, chunk by chunk.
    const chunks: number[] = [];
    const progress: number[] = [];
    const calls = filesCalls({ client, dispatcher }, ref);
    const model = new FilesModel(root, calls, { own: false, folder: diskFolder(copies, chunks), open: async () => undefined });
    model.subscribe(() => {
      const preview = model.snapshot.open[0]?.preview;
      if (preview?.kind === "downloading") progress.push(preview.received);
    });
    await model.start();
    const path = `${root.replace(/\/+$/, "")}/informe.pdf`;
    await model.open(path);
    expect(model.snapshot.open[0]?.view).toEqual({ kind: "too_large", bytes: SIZE });
    await within(120_000, "the copy complete", () => model.snapshot.open[0]?.preview?.kind === "ready");

    const preview = model.snapshot.open[0]?.preview;
    if (preview?.kind !== "ready") throw new Error(`no copy: ${JSON.stringify(preview)}`);
    expect([preview.mode, preview.show, preview.source.copy, preview.source.version?.size]).toEqual(["inside", "pdf", true, SIZE]);
    const copy = preview.source.path;
    expect(copy.startsWith(copies)).toBe(true);
    expect(basename(copy)).toBe("informe.pdf");
    expect(statSync(copy).size).toBe(SIZE);
    expect(statSync(copy).mode & 0o222).toBe(0);
    expect(await sha256(copy)).toBe(await sha256(join(folder, "informe.pdf")));

    // Chunks of the engine's size, never the whole file at once; the bar went through them.
    expect(chunks.length).toBe(Math.ceil(SIZE / CHUNK_BYTES));
    expect(Math.max(...chunks)).toBe(CHUNK_BYTES);
    expect(progress.at(-1)).toBe(SIZE);
    expect(new Set(progress).size).toBeGreaterThan(chunks.length / 2);

    // Closing the tab removes the copy.
    model.close(path);
    await within(10_000, "the copy removed", () => !existsSync(copy));
    expect(readdirSync(copies)).toEqual([]);
  });
});

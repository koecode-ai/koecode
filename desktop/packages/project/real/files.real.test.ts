import { mkdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, hostOs, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { FilesModel, filesCalls, projectFeature } from "../src/index";

/*
 * The Files tab's code against a real engine: a session in a temporary folder with
 * `nota.txt`. The app opens the file, changes it and saves it with the code the Files tab runs (`FilesModel` over
 * `filesCalls`, the app's dispatcher with the session's `SessionRef`, through the Rust core by koe-conn-bridge): the tree's
 * `files.list`, the editor's `files.read`, an edit, and the save's `files.write` with the editor's whole text. A second
 * client (its own core and connection, the iPhone's role here) reads the file with `files.read` and gets the new
 * text; the disk has it too.
 */

const composition = composeApp([coreFeature, projectFeature]);

let engines: RealEngines | undefined;
let A: RealEngine;
const apps: App[] = [];
let sessionId: string;
let folder: string;
const log: string[] = [];

interface App {
  readonly bridge: BridgeTransport;
  readonly connections: EngineConnections;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
}

/** One client of the engine, as the app wires it (app/src/boot.ts): its own Rust core, connection and store. */
async function connect(name: string): Promise<App> {
  const bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: name });
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} [${name}] ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  const connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(bridge),
    client: () => composition.protocol.describe({ deviceName: name, appVersion: "0.0.0" }),
    deviceRpc: composition.protocol.deviceRpc.answer,
    logger,
  });
  const client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  const app = { bridge, connections, client, dispatcher: new ClientDispatcher(client, { logger }) };
  apps.push(app);
  connections.start();
  return app;
}

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  folder = join(engines.root, "projects", "files-e3");
  mkdirSync(folder, { recursive: true });
  writeFileSync(join(folder, "nota.txt"), "primera línea\n");
  await A.clientJson("project", "create", "files-e3", folder);
  const session = await A.clientJson<{ id: string }>("session", "create", "files-e3", "--name", "files-e3");
  sessionId = session.id;
}, 15 * 60_000);

afterAll(async () => {
  for (const app of apps.reverse()) {
    app.connections.stop();
    app.client.close();
    await app.bridge.stop();
  }
  await engines?.cleanup();
}, 60_000);

/** Waits for `condition`, polling; fails with `what` after `ms`. */
async function within(ms: number, what: string, condition: () => boolean): Promise<void> {
  const until = Date.now() + ms;
  while (!condition()) {
    if (Date.now() > until) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

describe("a file edited and saved by the editor's path against a real engine, read by a second client", () => {
  it("nota.txt opened, changed and saved by files.write; another client's files.read returns the new text", async () => {
    onTestFailed(() => {
      console.log(`--- log ---\n${log.join("\n")}`);
    });
    const app = await connect("Vitest (E-3 files, app)");
    await within(30_000, "the app connected", () => app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const ref = sessionRef(OWN_ENGINE_ID, sessionId);
    await within(10_000, "the session in the app's state", () => app.client.state.value.session(ref) !== undefined);
    const root = app.client.state.value.session(ref)!.fullPath;
    expect(app.dispatcher.canCall(OWN_ENGINE_ID, RpcMethods.FilesWrite)).toBe(true);

    // The tab: its tree, then the file opened in the editor.
    const model = new FilesModel(root, filesCalls(app, ref));
    await model.start();
    const tree = model.snapshot.folders.get(root);
    expect(tree?.kind === "loaded" ? tree.entries.map((entry) => entry.name) : tree).toEqual(["nota.txt"]);
    const path = `${root.replace(/\/+$/, "")}/nota.txt`;
    await model.open(path);
    const opened = model.snapshot.open[0];
    expect(opened?.view).toEqual({ kind: "text", saved: "primera línea\n", language: "plaintext" });

    // An edit in Monaco marks it; the save sends the editor's whole text, and the mark goes.
    model.markModified(path);
    expect(model.snapshot.open[0]?.dirty).toBe(true);
    const edited = "primera línea\nsegunda, desde el escritorio\n";
    expect(await model.save(path, edited)).toBe(true);
    expect([model.snapshot.open[0]?.dirty, model.snapshot.open[0]?.saveError]).toEqual([false, undefined]);

    // Another client reads it.
    const other = await connect("Vitest (E-3 files, second client)");
    await within(30_000, "the second client connected", () => other.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const read = await other.dispatcher.request(OWN_ENGINE_ID, RpcMethods.FilesRead, { sessionId, path });
    expect(read.kind === "done" ? [read.value.kind, read.value.content] : read).toEqual(["text", edited]);
    expect(readFileSync(join(folder, "nota.txt"), "utf8")).toBe(edited);
  });

  it("an open file follows the disk without a repository, and a save over another program's change asks before it writes", async () => {
    onTestFailed(() => {
      console.log(`--- log ---\n${log.join("\n")}`);
    });
    const disk = join(folder, "abierto.txt");
    writeFileSync(disk, "uno\n");
    const app = await connect("Vitest (files, watched)");
    await within(30_000, "the app connected", () => app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const ref = sessionRef(OWN_ENGINE_ID, sessionId);
    await within(10_000, "the session in the app's state", () => app.client.state.value.session(ref) !== undefined);
    const root = app.client.state.value.session(ref)!.fullPath;
    const path = `${root.replace(/\/+$/, "")}/abierto.txt`;
    const model = new FilesModel(root, filesCalls(app, ref));
    await model.start();
    await model.open(path);
    const saved = () => {
      const view = model.snapshot.open[0]?.view;
      return view?.kind === "text" ? view.saved : view?.kind;
    };
    expect(saved()).toBe("uno\n");

    writeFileSync(disk, "dos\n");
    await within(10_000, "the change written in place", () => saved() === "dos\n");
    writeFileSync(`${disk}.new`, "tres\n");
    renameSync(`${disk}.new`, disk);
    await within(10_000, "the change that replaces the file", () => saved() === "tres\n");

    model.markModified(path);
    model.keep(path, { draft: "mío\n" });
    writeFileSync(disk, "de otro\n");
    expect(await model.save(path, "mío\n")).toBe(false);
    expect([model.snapshot.open[0]?.conflict, model.snapshot.open[0]?.draft, readFileSync(disk, "utf8")]).toEqual([true, "mío\n", "de otro\n"]);
    expect(await model.save(path, "mío\n", { overwrite: true })).toBe(true);
    expect(readFileSync(disk, "utf8")).toBe("mío\n");
    model.dispose();
  });
});

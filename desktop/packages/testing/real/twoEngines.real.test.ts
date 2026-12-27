import { mkdirSync } from "node:fs";
import { join } from "node:path";
import {
  CORE_PROTOCOL,
  EngineConnections,
  EngineRegistry,
  InMemoryEngineStore,
  OWN_ENGINE_ID,
  PairingCoordinator,
  ProtocolRegistry,
  type SessionEvent,
  TransportDialer,
} from "@koe/koewire-client";
import { ClientDispatcher, type ClientState, ClientStore, type EngineStatus, type SessionRef, hostOs, sessionRef } from "@koe/state";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { BridgeTransport, bridgeBinary } from "../src/bridge/index";
import { CuttableTransport, type RealEngine, type RealEngines, startEngines } from "../src/real/index";

/*
 * The app's state against two real engines, with the code the app runs: the Rust core of
 * connections (through koe-conn-bridge), the KoeWire client (`EngineConnections`, `HostConnection`) and the
 * state (`ClientStore`, `ClientDispatcher`), wired as app/src/boot.ts does. Engine A is the own engine,
 * on its Unix socket; engine B is a remote one, over TCP with mutual TLS, paired here with the token of
 * `koecode pair --json`. Both are `koecode serve` built from ../engine with the fake `claude`
 * (scripts/real-engines.sh). The cases run in order over the same engines: each starts where the last
 * one left them.
 */

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: "Vitest (real engines)", appVersion: "0.0.0" });

/** A stopped remote engine shows as not connected, and an engine back is connected, within this. */
const SC004_MS = 10_000;

let engines: RealEngines | undefined;
let A: RealEngine;
let B: RealEngine;
let bridge: BridgeTransport | undefined;
let network: CuttableTransport;
let registry: EngineRegistry;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
/** B's id in the app: its `engine_id`. */
let bId: string;
/** How many retries B's connection had made when the test stopped B. */
let retriesBeforeStop = 0;
/** The engines' sessions by name. */
const ids: Record<string, string> = {};
const log: string[] = [];
const events: { engineId: string; event: SessionEvent; at: number }[] = [];
/** The waits of the connections' retries (`host_retry`), in order. */
const retries: { engineId: string; waitMs: number; at: number }[] = [];

interface WireSession {
  readonly id: string;
  readonly rev: number;
  readonly name: string;
}

beforeAll(async () => {
  const binary = bridgeBinary();
  engines = await startEngines(2);
  [A, B] = engines.engines as [RealEngine, RealEngine];

  // A: a-1 and a-2; B: b-1. Created by another client before the app connects.
  for (const [engine, project, names] of [
    [A, "pa", ["a-1", "a-2"]],
    [B, "pb", ["b-1"]],
  ] as const) {
    const folder = join(engines.root, "projects", project);
    mkdirSync(folder, { recursive: true });
    await engine.clientJson("project", "create", project, folder);
    for (const name of names) ids[name] = (await engine.clientJson<WireSession>("session", "create", project, "--name", name)).id;
  }

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (real engines)" });
  network = new CuttableTransport(bridge);
  const dialer = new TransportDialer(network);
  const logger = (event: string, fields?: Record<string, unknown>) => {
    log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
    if (event === "host_retry") retries.push({ engineId: String(fields?.["engine_id"]), waitMs: Number(fields?.["wait_ms"]), at: Date.now() });
  };
  registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  registry.setOwnSocket(A.socket);

  // B is paired by the token of its pairing link: the link `koecode pair --json` prints, at 127.0.0.1.
  const window = await B.pair();
  const paired = await new PairingCoordinator({ registry, dialer, client: describeClient, logger }).pair(window.link);
  expect(paired).toMatchObject({ kind: "remote", spkiPin: window.spki, port: B.port, hosts: ["127.0.0.1"] });
  bId = paired.id;
  // Once connected, B's own addresses replace the link's, and it listens on none of them here: only on 127.0.0.1,
  // which stays as an address the user adds does.
  await registry.setAppEndpoint(bId, { host: "127.0.0.1", port: B.port });

  connections = EngineConnections.create({ registry, dialer, client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  client.onEvent("*", (engineId, event) => events.push({ engineId, event, at: Date.now() }));
  dispatcher = new ClientDispatcher(client, { logger });
  connections.start();
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
}, 60_000);

describe("two real engines at once", () => {
  it("both engines are connected, the own one first, and each SessionRef resolves only on its engine", async () => {
    showLogOnFailure();
    // The projects are a list of their own, which may come after the sessions'.
    const state = await within(SC004_MS, "both engines connected with their sessions and projects", (s) =>
      s.engines.length === 2 && s.engines.every((e) => e.status === "connected" && e.state.sessionsCurrent && e.state.projectsSeq !== null),
    );

    expect(state.engines.map((e) => [e.engineId, e.kind, e.status])).toEqual([
      [OWN_ENGINE_ID, "own", "connected"],
      [bId, "remote", "connected"],
    ]);
    expect(connections!.get(OWN_ENGINE_ID)!.state.value).toMatchObject({ kind: "connected", transport: "unix" });
    expect(connections!.get(bId)!.state.value).toMatchObject({ kind: "connected", transport: "tcp" });
    expect(registry.own.engineId, "the own engine's real id is kept in its entry").toBeDefined();
    expect(registry.own.engineId).not.toBe(bId);

    expect(state.session(sessionRef(OWN_ENGINE_ID, ids["a-1"]!))?.name).toBe("a-1");
    expect(state.session(sessionRef(OWN_ENGINE_ID, ids["a-2"]!))?.name).toBe("a-2");
    expect(state.session(sessionRef(bId, ids["b-1"]!))?.name).toBe("b-1");
    // The same session id with the other engine is nothing.
    expect(state.session(sessionRef(bId, ids["a-1"]!))).toBeUndefined();
    expect(state.session(sessionRef(bId, ids["a-2"]!))).toBeUndefined();
    expect(state.session(sessionRef(OWN_ENGINE_ID, ids["b-1"]!))).toBeUndefined();

    // The own engine's role on this system: on macOS the engine never gives
    // `desktop_app` in a release binary, so the local socket is `cli` and «Quit and stop sessions» hides.
    const own = state.engine(OWN_ENGINE_ID)!.state;
    if (process.platform === "darwin") {
      expect(own.role).toBe("cli");
      expect(client!.canCall(OWN_ENGINE_ID, "engine.shutdown")).toBe(false);
    }
    expect(state.engine(bId)!.state.role).toBe("device");
  });

  it("B stops; within 10 s it is not connected, its actions are not sent and its sessions are not current; A is the same value and follows its changes", async () => {
    showLogOnFailure();
    const before = client!.state.value.engine(OWN_ENGINE_ID)!.state;

    const stoppedAt = Date.now();
    retriesBeforeStop = retriesOf(bId).length;
    await B.stop();
    const state = await within(SC004_MS, "B not connected", (s) => isDown(s.engine(bId)?.status), stoppedAt);
    measured(`B not connected ${Date.now() - stoppedAt} ms after SIGTERM`);

    const b = state.engine(bId)!;
    expect(["reconnecting", "unreachable"]).toContain(b.status);
    expect(b.state.sessionsCurrent, "B's sessions are no longer current").toBe(false);
    expect(b.state.sessions.has(ids["b-1"]!), "B's sessions are still shown").toBe(true);
    expect(await dispatcher.cancel(sessionRef(bId, ids["b-1"]!))).toEqual({ kind: "not_connected" });
    expect(await dispatcher.create(bId, "any project")).toEqual({ kind: "not_connected" });

    // The other engine's state is the same value as before.
    expect(client!.state.value.engine(OWN_ENGINE_ID)!.state).toBe(before);
    expect(client!.state.value.engine(OWN_ENGINE_ID)!.status).toBe("connected");

    // A change in A (another client creates a session there) reaches the app.
    ids["a-3"] = (await A.clientJson<WireSession>("session", "create", "pa", "--name", "a-3")).id;
    const changed = await within(SC004_MS, "A's new session", (s) => s.session(sessionRef(OWN_ENGINE_ID, ids["a-3"]!)) !== undefined);
    expect(changed.session(sessionRef(OWN_ENGINE_ID, ids["a-3"]!))?.name).toBe("a-3");
    expect(isDown(changed.engine(bId)?.status)).toBe(true);
  });

  it("B starts again with the same data; the app reconnects by itself within 10 s and B's sessions are what B gives another client", async () => {
    showLogOnFailure();
    // A dropped authenticated session starts the common schedule from its first wait.
    const since = retriesBeforeStop;
    await eventually(() => expect(retriesOf(bId).length - since).toBeGreaterThanOrEqual(3), 20_000);
    const waits = retriesOf(bId).slice(since).map((r) => r.waitMs);
    measured(`B's retries waited ${waits.join(", ")} ms`);
    expect(waits.slice(0, 3)).toEqual([500, 1000, 2000]);

    await B.start();
    const listeningAt = Date.now();
    await within(SC004_MS, "B connected again", (s) => s.engine(bId)?.status === "connected" && s.engine(bId)!.state.sessionsCurrent, listeningAt);
    measured(`B connected again ${Date.now() - listeningAt} ms after it listened`);

    await sameSessionsAsAnotherClient(B, bId);
    // A was never touched.
    expect(client!.state.value.engine(OWN_ENGINE_ID)!.status).toBe("connected");
  });

  it("A's connection is cut without stopping A; the turns of another client meanwhile come back by resync from the last seq, and the chat is A's chat.history entry by entry", async () => {
    showLogOnFailure();
    const ref = sessionRef(OWN_ENGINE_ID, ids["a-1"]!);
    await dispatcher.watch([ref, sessionRef(bId, ids["b-1"]!)]);
    expect(await dispatcher.openChat(ref)).toMatchObject({ kind: "done" });
    await A.client("send", ids["a-1"]!, "antes del corte", "--wait");
    await sameChatAsAnotherClient(A, ref);

    const own = connections!.get(OWN_ENGINE_ID)!;
    const before = own.continuity.position;
    const from = events.length;
    // The core closes the connection (the test asks it to); A keeps running, and the app cannot reach it.
    await network.cut(OWN_ENGINE_ID);
    await within(SC004_MS, "A cut off", (s) => isDown(s.engine(OWN_ENGINE_ID)?.status));
    await A.client("send", ids["a-1"]!, "durante el corte 1", "--wait");
    await A.client("send", ids["a-1"]!, "durante el corte 2", "--wait");
    expect(own.continuity.lastSeq, "nothing reached the app while cut").toBe(before.seq);

    network.restore(OWN_ENGINE_ID);
    // The network is back: the app wakes its connections up, as it does when the system says so.
    connections!.wakeUpAll();
    await within(SC004_MS, "A connected again", (s) => s.engine(OWN_ENGINE_ID)?.status === "connected" && s.engine(OWN_ENGINE_ID)!.state.sessionsCurrent);

    const resynced = await eventuallyFound(() => eventsOf(OWN_ENGINE_ID, from).find((e) => e.kind === "resynced"));
    expect(resynced).toMatchObject({ kind: "resynced", gap: false });
    expect(resynced.kind === "resynced" && resynced.replayed).toBeGreaterThan(0);
    // Replayed from the last seq the app had, in order, in the same engine run.
    const seqs = eventsOf(OWN_ENGINE_ID, from).flatMap((e) => (e.kind === "event" ? [e.seq] : []));
    expect(seqs[0]).toBeGreaterThan(before.seq);
    expect(seqs).toEqual([...seqs].sort((x, y) => x - y));
    expect(new Set(seqs).size).toBe(seqs.length);
    expect(own.continuity.position.bootId).toBe(before.bootId);

    await sameChatAsAnotherClient(A, ref);
    expect(userTexts(ref)).toEqual(["antes del corte", "durante el corte 1", "durante el corte 2"]);
  });

  it("B restarts (another boot_id) and its session has new turns meanwhile; the app sees the gap, reloads the lists and fills the chat with chat.history after", async () => {
    showLogOnFailure();
    const ref = sessionRef(bId, ids["b-1"]!);
    expect(await dispatcher.openChat(ref)).toMatchObject({ kind: "done" });
    await B.client("send", ids["b-1"]!, "antes del reinicio", "--wait");
    await sameChatAsAnotherClient(B, ref);

    const connection = connections!.get(bId)!;
    const bootBefore = connection.continuity.position.bootId;
    expect(bootBefore).toBeDefined();
    const from = events.length;
    // The app stays away while B restarts and changes: its turns, a new session and a new project.
    network.block(bId);
    await B.stop();
    await within(SC004_MS, "B down", (s) => isDown(s.engine(bId)?.status));
    await B.start();
    await B.client("send", ids["b-1"]!, "tras el reinicio 1", "--wait");
    await B.client("send", ids["b-1"]!, "tras el reinicio 2", "--wait");
    const folder = join(engines!.root, "projects", "pb2");
    mkdirSync(folder, { recursive: true });
    await B.clientJson("project", "create", "pb2", folder);
    ids["b-2"] = (await B.clientJson<WireSession>("session", "create", "pb2", "--name", "b-2")).id;

    network.restore(bId);
    connections!.wakeUpAll();
    await within(SC004_MS, "B connected again", (s) => s.engine(bId)?.status === "connected" && s.engine(bId)!.state.sessionsCurrent);

    const resynced = await eventuallyFound(() => eventsOf(bId, from).find((e) => e.kind === "resynced"));
    expect(resynced).toMatchObject({ kind: "resynced", gap: true });
    expect(connection.continuity.position.bootId).toBeDefined();
    expect(connection.continuity.position.bootId).not.toBe(bootBefore);

    // The lists, loaded again: B's new session and project are there, as B gives them to another client.
    await sameSessionsAsAnotherClient(B, bId);
    expect(client!.state.value.session(sessionRef(bId, ids["b-2"]!))?.name).toBe("b-2");
    const projects = await B.rpc<{ projects: { id: string; rev: number }[] }>("project.list");
    expect(Object.fromEntries([...client!.state.value.engine(bId)!.state.projects.values()].map((p) => [p.id, p.rev]))).toEqual(
      Object.fromEntries(projects.projects.map((p) => [p.id, p.rev])),
    );
    // The chat, completed with chat.history {after}.
    await sameChatAsAnotherClient(B, ref);
    expect(userTexts(ref)).toEqual(["antes del reinicio", "tras el reinicio 1", "tras el reinicio 2"]);
  });

  it("a prompt to B while B is stopped waits as sending, and is delivered once, with its message_id, when B is back before 120 s", async () => {
    showLogOnFailure();
    const ref = sessionRef(bId, ids["b-1"]!);
    const outbox = connections!.get(bId)!.continuity.outbox;
    await B.stop();
    await within(SC004_MS, "B down", (s) => isDown(s.engine(bId)?.status));

    const text = "en cola con B parado";
    const messageId = dispatcher.send(ref, text);
    expect(messageId).not.toBeNull();
    expect(deliveryOf(ref, messageId!)).toBe("sending");
    expect(outbox.pending()).toEqual([messageId]);
    await sleep(3_000);
    expect(deliveryOf(ref, messageId!), "still waiting while B is stopped").toBe("sending");

    const startedAt = Date.now();
    await B.start();
    // B's connection reconnects by itself (its wait may be up to 15 s by now), then the outbox sends it.
    await eventually(() => expect(["received", "delivered"]).toContain(deliveryOf(ref, messageId!)), 30_000);
    measured(`the queued prompt was received ${Date.now() - startedAt} ms after B started`);
    expect(outbox.size()).toBe(0);

    // Exactly once on the engine, under the app's message_id.
    await eventually(async () => expect(await engineUserItems(B, ref, text)).toEqual([messageId]));
    await sameChatAsAnotherClient(B, ref);
  });

  it(
    "when B is not back in 120 s the prompt fails, and a retry sends it again with the same message_id, delivered once",
    async () => {
      showLogOnFailure();
      const ref = sessionRef(bId, ids["b-1"]!);
      await B.stop();
      await within(SC004_MS, "B down", (s) => isDown(s.engine(bId)?.status));

      const text = "esperó más de 120 s";
      const messageId = dispatcher.send(ref, text)!;
      const sentAt = Date.now();
      expect(deliveryOf(ref, messageId)).toBe("sending");
      await sleep(sentAt + 110_000 - Date.now());
      expect(deliveryOf(ref, messageId), "still sending before its 120 s").toBe("sending");
      await eventually(() => expect(deliveryOf(ref, messageId)).toBe("failed"), 20_000);
      const failedAfter = Date.now() - sentAt;
      measured(`the prompt failed ${failedAfter} ms after it was sent`);
      expect(failedAfter).toBeGreaterThanOrEqual(119_000);
      expect(connections!.get(bId)!.continuity.outbox.size()).toBe(0);

      await B.start();
      await within(20_000, "B connected again", (s) => s.engine(bId)?.status === "connected" && s.engine(bId)!.state.sessionsCurrent);
      expect(await engineUserItems(B, ref, text), "the failed prompt never reached B").toEqual([]);

      expect(dispatcher.retry(ref, messageId)).toBe(true);
      expect(deliveryOf(ref, messageId)).toBe("sending");
      await eventually(() => expect(["received", "delivered"]).toContain(deliveryOf(ref, messageId)), 15_000);
      await eventually(async () => expect(await engineUserItems(B, ref, text)).toEqual([messageId]));
      await sameChatAsAnotherClient(B, ref);
    },
    240_000,
  );
});

// --- Helpers ------------------------------------------------------------------------------------------

/** The session events the app's state applied for `engineId`, from index `from` of {@link events}. */
function eventsOf(engineId: string, from: number): SessionEvent[] {
  return events.slice(from).flatMap((e) => (e.engineId === engineId ? [e.event] : []));
}

/** What `find` finds, once it does (within 10 s). */
async function eventuallyFound<T>(find: () => T | undefined, ms = 10_000): Promise<T> {
  let found: T | undefined;
  await eventually(() => {
    found = find();
    expect(found).toBeDefined();
  }, ms);
  return found!;
}

/** The delivery of the app's prompt `messageId` in `ref`'s chat. */
function deliveryOf(ref: SessionRef, messageId: string): string | undefined {
  const entry = client!.state.value.chat(ref).get(messageId);
  return entry?.kind === "user" ? entry.delivery : undefined;
}

/** The texts of the user's prompts in the app's chat of `ref`, in order. */
function userTexts(ref: SessionRef): string[] {
  return client!.state.value.chat(ref).entries.flatMap((e) => (e.kind === "user" ? [e.text] : []));
}

/** The ids of the user items with `text` in `engine`'s chat of `ref`, as another client reads it. */
async function engineUserItems(engine: RealEngine, ref: SessionRef, text: string): Promise<string[]> {
  const page = await engine.rpc<{ items: { id: string; kind: string; user?: { text: string } }[] }>("chat.history", {
    session_id: ref.sessionId,
    limit: 200,
  });
  return page.items.filter((item) => item.kind === "user" && item.user?.text === text).map((item) => item.id);
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, Math.max(0, ms)));
}

function retriesOf(engineId: string): { waitMs: number; at: number }[] {
  return retries.filter((r) => r.engineId === engineId);
}

function isDown(status: EngineStatus | undefined): boolean {
  return status === "reconnecting" || status === "unreachable";
}

/** The first client state that passes `check`, within `ms` of `since` (now unless said); fails naming `what`. */
async function within(ms: number, what: string, check: (state: ClientState) => boolean, since = Date.now()): Promise<ClientState> {
  const remaining = Math.max(0, since + ms - Date.now());
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      client!.state.first(check),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error(`${what}: not within ${ms} ms`)), remaining);
      }),
    ]);
  } finally {
    clearTimeout(timer);
  }
}

/** Retries `check` until it passes or `ms` go by; then its last failure is the test's. */
async function eventually(check: () => Promise<void> | void, ms = 10_000): Promise<void> {
  const deadline = Date.now() + ms;
  for (;;) {
    try {
      await check();
      return;
    } catch (e) {
      if (Date.now() > deadline) throw e;
      await new Promise((resolve) => setTimeout(resolve, 200));
    }
  }
}

/** The app's sessions of `engineId` are, id by id and rev by rev, what `session.list` gives another client of `engine`. */
async function sameSessionsAsAnotherClient(engine: RealEngine, engineId: string): Promise<void> {
  await eventually(async () => {
    const list = await engine.rpc<{ sessions: WireSession[] }>("session.list");
    const theirs = Object.fromEntries(list.sessions.map((s) => [s.id, s.rev]));
    const ours = Object.fromEntries([...client!.state.value.engine(engineId)!.state.sessions.values()].map((s) => [s.id, s.rev]));
    expect(ours).toEqual(theirs);
  });
}

/** The app's chat of `ref` is, entry by entry and in the same order, the `chat.history` `engine` gives another client. */
async function sameChatAsAnotherClient(engine: RealEngine, ref: SessionRef): Promise<void> {
  await eventually(async () => {
    const page = await engine.rpc<{ items: { id: string; kind: string; rev: number }[]; has_more: boolean }>("chat.history", {
      session_id: ref.sessionId,
      limit: 200,
    });
    expect(page.has_more).toBe(false);
    const ours = client!.state.value.chat(ref).entries.map((e) => [e.id, e.kind, e.rev]);
    const theirs = page.items.map((item) => [item.id, item.kind, item.rev]);
    expect(ours, `the app's chat:\n${JSON.stringify(client!.state.value.chat(ref).entries)}\nthe engine's:\n${JSON.stringify(page.items)}`).toEqual(theirs);
  });
}

/** A time the success criteria ask for: in the log, and on the console as the run's evidence. */
function measured(line: string): void {
  log.push(line);
  console.info(`[real] ${line}`);
}

function showLogOnFailure(): void {
  onTestFailed(() => {
    console.error(`app log (last 120 lines):\n${log.slice(-120).join("\n")}`);
  });
}

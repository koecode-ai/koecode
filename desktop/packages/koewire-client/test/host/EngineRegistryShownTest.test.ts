/*
 * Which engines the registry shows. With several allowed (the
 * account's Pro), every one; otherwise the own engine alone. The paired ones stay stored, untouched, and come back as
 * they were. And the connections: the sync only diffs, so no change of Pro ever closes or replaces the own engine's.
 */
import { describe, expect, it } from "vitest";
import { type EngineEntry, EngineConnections, EngineRegistry, type HostConnection, InMemoryEngineStore, OWN_ENGINE_ID, StateValue } from "../../src/index";
import { pairedEngineInput } from "../support";

const A = pairedEngineInput({ id: "engine-a", spkiPin: "a1".repeat(32), addedAt: 1 });
const B = pairedEngineInput({ id: "engine-b", spkiPin: "b2".repeat(32), addedAt: 2 });

function fixture(): { registry: EngineRegistry; store: InMemoryEngineStore } {
  const store = new InMemoryEngineStore([A, B]);
  return { registry: new EngineRegistry(store, store.contents), store };
}

const ids = (entries: readonly EngineEntry[]) => entries.map((e) => e.id);

describe("the engines shown", () => {
  it("without several, only the own engine; the paired ones are kept", () => {
    const { registry, store } = fixture();
    expect(registry.several.value).toBe(false);
    expect(registry.allowsPairing()).toBe(false);
    expect(ids(registry.shown.value)).toEqual([OWN_ENGINE_ID]);
    expect(ids(registry.entries.value)).toEqual([OWN_ENGINE_ID, A.id, B.id]);
    expect(store.saves).toBe(0);
  });

  it("with several, every engine in the registry's order, and back again, storing nothing", () => {
    const { registry, store } = fixture();
    const seen: string[][] = [];
    registry.shown.subscribe((entries) => seen.push(ids(entries)));
    registry.allowSeveral(true);
    registry.allowSeveral(true);
    expect(registry.allowsPairing()).toBe(true);
    registry.allowSeveral(false);
    expect(seen).toEqual([[OWN_ENGINE_ID, A.id, B.id], [OWN_ENGINE_ID]]);
    expect(store.saves, "hiding is not removing").toBe(0);
    expect(store.contents?.engines.map((e) => e.id)).toEqual([A.id, B.id]);
  });

  it("follows the own engine's changes in both states, and hides what is paired while several are not allowed", () => {
    const { registry } = fixture();
    const before = registry.shown.value;
    registry.setOwnSocket("/tmp/own.sock");
    expect(registry.shown.value).not.toBe(before);
    expect(registry.shown.value[0]).toMatchObject({ kind: "own", socket: "/tmp/own.sock" });
    const shown = registry.shown.value;
    registry.upsert(pairedEngineInput({ id: "engine-c", spkiPin: "c3".repeat(32), addedAt: 3 }));
    expect(registry.shown.value, "a change of the hidden ones changes nothing shown").toBe(shown);
    expect(registry.engines.map((e) => e.id)).toEqual([A.id, B.id, "engine-c"]);
    registry.allowSeveral(true);
    expect(ids(registry.shown.value)).toEqual([OWN_ENGINE_ID, A.id, B.id, "engine-c"]);
    registry.remove(A.id);
    expect(ids(registry.shown.value)).toEqual([OWN_ENGINE_ID, B.id, "engine-c"]);
  });
});

/** A connection that only records what is done to it. */
function fakeConnection(id: string, log: string[]): HostConnection {
  return {
    session: new StateValue(null),
    state: new StateValue({ kind: "idle" }),
    isRunning: false,
    connect: () => log.push(`connect ${id}`),
    close: () => log.push(`close ${id}`),
    restart: () => log.push(`restart ${id}`),
    disconnect: () => log.push(`disconnect ${id}`),
    wakeUp: () => {},
    forwardsReady: () => {},
  } as unknown as HostConnection;
}

describe("the connections follow what is shown", () => {
  it("open only what enters and close only what leaves: the own engine's connection is never closed nor replaced", () => {
    const { registry } = fixture();
    const log: string[] = [];
    const connections = new EngineConnections(registry, (engine) => fakeConnection(engine.id, log));
    connections.start();
    const own = connections.get(OWN_ENGINE_ID);
    expect([...connections.connections.value.keys()]).toEqual([OWN_ENGINE_ID]);
    for (let round = 0; round < 3; round++) {
      registry.allowSeveral(true);
      expect([...connections.connections.value.keys()]).toEqual([OWN_ENGINE_ID, A.id, B.id]);
      registry.allowSeveral(false);
      expect([...connections.connections.value.keys()]).toEqual([OWN_ENGINE_ID]);
      expect(connections.get(OWN_ENGINE_ID)).toBe(own);
    }
    expect(log.filter((line) => line.endsWith(OWN_ENGINE_ID))).toEqual([`connect ${OWN_ENGINE_ID}`]);
    expect(log.filter((line) => line.startsWith("close"))).toEqual([`close ${A.id}`, `close ${B.id}`, `close ${A.id}`, `close ${B.id}`, `close ${A.id}`, `close ${B.id}`]);
    connections.stop();
  });
});

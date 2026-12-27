/* Android's `state/ClientStoreTest.kt`: `ClientState` over two engines; one drops and the other keeps its sessions. */
import type { EngineId, SessionEvent } from "@koe/koewire-client";
import { StateValue } from "@koe/koewire-client";
import { FakeHost, FakeLink, KoeWire, settle } from "@koe/testing";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ClientStore, type EngineLinkEntry, sessionRef } from "../src/index";

function host(engineId: string, sessions: Session[], seq = 0): FakeHost {
  const fake = new FakeHost(engineId);
  fake.sessions = sessions;
  fake.seq = seq;
  return fake;
}

describe("ClientStoreTest", () => {
  it("two engines, one drops and the other keeps its sessions", async () => {
    const linkA = new FakeLink(host("own", [KoeWire.session({ id: KoeWire.S1, name: "a-1" })], 10));
    const linkB = new FakeLink(host("engine-b", [KoeWire.session({ id: KoeWire.S2, name: "b-1" })], 20));
    const entries = new StateValue<readonly EngineLinkEntry[]>([
      { engineId: "own", name: "Este equipo", kind: "own", link: linkA },
      { engineId: "engine-b", name: "Portátil", kind: "remote", link: linkB },
    ]);
    const client = new ClientStore(entries);
    linkA.connect();
    const sessionB = linkB.connect();
    await settle();

    const both = client.state.value;
    expect(both.engines.map((engine) => engine.engineId)).toEqual(["own", "engine-b"]);
    expect(both.engines.map((engine) => engine.name)).toEqual(["Este equipo", "Portátil"]);
    expect(both.engines.map((engine) => engine.status)).toEqual(["connected", "connected"]);
    expect(both.session(sessionRef("own", KoeWire.S1))?.name).toBe("a-1");
    expect(both.session(sessionRef("engine-b", KoeWire.S2))?.name).toBe("b-1");
    // Same session id on another engine is another session.
    expect(both.session(sessionRef("engine-b", KoeWire.S1))).toBeUndefined();
    const viewB = both.engine("engine-b");
    const engineB = viewB?.state;

    linkA.drop();
    await settle();
    const dropped = client.state.value;
    expect(dropped.engine("own")?.status).toBe("unreachable");
    expect(dropped.engine("engine-b")?.status).toBe("connected");
    expect(dropped.engine("engine-b")?.state).toBe(engineB);
    // An engine that drops only changes its own part: the other's view is the very same.
    expect(dropped.engine("engine-b")).toBe(viewB);
    // The dropped engine's sessions stay, shown with its status.
    expect(dropped.session(sessionRef("own", KoeWire.S1))?.name).toBe("a-1");

    // The other engine goes on.
    sessionB.emit(KoeWire.patch(2, { activity: "working" }, { sessionId: KoeWire.S2 }));
    await settle();
    expect(client.state.value.session(sessionRef("engine-b", KoeWire.S2))?.activity).toBe("working");
    expect(client.state.value.engine("own")?.status).toBe("unreachable");

    // It comes back: its sessions again, and still only its part changed.
    const viewBWorking = client.state.value.engine("engine-b");
    linkA.connect();
    await settle();
    expect(client.state.value.engine("own")?.status).toBe("connected");
    expect(client.state.value.engine("engine-b")).toBe(viewBWorking);
  });

  it("an engine paired later gets its store and an unpaired one loses it", async () => {
    const linkA = new FakeLink(host("engine-a", [KoeWire.session()]));
    const linkB = new FakeLink(host("engine-b", [KoeWire.session({ id: KoeWire.S2 })]));
    const entryA: EngineLinkEntry = { engineId: "engine-a", name: "A", kind: undefined, link: linkA };
    const entryB: EngineLinkEntry = { engineId: "engine-b", name: "B", kind: undefined, link: linkB };
    const entries = new StateValue<readonly EngineLinkEntry[]>([entryA]);
    const client = new ClientStore(entries);
    await settle();
    expect(client.state.value.engines.length).toBe(1);
    const storeA = client.store("engine-a");

    entries.set([entryA, entryB]);
    linkB.connect();
    await settle();
    expect(client.state.value.engines.map((engine) => engine.engineId)).toEqual(["engine-a", "engine-b"]);
    expect(client.store("engine-a")).toBe(storeA);
    expect(client.engineStores.value.map((store) => store.engineId)).toEqual(["engine-a", "engine-b"]);

    // Renamed: the same store.
    entries.set([{ ...entryA, name: "A renamed" }, entryB]);
    await settle();
    expect(client.store("engine-a")).toBe(storeA);
    expect(client.state.value.engine("engine-a")?.name).toBe("A renamed");

    entries.set([entryB]);
    await settle();
    expect(client.store("engine-a")).toBeUndefined();
    expect(client.state.value.engines.map((engine) => engine.engineId)).toEqual(["engine-b"]);

    entries.set([]);
    await settle();
    expect(client.state.value.isEmpty).toBe(true);
  });

  it("the events of every engine come out by engine, also of one paired later", async () => {
    const linkA = new FakeLink(host("engine-a", [KoeWire.session()], 10));
    const linkB = new FakeLink(host("engine-b", [KoeWire.session({ id: KoeWire.S2 })], 10));
    const entryA: EngineLinkEntry = { engineId: "engine-a", name: "A", kind: undefined, link: linkA };
    const entries = new StateValue<readonly EngineLinkEntry[]>([entryA]);
    const client = new ClientStore(entries);
    const all: [EngineId, SessionEvent["kind"]][] = [];
    const onlyB: EngineId[] = [];
    client.onEvent("*", (engineId, event) => all.push([engineId, event.kind]));
    const stop = client.onEvent("engine-b", (engineId) => onlyB.push(engineId));

    linkA.connect().emit(KoeWire.patch(2, { activity: "working" }, { seq: 11 }));
    entries.set([entryA, { engineId: "engine-b", name: "B", kind: undefined, link: linkB }]);
    const sessionB = linkB.connect();
    sessionB.emit(KoeWire.patch(2, { activity: "working" }, { sessionId: KoeWire.S2, seq: 11 }));
    await settle();
    expect(all).toEqual([
      ["engine-a", "event"],
      ["engine-b", "event"],
    ]);
    expect(onlyB).toEqual(["engine-b"]);

    stop();
    sessionB.resynced(false);
    await settle();
    expect(all.at(-1)).toEqual(["engine-b", "resynced"]);
    expect(onlyB.length).toBe(1);
  });
});

/*
 * Android's `connection/engine/EngineRegistryTest.kt`, with the registry of the desktop app: the
 * own engine implicit and first, and the remote ones with their addresses in order.
 *
 * What differs from Android:
 * - the client identity lives in the Rust core and the registry never deletes it, so the identity half
 *   of `unpairing is per host, and the identity goes only with the last one`, and the cases `the
 *   identity stays while a pairing is under way` and `a pairing that starts while the last host is
 *   removed waits for the identity's deletion`, have no translation;
 * - the store is asynchronous: a change shows after the write and `saved()` waits for the file.
 */
import { describe, expect, it } from "vitest";
import {
  ConnectionError,
  EngineRegistry,
  type HostRemoved,
  InMemoryEngineStore,
  JsonEngineStore,
  OWN_ENGINE_ID,
  type PairedEngine,
  type TextFile,
  pairedEngine,
} from "../../src/index";
import { pairedEngineInput } from "../support";

/** A directory of the app's data, in memory. */
class FakeDirectory {
  readonly files = new Map<string, string>();

  file(name: string): TextFile {
    return {
      read: () => Promise.resolve(this.files.get(name) ?? null),
      write: (text) => {
        this.files.set(name, text);
        return Promise.resolve();
      },
      backup: () => {
        const text = this.files.get(name);
        if (text !== undefined) this.files.set(`${name}.corrupt`, text);
        return Promise.resolve();
      },
    };
  }
}

const registryOf = (...engines: Parameters<typeof pairedEngineInput>[0][]) =>
  EngineRegistry.load(new InMemoryEngineStore(engines.map((e) => pairedEngineInput(e))));

describe("EngineRegistryTest", () => {
  it("pairing a host again updates it without duplicating it", async () => {
    const registry = await registryOf();
    registry.upsert(pairedEngineInput({ addedAt: 1_000 }));
    await registry.setAppEndpoint("engine-1", { host: "dev-box.tailnet.ts.net", port: 8765 });
    const again = await registry.upsert(pairedEngineInput({ addedAt: 9_000, hosts: ["10.0.0.7"], deviceId: "device-2" })) as PairedEngine;
    expect(registry.engines).toHaveLength(1);
    expect(again.addedAt, "keeps when it was first added").toBe(1_000);
    expect(again.hosts).toEqual(["10.0.0.7"]);
    expect(again.deviceId).toBe("device-2");
    expect(registry.get("engine-1")).toBe(again);
  });

  it("the same pinned server under another id is the same host", async () => {
    const registry = await registryOf();
    registry.upsert(pairedEngineInput({ id: "old-id" }));
    registry.upsert(pairedEngineInput({ id: "new-id" }));
    expect(registry.engines.map((e) => e.id)).toEqual(["new-id"]);
    // Whatever the case of the pin.
    registry.upsert(pairedEngineInput({ id: "newer-id", pin: "AB".repeat(32) }));
    expect(registry.engines.map((e) => e.id)).toEqual(["newer-id"]);
  });

  it("unpairing is per host", async () => {
    const registry = await registryOf();
    registry.upsert(pairedEngineInput({ id: "engine", pin: "01".repeat(32) }));
    registry.upsert(pairedEngineInput({ id: "other", pin: "02".repeat(32) }));

    expect(await registry.remove("other", ConnectionError.unpaired("forgotten"))).toBe(true);
    expect(registry.engines.map((e) => e.id)).toEqual(["engine"]);
    expect(await registry.remove("other"), "already gone").toBe(false);
    expect(await registry.remove("engine", ConnectionError.unpaired("revoked"))).toBe(true);
    expect(registry.entries.value.map((e) => e.id), "the own engine stays").toEqual([OWN_ENGINE_ID]);
  });

  it("removals are published with their reason", async () => {
    const registry = await registryOf({});
    const seen: HostRemoved[] = [];
    registry.removed.subscribe((removed) => seen.push(removed));
    const reason = ConnectionError.unpaired("revoked");
    registry.remove("engine-1", reason);
    expect(seen).toHaveLength(1);
    expect(seen[0]?.engine.id).toBe("engine-1");
    expect(seen[0]?.reason).toBe(reason);
  });

  it("keeps each engine's colour as it says it: from welcome, from a change, and none from an engine without colours", async () => {
    const dir = new FakeDirectory();
    const registry = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    registry.upsert(pairedEngineInput());
    registry.markConnected("engine-1", 1, "Dev box", undefined, "teal");
    await registry.markConnected(OWN_ENGINE_ID, 2, "this-computer", "own-engine-id", "purple");
    expect(registry.get("engine-1")?.color).toBe("teal");
    expect(registry.own.color).toBe("purple");
    registry.setColor("engine-1", "mint");
    registry.setColor(OWN_ENGINE_ID, "brown");
    await registry.saved();
    const reloaded = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    expect(reloaded.get("engine-1")?.color).toBe("mint");
    expect(reloaded.own.color).toBe("brown");
    await reloaded.markConnected("engine-1", 3, "Dev box");
    expect(reloaded.get("engine-1")?.color, "an engine without colours shows none").toBeUndefined();
  });

  it("the JSON file keeps every field and survives a restart", async () => {
    const dir = new FakeDirectory();
    const registry = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    const engine = pairedEngineInput({ hosts: ["192.168.1.10", "dev-box.tailnet.ts.net"] });
    registry.upsert(engine);
    registry.markConnected("engine-1", 5_000, "Dev box");
    registry.markConnected(OWN_ENGINE_ID, 6_000, "this-computer", "own-engine-id");
    registry.setOwnSocket("/run/koe.sock");
    await registry.saved();

    const reloaded = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    expect(reloaded.engines).toEqual([pairedEngine({ ...engine, lastConnectedAt: 5_000, name: "Dev box" })]);
    expect(reloaded.own, "the socket is the supervisor's to say, not stored").toEqual({
      kind: "own",
      id: OWN_ENGINE_ID,
      engineId: "own-engine-id",
      name: "this-computer",
      lastConnectedAt: 6_000,
    });
    const text = dir.files.get(JsonEngineStore.FILE_NAME) ?? "";
    for (const field of ["version", "own", "engines", "id", "name", "hosts", "port", "spkiPin", "deviceId", "addedAt", "lastConnectedAt"]) {
      expect(text, `${field} missing in ${text}`).toContain(`"${field}"`);
    }
    expect(text).not.toContain("/run/koe.sock");
    expect([...dir.files.keys()]).toEqual([JsonEngineStore.FILE_NAME]);
  });

  it("an unreadable file is copied before replacement", async () => {
    const dir = new FakeDirectory();
    dir.files.set(JsonEngineStore.FILE_NAME, "{not json");
    const registry = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    expect(registry.engines).toEqual([]);
    expect(dir.files.get(JsonEngineStore.FILE_NAME)).toBe("{not json");
    await registry.markConnected(OWN_ENGINE_ID, 1);
    expect(dir.files.get(`${JsonEngineStore.FILE_NAME}.corrupt`)).toBe("{not json");
  });

  it("an engine of the file that is not valid is left out, and the rest stay", async () => {
    const dir = new FakeDirectory();
    const good = pairedEngine(pairedEngineInput());
    dir.files.set(JsonEngineStore.FILE_NAME, JSON.stringify({ version: 1, engines: [{ ...good, id: "bad", spkiPin: "abcd" }, good, { ...good, id: "twin" }] }));
    const registry = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    expect(registry.engines, "neither the bad pin nor the same pin twice").toEqual([{ ...good, routes: { ...good.routes, source: "legacy" } }]);
  });

  it("a host needs an address and a SHA-256 pin", async () => {
    expect(() => pairedEngine(pairedEngineInput({ hosts: [] })), "no host and no remote access address").toThrow();
    expect(() => pairedEngine(pairedEngineInput({ hosts: [" "] }))).toThrow();
    expect(() => pairedEngine(pairedEngineInput({ pin: "abcd" }))).toThrow();
    expect(() => pairedEngine(pairedEngineInput({ port: 70_000 }))).toThrow();
    expect(() => pairedEngine(pairedEngineInput({ id: OWN_ENGINE_ID }))).toThrow();
    expect(await (await registryOf()).setAppEndpoint("nobody", null)).toBeNull();
  });

  it("a remote access address is kept, and may stand in for the hosts", async () => {
    const tc = "tcomRhc2VydmVyX3B1YmxpYw";
    const dir = new FakeDirectory();
    const registry = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    await registry.upsert(pairedEngineInput({ hosts: [], tailcat: tc }));
    expect(registry.engines[0]?.tailcat).toBe(tc);
    // Pairing again with a link that has no address (remote access off there for now) keeps it.
    const again = await registry.upsert(pairedEngineInput({ hosts: ["10.0.0.7"] })) as PairedEngine;
    expect(again.tailcat).toBe(tc);
    expect(await registry.setTailcat("engine-1", "ef".repeat(32), "tcother")).toBeNull();
    expect((await registry.setTailcat("engine-1", again.spkiPin, "tcnew"))?.tailcat).toBe("tcnew");
    expect(await registry.setTailcat("engine-1", again.spkiPin, "bad/address"), "not an address").toBeNull();
    expect(await registry.setTailcat("nobody", again.spkiPin, "tcnew")).toBeNull();
    expect(registry.engines[0]?.tailcat).toBe("tcnew");
    await registry.saved();
    expect(dir.files.get(JsonEngineStore.FILE_NAME)).toContain(`"tailcat": "tcnew"`);
    const reloaded = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    expect(reloaded.engines[0]?.tailcat).toBe("tcnew");

    expect(() => pairedEngine(pairedEngineInput({ hosts: [], tailcat: "" }))).toThrow();
    expect(() => pairedEngine(pairedEngineInput({ tailcat: "a".repeat(1025) }))).toThrow();
    let error = "";
    try {
      pairedEngine(pairedEngineInput({ tailcat: "secret/address" }));
    } catch (e) {
      error = String(e);
    }
    expect(error, "the error does not show the address").not.toContain("secret");
  });

  it("a file from before remote access still reads, and a bad address drops only the address", async () => {
    const dir = new FakeDirectory();
    const old = { id: "engine-1", name: "dev-box", hosts: ["192.168.1.10"], port: 8765, spkiPin: "ab".repeat(32), addedAt: 1_000 };
    dir.files.set(JsonEngineStore.FILE_NAME, JSON.stringify({ version: 1, engines: [old, { ...old, id: "two", spkiPin: "cd".repeat(32), tailcat: "bad address" }] }));
    const registry = await EngineRegistry.load(new JsonEngineStore(dir.file(JsonEngineStore.FILE_NAME)));
    expect(registry.engines.map((e) => [e.id, e.tailcat])).toEqual([
      ["engine-1", undefined],
      ["two", undefined],
    ]);
  });

  it("the hosts are dialled in the registry's order", async () => {
    const registry = await registryOf({ hosts: ["192.168.1.10", "dev-box.ts.net"], port: 8767 });
    expect(registry.directRoutes("engine-1")).toEqual(["192.168.1.10", "dev-box.ts.net"].map(host => ({ host, port: 8767 })));
  });

  // --- The desktop app's own engine ------------------------------------

  it("the own engine is implicit and first, and is never removed", async () => {
    const registry = await registryOf({ id: "a", pin: "0a".repeat(32) }, { id: "b", pin: "0b".repeat(32) });
    expect(registry.entries.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID, "a", "b"]);
    expect(registry.own).toEqual({ kind: "own", id: OWN_ENGINE_ID });
    expect(await registry.remove(OWN_ENGINE_ID)).toBe(false);
    expect(registry.own.socket, "no socket yet").toBeUndefined();
    registry.setOwnSocket("/tmp/koe/engine.sock");
    expect(registry.own.socket).toBe("/tmp/koe/engine.sock");
    registry.upsert(pairedEngineInput({ id: "c", pin: "0c".repeat(32) }));
    expect(registry.entries.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID, "a", "b", "c"]);
  });

  it("a remote engine that is the own engine is not added, and one already paired leaves", async () => {
    const store = new InMemoryEngineStore([pairedEngineInput({ id: "same-engine" })]);
    const registry = await EngineRegistry.load(store);
    const removed: HostRemoved[] = [];
    registry.removed.subscribe((r) => removed.push(r));

    // The own engine says who it is: the remote entry with its engine_id is the same engine.
    registry.markConnected(OWN_ENGINE_ID, 1, "studio", "same-engine");
    expect(registry.entries.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID]);
    expect(removed.map((r) => [r.engine.id, r.reason])).toEqual([["same-engine", null]]);

    expect(await registry.upsert(pairedEngineInput({ id: "same-engine" }))).toBe(registry.own);
    expect(registry.engines).toEqual([]);
    await registry.saved();
    expect(store.contents).toEqual({ version: 2, own: { engineId: "same-engine", name: "studio", lastConnectedAt: 1 }, engines: [] });
  });

  it("a save that fails is told by saved, and the next change is saved", async () => {
    const store = new InMemoryEngineStore();
    const registry = await EngineRegistry.load(store);
    const save = store.save.bind(store);
    store.save = () => Promise.reject(new Error("disk full"));
    registry.upsert(pairedEngineInput());
    await expect(registry.saved()).rejects.toThrow("disk full");
    expect(registry.engines, "no uncommitted changes").toHaveLength(0);
    store.save = save;
    await registry.upsert(pairedEngineInput());
    registry.markConnected("engine-1", 9);
    await registry.saved();
    expect(store.contents?.engines[0]?.lastConnectedAt).toBe(9);
  });
});

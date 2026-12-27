import { EngineRegistry, JsonEngineStore, type TextFile } from "@koe/koewire-client";
import { expect, it, vi } from "vitest";
import { PlatformFiles, engineStoreOf } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

const pin = "ab".repeat(32);
const hosts = ["box.example", "remote.ts.net", "BOX.example", "2001:db8::1", "2001:db8:0::1"];
const own = { engineId: "local", name: "Mine", color: "red", lastConnectedAt: 8 };
const first = { id: "one", name: "One", color: "blue", lastConnectedAt: 10, addedAt: 2, deviceId: "device", hosts, port: 9000, spkiPin: pin, tailcat: "tcsecret" };
const second = { ...first, id: "two", hosts: [], spkiPin: "cd".repeat(32), tailcat: "tconly" };
const additional = { host: "remote.ts.net", port: 9010, kind: "additional" } as const;
const advertised = [additional, { ...additional, port: 9000 }, { host: "BOX", kind: "short_name", port: 9010 }] as const;
const file = "engines.json";

function fixture(engines: unknown[] = [first, second]) {
  const ipc = new FakePlatformIpc();
  const data = new PlatformFiles("data", ipc);
  const original = JSON.stringify({ version: 1, own, engines });
  ipc.roots.data.set(file, new TextEncoder().encode(original));
  const log = vi.fn();
  const open = () => EngineRegistry.load(engineStoreOf(data, log), log);
  return { open, original, ipc, data, log };
}

it("upgrades once, retaining hidden pairings until their own pinned advertisement replaces all old hosts", async () => {
  const { open, ipc } = fixture();
  let r = await open();
  const migrated = ipc.text("data", file);
  expect(migrated).toContain('"legacy"');
  r = await open();
  expect(ipc.text("data", file)).toBe(migrated);
  expect(r.own).toMatchObject(own);
  expect(r.hidden.value).toMatchObject([first, second]);
  expect(r.shown.value).toEqual([r.own]);
  expect(r.directRoutes("one")).toEqual([hosts[0], hosts[1], hosts[3]].map(host => ({ host, port: 9000 })));
  expect(r.directRoutes("two")).toEqual([]);
  await r.replaceAddresses("one", pin, undefined);
  await r.replaceAddresses("one", second.spkiPin, []);
  await r.replaceAddresses("one", pin, [additional, { ...additional, port: 0 }]);
  expect(ipc.text("data", file)).toBe(migrated);
  await r.replaceAddresses("one", pin, advertised);
  r = await open();
  expect(r.directRoutes("one")).toEqual(advertised);
  expect(r.engines[0]).toMatchObject({ port: 9000, tailcat: first.tailcat, deviceId: first.deviceId, spkiPin: pin });
  expect(r.engines[1]).toMatchObject(second);
  await r.replaceAddresses("one", pin, []);
  expect((await open()).directRoutes("one")).toEqual([]);
});

it("keeps all link hosts and a shadowed app endpoint separately, even across concurrent writes and withdrawal", async () => {
  const { open } = fixture([]);
  let r = await open();
  const { tailcat: _secret, ...link } = first;
  await r.upsert(link);
  expect((await open()).engines[0]?.routes).toMatchObject({ source: "link", rows: hosts.map(host => ({ host, port: 9000 })) });
  const app = { host: "REMOTE.ts.net", port: 9010 };
  await Promise.all([r.replaceAddresses("one", pin, advertised), r.setAppEndpoint("one", app), r.rename("one", "New")]);
  r = await open();
  expect(r.engines[0]?.name).toBe("New");
  expect(r.directRoutes("one")).toEqual(advertised);
  await r.replaceAddresses("one", pin, []);
  expect((await open()).directRoutes("one")).toEqual([app]);
  await r.setAppEndpoint("one", { ...app, port: 7 });
  await r.replaceAddresses("one", pin, advertised);
  expect(r.directRoutes("one")).toEqual([...advertised, { ...app, port: 7 }]);
  await r.setAppEndpoint("one", null);
  expect((await open()).directRoutes("one")).toEqual(advertised);
  await r.replaceAddresses("one", pin, []);
  r = await open();
  expect(r.engines).toHaveLength(1);
  expect(r.directRoutes("one")).toEqual([]);
});

it("backs up damaged neighbours privately without replacing an earlier recovery file or logging secrets", async () => {
  const { open, ipc, original, log } = fixture([{ ...first, spkiPin: "tcsecret" }, first, { ...second, id: " " }, second]);
  ipc.roots.data.set(file + ".corrupt", Uint8Array.of(255));
  expect((await open()).engines).toMatchObject([first, second]);
  expect(ipc.text("data", file + ".corrupt.1")).toBe(original);
  expect(ipc.roots.data.get(file + ".corrupt")).toEqual(Uint8Array.of(255));
  expect(JSON.stringify(log.mock.calls)).not.toContain("tcsecret");
  expect(ipc.roots.cache.size).toBe(0);
});

it("keeps the original and valid neighbours on backup or commit failure, and publishes only durable routes", async () => {
  const { data, ipc, original, open } = fixture([null, first]);
  const fail = vi.spyOn(data, "writeBytes").mockRejectedValueOnce(Error("backup"));
  expect((await open()).engines).toMatchObject([first]);
  expect(ipc.text("data", file)).toBe(original);
  fail.mockRestore();
  const source: TextFile = data.textFile(file);
  const write = vi.spyOn(source, "write").mockRejectedValueOnce(Error("disk"));
  const r = await EngineRegistry.load(new JsonEngineStore(source));
  expect(ipc.text("data", file)).toBe(original);
  const seen = vi.fn();
  r.entries.subscribe(seen);
  write.mockRejectedValueOnce(Error("disk"));
  await expect(r.replaceAddresses("one", pin, [])).rejects.toThrow("disk");
  expect(seen).not.toHaveBeenCalled();
  expect(r.engines[0]).toMatchObject(first);
  await r.replaceAddresses("one", pin, []);
  expect((await open()).directRoutes("one")).toEqual([]);
});

it("never downgrades a newer registry on own welcome", async () => {
  const { data, open } = fixture();
  const newer = JSON.stringify({ version: 99, engines: [first] });
  await data.writeText(file, newer);
  const r = await open();
  r.markConnected("own", 1);
  await expect(r.saved()).rejects.toThrow();
  expect(await data.readText(file)).toBe(newer);
});

it("keeps a truncated file byte for byte across restarts and the first subsequent write", async () => {
  const { open, ipc, log } = fixture();
  const truncated = new Uint8Array([...new TextEncoder().encode('{"version":1,"engines":[{"tailcat":"tcsecret'), 0xe2]);
  ipc.roots.data.set(file, truncated);
  expect((await open()).engines).toEqual([]);
  const r = await open();
  expect(ipc.roots.data.get(file)).toEqual(truncated);
  await r.markConnected("own", 1);
  expect(ipc.roots.data.get(file + ".corrupt")).toEqual(truncated);
  expect((await open()).own.lastConnectedAt).toBe(1);
  expect(JSON.stringify(log.mock.calls)).not.toContain("tcsecret");
});

it("consumes a first empty advertisement and never restores legacy hosts, even after a later withdrawal", async () => {
  const { open } = fixture();
  const r = await open();
  await r.replaceAddresses("one", pin, []);
  const again = await open();
  expect(again.engines[0]?.routes).toEqual({ version: 1, source: "engine", rows: [] });
  expect(again.get("one")).toMatchObject({ hosts: [], port: 9000, spkiPin: pin });
  await again.replaceAddresses("one", pin, advertised);
  await again.replaceAddresses("one", pin, []);
  expect((await open()).directRoutes("one")).toEqual([]);
});

it("serializes metadata behind a failed replacement and keeps a supervisor change during the write", async () => {
  const { data, open } = fixture();
  const r = await open();
  const write = vi.spyOn(data, "writeBytes");
  write.mockRejectedValueOnce(Error("disk"));
  const failed = r.replaceAddresses("one", pin, []);
  const rename = r.rename("one", "Updated");
  const welcome = r.markConnected("own", 9);
  r.setOwnSocket("synthetic-pipe");
  await expect(failed).rejects.toThrow("disk");
  await Promise.all([rename, welcome]);
  expect(r.own.socket).toBe("synthetic-pipe");
  const again = await open();
  expect(again.engines[0]).toMatchObject({ ...first, name: "Updated", routes: { source: "legacy" } });
  expect(again.own.socket).toBeUndefined();
});

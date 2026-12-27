import { EngineRegistry, JsonEngineStore } from "@koe/koewire-client";
import { FeatureStores } from "@koe/shell";
import { describe, expect, it } from "vitest";
import { DEFAULT_WINDOW_BUTTONS, PlatformError, PlatformFiles, WINDOW_CORNERS_EVENT, engineStoreOf, exitApp, systemInfo, windowCorners } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

const SPKI = "a".repeat(64);

describe("PlatformFiles", () => {
  it("reads null for a file that is not there, and what was written otherwise, in its root", async () => {
    const ipc = new FakePlatformIpc();
    const data = new PlatformFiles("data", ipc);
    expect(await data.readText("store/shell.json")).toBeNull();
    await data.writeText("store/shell.json", '{"a":1}');
    expect(await data.readText("store/shell.json")).toBe('{"a":1}');
    expect(ipc.text("data", "store/shell.json")).toBe('{"a":1}');
    expect(ipc.roots.cache.size).toBe(0);
    // The path travels percent-encoded in a header, the bytes as the raw body.
    const write = ipc.calls.find((c) => c.command === "plugin:koe-platform|write_file");
    expect(write?.headers).toEqual({ "koe-root": "data", "koe-path": "store%2Fshell.json" });
    expect(ArrayBuffer.isView(write?.args)).toBe(true);
  });

  it("keeps bytes as they are in the cache", async () => {
    const ipc = new FakePlatformIpc();
    const cache = new PlatformFiles("cache", ipc).asBytes();
    await cache.write("project-images/x.png", Uint8Array.of(0, 255, 7));
    expect(await cache.read("project-images/x.png")).toEqual(Uint8Array.of(0, 255, 7));
  });

  it("an error of the core other than a missing file is the caller's", async () => {
    const data = new PlatformFiles("data", new FakePlatformIpc());
    await expect(data.readText("../outside")).rejects.toEqual(new PlatformError("bad_path", "not a path of the app's files: ../outside"));
    await expect(data.writeText("/etc/passwd", "x")).rejects.toMatchObject({ kind: "bad_path" });
  });

  it("gives the features' stores their files (store/<featureId>.json)", async () => {
    const ipc = new FakePlatformIpc();
    const stores = await FeatureStores.open(new PlatformFiles("data", ipc).asText(), ["shell"]);
    stores.store("shell").set("sidebarWidth", 300);
    await stores.flush();
    expect(JSON.parse(ipc.text("data", "store/shell.json") ?? "")).toEqual({ sidebarWidth: 300 });
  });
});

describe("engines.json for the registry", () => {
  it("the registry is saved to engines.json of the app's data and read back on the next launch", async () => {
    const ipc = new FakePlatformIpc();
    const registry = await EngineRegistry.load(engineStoreOf(new PlatformFiles("data", ipc)));
    registry.upsert({ id: "engine-b", name: "Servidor", hosts: ["10.0.0.2"], port: 8443, spkiPin: SPKI, addedAt: 1 });
    await registry.saved();
    expect(JSON.parse(ipc.text("data", JsonEngineStore.FILE_NAME) ?? "")).toMatchObject({ version: 2, engines: [{ id: "engine-b", spkiPin: SPKI }] });

    const again = await EngineRegistry.load(engineStoreOf(new PlatformFiles("data", ipc)));
    expect(again.entries.value.map((e) => e.id)).toEqual(["own", "engine-b"]);
  });

  it("a file that cannot be read is backed up before replacement, and the app starts without remotes", async () => {
    const ipc = new FakePlatformIpc();
    ipc.roots.data.set(JsonEngineStore.FILE_NAME, new TextEncoder().encode("{ not json"));
    const registry = await EngineRegistry.load(engineStoreOf(new PlatformFiles("data", ipc)));
    expect(registry.engines).toEqual([]);
    expect(ipc.text("data", "engines.json")).toBe("{ not json");
    await registry.markConnected("own", 1);
    expect(ipc.text("data", "engines.json.corrupt")).toBe("{ not json");
  });
});

describe("systemInfo", () => {
  it("takes the OS and the language from the core", async () => {
    const ipc = new FakePlatformIpc();
    expect(await systemInfo(ipc)).toEqual({
      os: "linux",
      language: "es",
      locale: "es_ES.UTF-8",
      hostname: "dev-laptop",
      windowEffect: "none",
      windowButtons: { left: [], right: ["close"] },
      windowResizeEdges: false,
    });
    ipc.system = { os: "macos", language: "en", locale: "fr-FR", windowEffect: "vibrancy", windowButtons: null, windowResizeEdges: false };
    expect(await systemInfo(ipc)).toEqual({
      os: "macos",
      language: "en",
      locale: "fr-FR",
      hostname: "",
      windowEffect: "vibrancy",
      windowButtons: null,
      windowResizeEdges: false,
    });
  });

  it("takes the window chrome from the core", async () => {
    const ipc = new FakePlatformIpc();
    ipc.system = { os: "windows", language: "en", windowEffect: "mica", windowButtons: { left: [], right: ["minimize", "maximize", "close"] }, windowResizeEdges: true };
    expect(await systemInfo(ipc)).toMatchObject({
      windowEffect: "mica",
      windowButtons: { left: [], right: ["minimize", "maximize", "close"] },
      windowResizeEdges: true,
    });
    // GNOME's layout as the core read it, both sides; what is not a button is left out.
    ipc.system = { os: "linux", language: "en", windowEffect: "none", windowButtons: { left: ["close", "appmenu"], right: ["minimize"] } };
    expect(await systemInfo(ipc)).toMatchObject({ windowButtons: { left: ["close"], right: ["minimize"] } });
    // A layout without buttons is kept.
    ipc.system = { os: "linux", language: "en", windowEffect: "none", windowButtons: { left: [], right: [] } };
    expect(await systemInfo(ipc)).toMatchObject({ windowButtons: { left: [], right: [] } });
  });

  it("an answer without the chrome (an older core) has no effect, and the buttons of its system", async () => {
    const ipc = new FakePlatformIpc();
    ipc.system = { os: "linux", language: "en", windowEffect: "glass" };
    expect(await systemInfo(ipc)).toMatchObject({ windowEffect: "none", windowButtons: DEFAULT_WINDOW_BUTTONS, windowResizeEdges: false });
    ipc.system = { os: "macos", language: "en", windowButtons: { left: "close" } };
    expect(await systemInfo(ipc)).toMatchObject({ windowEffect: "none", windowButtons: null, windowResizeEdges: false });
    // Only Windows draws its own resize edges.
    ipc.system = { os: "windows", language: "en" };
    expect(await systemInfo(ipc)).toMatchObject({ windowResizeEdges: true });
  });

  it("quits through the core", async () => {
    const ipc = new FakePlatformIpc();
    await exitApp(ipc);
    expect(ipc.exits).toBe(1);
  });

  it("without the core (a page outside the app) falls back on the page's guess", async () => {
    const ipc = new FakePlatformIpc();
    ipc.invoke = () => Promise.reject(new Error("no core"));
    const info = await systemInfo(ipc);
    expect(["linux", "macos", "windows"]).toContain(info.os);
    expect(["es", "en"]).toContain(info.language);
    expect(info.windowEffect).toBe("none");
    expect(info.windowButtons).toEqual(info.os === "macos" ? null : DEFAULT_WINDOW_BUTTONS);
  });
});

describe("windowCorners", () => {
  it("reads the radius of the window's corners from the core, and follows its changes", async () => {
    const ipc = new FakePlatformIpc();
    const corners = windowCorners(ipc);
    expect(await corners.radius()).toBe(12);
    expect(ipc.calls.map((call) => call.command)).toEqual(["plugin:koe-platform|window_corners"]);

    const heard: number[] = [];
    const stop = corners.onChange((radius) => heard.push(radius));
    await Promise.resolve();
    ipc.emit(WINDOW_CORNERS_EVENT, 0);
    ipc.emit(WINDOW_CORNERS_EVENT, 12);
    stop();
    ipc.emit(WINDOW_CORNERS_EVENT, 0);
    expect(heard).toEqual([0, 12]);
  });

  it("is square for anything but a positive radius, and without a core", async () => {
    const ipc = new FakePlatformIpc();
    for (const answer of [0, -4, "12", null, Number.NaN]) {
      ipc.cornerRadius = answer;
      expect(await windowCorners(ipc).radius(), String(answer)).toBe(0);
    }
    const heard: number[] = [];
    windowCorners(ipc).onChange((radius) => heard.push(radius));
    await Promise.resolve();
    ipc.emit(WINDOW_CORNERS_EVENT, "8");
    expect(heard).toEqual([0]);
    ipc.invoke = () => Promise.reject(new Error("no core"));
    expect(await windowCorners(ipc).radius()).toBe(0);
  });
});

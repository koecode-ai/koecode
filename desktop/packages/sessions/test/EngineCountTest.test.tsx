/*
 * The engines that count (the iPhone's `HostConnections.listedEngineIds`): with one engine, or with a second one
 * that never connected and lists nothing, nothing in the window tells engines apart (no engine header, no engine
 * label in «Lo que te espera» or on a notice); once the second one connects, all of them appear at once, and they go at
 * once when it is removed. Koe's bands at the foot name their engine whatever the count: they say
 * where each Koe lives.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import { act, cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_REMOTE, P_WEB, REMOTE, SHARED, S_WEB, all, mount, twoEngines } from "../../shell/test/support";
import { sessionsFeature } from "../src/index";
import { koeSession } from "../src/testing";
import { OWN_KOE, REMOTE_KOE, addKoe, installKoe } from "./koeRig";

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

const notice = (text: string) => KoeWire.event({ type: "engine.notice", level: "info", message: { code: "unknown_code", text } });


/**
 * Two engines with Koe on the own one, each with one row in «Lo que te espera»; the remote one connected only when
 * `connectRemote`.
 */
async function rig(connectRemote: boolean): Promise<{ m: Mounted }> {
  const engines = await twoEngines({ connectRemote: false });
  const own = installKoe(engines.own, { newKoeId: OWN_KOE });
  installKoe(engines.remote, { newKoeId: REMOTE_KOE });
  engines.own.host.waiting = [KoeWireFixtures.alert("T1dO", { reason: "question", sessionId: S_WEB, projectId: P_WEB })];
  engines.remote.host.waiting = [KoeWireFixtures.alert("UkVNT1RF", { reason: "permission", sessionId: SHARED, projectId: P_REMOTE })];
  if (connectRemote) engines.remote.link.connect({ transport: "tcp" });
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  await addKoe(m, own, koeSession(OWN_KOE));
  return { m };
}

/** Everything in the window that names or heads an engine to tell it from another. */
function engineMarks(m: Mounted): Record<string, number> {
  return {
    headers: all(m.container, ".koe-engine-header").length,
    noticeSources: all(m.container, ".koe-notice-source").length,
    inboxEngines: all(m.container, ".koe-inbox-engine").length,
  };
}

const NONE = { headers: 0, noticeSources: 0, inboxEngines: 0 };

/** How many Koes' bands at the foot name their engine: every one, with one engine or several. */
const bandNames = (m: Mounted): number => all(m.container, ".koe-sidebar-pinned .koe-band-engine").length;

async function showNotice(m: Mounted, text: string): Promise<void> {
  act(() => m.engines.own.link.current.emit(notice(text)));
  await m.settle();
}

async function showList(m: Mounted, list: "projects" | "active" | "inbox"): Promise<void> {
  act(() => m.app.navigation.setSidebarList(list));
  await m.settle();
}

describe("the engines that count", () => {
  it("with one connected engine, nothing names an engine in any list or notice; Koe's band says where it lives", async () => {
    const { m } = await rig(true);
    act(() => m.engines.entries.set(m.engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID)));
    await m.settle();
    await showNotice(m, "Hello");
    for (const list of ["projects", "active", "inbox"] as const) {
      await showList(m, list);
      expect(engineMarks(m), list).toEqual(NONE);
      expect(bandNames(m), list).toBe(1);
    }
  });

  it("a second engine that never connected and lists nothing does not count; once it connects, every mark appears at once", async () => {
    const { m } = await rig(false);
    expect(m.app.client.state.value.listedEngines.map((engine) => engine.engineId)).toEqual([OWN_ENGINE_ID]);
    await showNotice(m, "Hello");
    for (const list of ["projects", "active", "inbox"] as const) {
      await showList(m, list);
      expect(engineMarks(m), list).toEqual(NONE);
    }
    // Its group paints nothing in the lists.
    await showList(m, "projects");
    expect(all(m.container, ".koe-engine-group").map((group) => group.dataset["engineId"])).toEqual([OWN_ENGINE_ID]);

    act(() => void m.engines.remote.link.connect({ transport: "tcp" }));
    await m.settle();
    expect(m.app.client.state.value.listsSeveralEngines).toBe(true);
    expect(all(m.container, ".koe-engine-group").map((group) => group.dataset["engineId"])).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(all(m.container, ".koe-engine-header")).toHaveLength(2);
    expect(bandNames(m)).toBe(2);
    expect(all(m.container, ".koe-notice-source")).toHaveLength(1);
    await showNotice(m, "Again");
    expect(all(m.container, ".koe-notice-source").length).toBeGreaterThan(0);
    await showList(m, "inbox");
    expect(all(m.container, ".koe-inbox-engine").length).toBeGreaterThan(0);
  });

  it("with two engines that count, removing one takes every mark away at once", async () => {
    const { m } = await rig(true);
    await showNotice(m, "Hello");
    expect(engineMarks(m)).toMatchObject({ headers: 2, noticeSources: 1 });
    expect(bandNames(m)).toBe(2);
    act(() => m.engines.entries.set(m.engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID)));
    await m.settle();
    expect(engineMarks(m)).toEqual(NONE);
    expect(bandNames(m)).toBe(1);
    await showList(m, "inbox");
    expect(engineMarks(m)).toEqual(NONE);
  });
});

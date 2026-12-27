/*
 * The sessions feature's lists with several engines, as the Mac's sidebar: no engine filter; every engine's
 * Koe pinned at the foot, this computer's first, each with its engine under «Koe»; «Lo que te espera» with every
 * engine's rows, each with its engine.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { KoeWireFixtures } from "@koe/testing";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_REMOTE, P_WEB, REMOTE, SHARED, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { sessionsFeature } from "../src/index";
import { type KoeEngineDouble, koeSession } from "../src/testing";
import { OWN_KOE, REMOTE_KOE, addKoe, installKoe } from "./koeRig";

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});


/** Two connected engines, each with one row in «Lo que te espera»; this computer's with its Koe, the other without yet. */
async function rig(): Promise<{ m: Mounted; remote: KoeEngineDouble }> {
  const engines = await twoEngines({ connectRemote: false });
  const own = installKoe(engines.own, { newKoeId: OWN_KOE });
  const remote = installKoe(engines.remote, { newKoeId: REMOTE_KOE });
  engines.own.host.waiting = [KoeWireFixtures.alert("T1dO", { reason: "question", sessionId: S_WEB, projectId: P_WEB })];
  engines.remote.host.waiting = [KoeWireFixtures.alert("UkVNT1RF", { reason: "permission", sessionId: SHARED, projectId: P_REMOTE })];
  engines.remote.link.connect({ transport: "tcp" });
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  await addKoe(m, own, koeSession(OWN_KOE));
  return { m, remote };
}

async function showList(m: Mounted, list: "projects" | "active" | "inbox"): Promise<void> {
  act(() => m.app.navigation.setSidebarList(list));
  await m.settle();
}

const pinnedBands = (m: Mounted): (string | undefined)[] => all(m.container, ".koe-sidebar-pinned .koe-band").map((band) => band.dataset["engine"]);
const groupBands = (m: Mounted): (string | undefined)[] => all(m.container, ".koe-sidebar-groups .koe-band").map((band) => band.dataset["engine"]);

describe("several engines in the sessions' lists", () => {
  it("every engine's Koe is pinned at the foot, this computer's first, each with its engine under «Koe», in every list", async () => {
    const { m, remote } = await rig();
    for (const list of ["projects", "active", "inbox"] as const) {
      await showList(m, list);
      expect(pinnedBands(m), `${list}: the capable remote engine offers to create Koe`).toEqual([OWN_ENGINE_ID, REMOTE]);
      expect(groupBands(m), list).toEqual([]);
    }
    await addKoe(m, remote, koeSession(REMOTE_KOE, { status: "stopped" }));
    await showList(m, "active");
    expect(pinnedBands(m), "stopped too").toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(textsOf(m.container, ".koe-sidebar-pinned .koe-band-engine")).toEqual(["Este equipo", "Servidor"]);

    // Pressing it opens that engine's Koe.
    fireEvent.click(one(m.container, `.koe-sidebar-pinned .koe-band[data-engine="${REMOTE}"]`));
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual({ engineId: REMOTE, sessionId: REMOTE_KOE });
  });

  it("no engine filter: «Lo que te espera» holds every engine's rows, each with its engine", async () => {
    const { m } = await rig();
    await showList(m, "inbox");
    expect(m.container.querySelector(".koe-engine-filter, [data-engine-filter]")).toBeNull();
    expect([...new Set(all(m.container, ".koe-waiting [data-engine]").map((row) => row.dataset["engine"]))].sort()).toEqual([OWN_ENGINE_ID, REMOTE].sort());
    expect(all(m.container, ".koe-inbox-engine").length).toBeGreaterThan(0);
  });
});

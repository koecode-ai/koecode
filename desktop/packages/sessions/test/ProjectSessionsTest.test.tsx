/*
 * The project's Sesiones tab: a project with three sessions, one of them its main
 * one (`main_session_id`, `is_orchestrator`), listed main first with «Principal», each with its dot, name, folder
 * and state in words; how many run; pressing one opens it; «Nueva sesión» opens the form with this engine and this
 * project chosen. A session without a project has no such tab. Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import type { Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_APP, P_WEB, REMOTE, S_LOOSE, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { projectSessionsTab, sessionsFeature } from "../src/index";

/** The tab is not registered in the app (hidden, as on the Mac); its code is kept, and tested with it registered. */
const withSessionsTab = { ...sessionsFeature, tabs: [...(sessionsFeature.tabs ?? []), projectSessionsTab] };
import { selectValue } from "./selects";

afterEach(cleanup);

const es = createTexts("es").t;

const MAIN = "e0000000-0000-4000-8000-000000000001";
const TESTS = "e0000000-0000-4000-8000-000000000002";
const DOCS = "e0000000-0000-4000-8000-000000000003";
const KOE = "e0000000-0000-4000-8000-00000000000f";

/** «koecode app» with three sessions listed out of order, its main one in the middle; Koe in it too, apart. */
async function mounted(): Promise<Mounted> {
  const e = await twoEngines();
  e.own.host.projects = [
    { ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), mainSessionId: MAIN, rootDirectory: "/home/ana/koecode" },
    KoeWireFixtures.project(P_WEB, { name: "web" }),
  ];
  e.own.host.sessions = [
    KoeWireFixtures.session(TESTS, { name: "app tests", projectId: P_APP, sortOrder: 0, status: "stopped", path: "~/koecode/tests" }),
    { ...KoeWireFixtures.session(MAIN, { name: "app main", projectId: P_APP, sortOrder: 1, path: "~/koecode" }), isOrchestrator: true },
    KoeWireFixtures.session(DOCS, { name: "app docs", projectId: P_APP, sortOrder: 2, activity: "working", path: "~/koecode/docs" }),
    { ...KoeWireFixtures.session(KOE, { name: "Koe", projectId: P_APP, sortOrder: 3 }), role: "orchestrator" },
    KoeWireFixtures.session(S_LOOSE, { name: "scratch", sortOrder: 4 }),
  ];
  e.own.store.reload();
  const m = await mount({ features: [withSessionsTab], engines: e });
  await m.settle();
  return m;
}

async function openTab(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
  fireEvent.click(one(m.container, '.koe-session-rail [data-tab="sessions"]'));
  await m.settle();
}

const tab = (m: Mounted): HTMLElement => one(m.container, ".koe-project-sessions");
const rows = (m: Mounted): HTMLElement[] => all(tab(m), ".koe-project-session-row");

describe("ProjectSessionsTest", () => {
  it("lists the project's sessions, the main one first with «Principal», each with its dot, name, folder and state", async () => {
    const m = await mounted();
    await openTab(m, sessionRef(OWN_ENGINE_ID, DOCS));
    expect(tab(m).dataset.projectId).toBe(P_APP);
    expect(rows(m).map((row) => row.dataset.ref)).toEqual([MAIN, TESTS, DOCS].map((id) => refKey(sessionRef(OWN_ENGINE_ID, id))));
    expect(textsOf(tab(m), ".koe-project-session-name")).toEqual(["app main", "app tests", "app docs"]);
    expect(textsOf(tab(m), ".koe-main-badge")).toEqual([es("main_session_badge")]);
    expect(rows(m)[0]?.dataset.main).toBe("true");
    expect(textsOf(tab(m), ".koe-project-session-path")).toEqual(["~/koecode", "~/koecode/tests", "~/koecode/docs"]);
    expect(textsOf(tab(m), ".koe-project-session-status")).toEqual([es("ready"), es("process_state_stopped"), es("processing")]);
    // A stopped session's dot is gray; a running one's has its state's colour.
    expect(rows(m).map((row) => one(row, ".koe-ui-status-dot").dataset.color)).toEqual(["green", "gray", "blue"]);
    // Two of three run.
    expect(textsOf(tab(m), ".koe-project-sessions-running")).toEqual([es("project_sessions_running", 2)]);
  });

  it("follows the engine: a session that stops changes its row and the count", async () => {
    const m = await mounted();
    await openTab(m, sessionRef(OWN_ENGINE_ID, MAIN));
    act(() => m.engines.own.link.current.emit(KoeWire.upsert({ ...KoeWireFixtures.session(DOCS, { name: "app docs", projectId: P_APP, sortOrder: 2, status: "stopped", path: "~/koecode/docs", rev: 2 }) } as Session)));
    await m.settle();
    expect(textsOf(tab(m), ".koe-project-sessions-running")).toEqual([es("project_sessions_running", 1)]);
    expect(textsOf(tab(m), ".koe-project-session-status")[2]).toBe(es("process_state_stopped"));
  });

  it("pressing a session opens it", async () => {
    const m = await mounted();
    await openTab(m, sessionRef(OWN_ENGINE_ID, MAIN));
    fireEvent.click(rows(m)[1]!);
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, TESTS));
  });

  it("«Nueva sesión» opens the form with this engine and this project chosen", async () => {
    const m = await mounted();
    // The remote engine's project, so neither is the form's first choice by chance.
    await openTab(m, sessionRef(REMOTE, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"));
    fireEvent.click(one(tab(m), '[data-action="new-session"]'));
    await m.settle();
    const form = one(document.body, ".koe-new-session");
    expect(selectValue(one(form, '[data-field="engine"]'))).toBe(REMOTE);
    // Its folder is the project's: the form says which (there is no project picker).
    expect(textsOf(form, ".koe-form-note")).toContain(es("new_session_in_project", "backend"));
  });

  it("the app does not register the Sesiones tab: the sidebar lists the project's sessions", async () => {
    expect((sessionsFeature.tabs ?? []).map((tab) => tab.id)).not.toContain("sessions");
    const e = await twoEngines();
    e.own.host.projects = [KoeWireFixtures.project(P_APP, { name: "koecode app" })];
    e.own.host.sessions = [KoeWireFixtures.session(MAIN, { name: "app main", projectId: P_APP })];
    e.own.store.reload();
    const m = await mount({ features: [sessionsFeature], engines: e });
    await m.settle();
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, MAIN)));
    await m.settle();
    expect(m.container.querySelector('.koe-session-rail [data-tab="agent"]')).not.toBeNull();
    expect(m.container.querySelector('.koe-session-rail [data-tab="sessions"]')).toBeNull();
  });

  it("a session without a project has no Sesiones tab", async () => {
    const m = await mounted();
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, S_LOOSE)));
    await m.settle();
    expect(m.container.querySelector('.koe-session-rail [data-tab="agent"]')).not.toBeNull();
    expect(m.container.querySelector('.koe-session-rail [data-tab="sessions"]')).toBeNull();
  });
});

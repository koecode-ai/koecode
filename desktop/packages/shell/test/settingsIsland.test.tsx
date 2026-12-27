/*
 * The island of Settings over the centre (window/SettingsIsland.tsx), with the window mounted: the breadcrumbs, the
 * back button with its name and its help, and the stack's menu of holding it down or a right click.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { KoeWireFixtures } from "@koe/testing";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type SettingsCategory, SETTINGS_CATEGORY_TITLES, type WindowChrome } from "../src/index";
import { type Mounted, REMOTE, S_APP_2, all, feature, mount, one, twoEngines } from "./support";

afterEach(cleanup);

const GNOME: WindowChrome = { os: "linux", effect: "none", buttons: { left: [], right: ["minimize", "maximize", "close"] } };
const WINDOWS: WindowChrome = { os: "windows", effect: "none", buttons: { left: [], right: ["minimize", "maximize", "close"] } };
const KOE = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee";
const SESSION = sessionRef(OWN_ENGINE_ID, S_APP_2);

const CATEGORIES: readonly SettingsCategory[] = ["general", "engines", "agent"];
const sections = feature("test", {
  settingsSections: CATEGORIES.map((category) => ({ id: `test.${category}`, category, order: 10, title: SETTINGS_CATEGORY_TITLES[category], scope: "app" as const, render: () => <p>{category}</p> })),
});

async function open(windowChrome: WindowChrome = GNOME): Promise<Mounted> {
  const engines = await twoEngines();
  engines.own.host.sessions = [...engines.own.host.sessions, { ...KoeWireFixtures.session(KOE, { name: "Koe" }), role: "orchestrator" }];
  engines.own.link.drop();
  engines.own.link.connect();
  const m = await mount({ features: [sections], windowChrome, engines });
  await m.settle();
  act(() => m.app.navigation.select(SESSION));
  return m;
}

const strip = (m: Mounted) => one(m.container, ".koe-window-main > .koe-window-strip");
const back = (m: Mounted) => strip(m).querySelector<HTMLElement>('[data-action="back"]');
/** Each breadcrumb: its text, whether it is a button, and whether it is the page shown. */
const crumbs = (m: Mounted) => all(strip(m), "[data-crumb]").map((crumb) => [crumb.textContent, crumb.tagName === "BUTTON", crumb.getAttribute("aria-current") === "page"]);
const stack = (m: Mounted) => m.app.navigation.state.value.settings.map((entry) => entry.id);
const press = (element: HTMLElement | null) => {
  if (element === null) throw new Error("nothing to press");
  fireEvent.click(element);
};
const category = (m: Mounted, id: SettingsCategory) => one(m.container, `[data-settings-sidebar] [data-category="${id}"]`);

describe("the breadcrumbs", () => {
  it("«Ajustes › Motores» on a section: neither is pressed, the last one is where you are", async () => {
    const m = await open();
    act(() => m.app.navigation.openSettings());
    press(category(m, "engines"));
    expect(crumbs(m)).toEqual([["Ajustes", false, false], ["Motores", false, true]]);
    expect(one(strip(m), '[data-island="title"] svg').dataset["icon"]).toBe("gearshape");
  });

  it("an engine's page from the list: its section goes up to the list", async () => {
    const m = await open();
    act(() => m.app.navigation.openSettings("engines"));
    act(() => m.app.navigation.openEnginePage(REMOTE));
    expect(crumbs(m)).toEqual([["Ajustes", false, false], ["Motores", true, false], ["Servidor", false, true]]);
    press(strip(m).querySelector("button[data-crumb]"));
    expect(stack(m)).toEqual(["engines"]);
    expect(m.app.navigation.state.value.selected).toEqual(SESSION);
  });

  it("an engine's page from a link has its section too, and pressing it swaps the page for the list", async () => {
    const m = await open();
    act(() => m.app.navigation.openEnginePage(REMOTE));
    expect(crumbs(m)).toEqual([["Ajustes", false, false], ["Motores", true, false], ["Servidor", false, true]]);
    press(strip(m).querySelector("button[data-crumb]"));
    expect(stack(m)).toEqual(["engines"]);
    press(back(m));
    expect(stack(m)).toEqual([]);
  });

  it("an engine nobody knows any more is «Motor»", async () => {
    const m = await open();
    act(() => m.app.navigation.openEnginePage("gone"));
    expect(crumbs(m).at(-1)).toEqual(["Motor", false, true]);
  });
});

describe("the back button", () => {
  it("says where it leads: the session, Koe, the home or the section under the page; with the system's key", async () => {
    for (const chrome of [GNOME, WINDOWS]) {
      const m = await open(chrome);
      const said = () => [back(m)?.getAttribute("aria-label"), back(m)?.getAttribute("title")];
      act(() => m.app.navigation.openSettings());
      expect(said()).toEqual(["Volver a app tests", "Volver a app tests (Esc o Alt+←)"]);
      act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, KOE)));
      act(() => m.app.navigation.openSettings("engines"));
      expect(said()).toEqual(["Volver a Koe", "Volver a Koe (Esc o Alt+←)"]);
      act(() => m.app.navigation.openEnginePage(REMOTE));
      expect(said()).toEqual(["Volver a Motores", "Volver a Motores (Esc o Alt+←)"]);
      act(() => m.app.navigation.select(null));
      act(() => m.app.navigation.openSettings());
      expect(said()).toEqual(["Volver a Inicio", "Volver a Inicio (Esc o Alt+←)"]);
      cleanup();
    }
  });

  it("is first in the island, and not there on a session nor on the home", async () => {
    const m = await open();
    expect(back(m)).toBeNull();
    act(() => m.app.navigation.select(null));
    expect(back(m)).toBeNull();
    act(() => m.app.navigation.openSettings());
    expect(all(strip(m), "[data-island]").map((island) => island.dataset["island"])).toEqual(["back", "title"]);
  });

  it("a press goes back one level: the page, the section, the session that was open", async () => {
    const m = await open();
    press(one(m.container, '.koe-sidebar-footer [data-action="settings"]'));
    press(category(m, "engines"));
    act(() => m.app.navigation.openEnginePage(REMOTE));
    press(back(m));
    expect(stack(m)).toEqual(["engines"]);
    press(back(m));
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("sessions");
    expect(m.app.navigation.state.value.selected).toEqual(SESSION);
  });
});

describe("the stack's menu", () => {
  beforeEach(() => void vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] }));
  afterEach(() => void vi.useRealTimers());

  const onAPage = async (): Promise<Mounted> => {
    vi.useRealTimers();
    const m = await open();
    act(() => m.app.navigation.openSettings("engines"));
    act(() => m.app.navigation.openEnginePage(REMOTE));
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    return m;
  };
  const items = () => all(document.body, '.koe-ui-menu [role="menuitem"]');
  const texts = () => items().map((item) => item.querySelector(".koe-ui-menu-label")?.textContent);
  const down = (m: Mounted) => act(() => void fireEvent.pointerDown(back(m)!, { button: 0 }));
  const wait = (ms: number) => act(() => void vi.advanceTimersByTime(ms));
  /** Lets go of the button: the pointer comes up, then the click the browser makes of it. */
  const up = (m: Mounted) => {
    fireEvent.pointerUp(back(m)!, { button: 0 });
    fireEvent.click(back(m)!);
  };

  it("holding the button shows the places below, the nearest first; letting go does not also go back", async () => {
    const m = await onAPage();
    down(m);
    wait(400);
    expect(items()).toEqual([]);
    wait(200);
    expect(texts()).toEqual(["Motores", "app tests"]);
    up(m);
    expect(stack(m)).toEqual(["engines", REMOTE]);
    expect(texts(), "still open, to choose from").toEqual(["Motores", "app tests"]);
    // Chosen, the base is left alone.
    fireEvent.click(items()[1]!);
    expect(stack(m)).toEqual([]);
    expect(m.app.navigation.state.value.selected).toEqual(SESSION);
    expect(items()).toEqual([]);
  });

  it("a right click shows it at once; its first place is one level back", async () => {
    const m = await onAPage();
    fireEvent.pointerDown(back(m)!, { button: 2 });
    fireEvent.contextMenu(back(m)!, { clientX: 10, clientY: 10 });
    expect(texts()).toEqual(["Motores", "app tests"]);
    wait(1000);
    fireEvent.click(items()[0]!);
    expect(stack(m)).toEqual(["engines"]);
  });

  it("a short press goes back and opens nothing, also after the time of a hold", async () => {
    const m = await onAPage();
    down(m);
    wait(200);
    up(m);
    wait(1000);
    expect(stack(m)).toEqual(["engines"]);
    expect(items()).toEqual([]);
    // The press that showed the menu does not eat the next one, from the pointer or the keyboard.
    down(m);
    wait(600);
    fireEvent.pointerLeave(back(m)!);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(stack(m), "the menu took Escape").toEqual(["engines"]);
    expect(items()).toEqual([]);
    fireEvent.keyDown(back(m)!, { key: "Enter" });
    fireEvent.click(back(m)!);
    expect(stack(m)).toEqual([]);
  });
});

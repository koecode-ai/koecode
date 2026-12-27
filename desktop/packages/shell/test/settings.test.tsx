// Settings and the welcome.
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { sessionRef } from "@koe/state";
import { useEffect } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { type EngineSupervisor, FormGroup, MemoryFiles, type OnboardingStep, OwnEngineStatusRow, type OwnEngineStatus, SETTINGS_CATEGORY_GUIDE_PAGES, SETTINGS_CATEGORY_ICONS, Slot, type TextKey, WELCOME_COMPLETED_KEY, type WindowChrome, menuModel, openContextMenu } from "../src/index";
import { REMOTE, S_APP_2, S_WEB, all, feature, mount, one, textsOf, twoEngines } from "./support";
import { optionsOf, pickOption, selectValue } from "./selects";

afterEach(cleanup);

const engineSection = () =>
  feature(
    "test",
    {
      settingsSections: [
        { id: "test.general", category: "general", order: 10, title: "test_files" as TextKey, scope: "app", render: () => <p>{"general"}</p> },
        { id: "test.agent-engine", category: "agent", order: 20, title: "test_git" as TextKey, scope: "engine", render: ({ engineId }) => <p data-engine-of-section="">{engineId}</p> },
        { id: "test.agent-app", category: "agent", order: 10, title: "test_section" as TextKey, scope: "app", render: () => <p>{"app"}</p> },
      ],
    },
  );

function sectionIds(container: Element): (string | undefined)[] {
  return [...container.querySelectorAll<HTMLElement>("section[data-section]")].map((s) => s.dataset["section"]);
}

const enginesSection = feature("enginestest", {
  settingsSections: [{ id: "enginestest.list", category: "engines", order: 10, title: "settings_engines", scope: "app", render: () => <p>{"engines"}</p> }],
});

describe("the way back with the keys", () => {
  const CHROMES: readonly WindowChrome[] = (["linux", "windows", "macos"] as const).map((os) => ({ os, effect: "none", buttons: { left: [], right: [] } }));
  const ALT_LEFT = { key: "ArrowLeft", altKey: true };
  const ESCAPE = { key: "Escape" };
  const open = async (windowChrome: WindowChrome) => {
    const m = await mount({ features: [engineSection(), enginesSection], windowChrome });
    const session = sessionRef(OWN_ENGINE_ID, S_APP_2);
    act(() => m.app.navigation.select(session));
    const stack = () => m.app.navigation.state.value.settings.map((entry) => entry.id);
    const onAPage = () => {
      act(() => m.app.navigation.select(session));
      act(() => m.app.navigation.openSettings("agent"));
      act(() => m.app.navigation.openEnginePage(REMOTE));
    };
    return { ...m, session, stack, onAPage };
  };

  it.each(CHROMES.map((chrome) => [chrome.os, chrome] as const))("Escape and Alt+← (⌘[ on macOS) go back one level on %s; on a session they do nothing", async (os, chrome) => {
    const m = await open(chrome);
    for (const key of [ESCAPE, os === "macos" ? { key: "[", metaKey: true } : ALT_LEFT]) {
      m.onAPage();
      fireEvent.keyDown(document.body, key);
      expect(m.stack()).toEqual(["agent"]);
      fireEvent.keyDown(document.body, { ...key, repeat: true });
      expect(m.stack(), "held down, it is one press").toEqual(["agent"]);
      fireEvent.keyDown(document.body, key);
      expect(m.stack()).toEqual([]);
      expect(fireEvent.keyDown(document.body, key), "left to whoever wants it").toBe(true);
      expect(m.app.navigation.state.value.selected).toEqual(m.session);
    }
    // The other system's key is nothing here.
    m.onAPage();
    fireEvent.keyDown(document.body, os === "macos" ? ALT_LEFT : { key: "[", metaKey: true });
    expect(m.stack()).toEqual(["agent", REMOTE]);
  });

  it("a text field, a dialog, a menu or a select's list keeps them", async () => {
    const m = await open(CHROMES[0]!);
    m.onAPage();
    const both = (target: Element | Window) => {
      for (const key of [ESCAPE, ALT_LEFT]) fireEvent.keyDown(target, key);
      return m.stack();
    };
    const field = document.body.appendChild(document.createElement("input"));
    expect(both(field)).toEqual(["agent", REMOTE]);
    field.remove();
    const dialog = document.body.appendChild(document.createElement("div"));
    dialog.setAttribute("role", "dialog");
    expect(both(window)).toEqual(["agent", REMOTE]);
    dialog.remove();
    // The app's own menu: Alt+← is nothing in it, and Escape closes it alone.
    act(() => openContextMenu(m.app, [{ kind: "item", id: "one", text: "Uno", run: () => {} }], { x: 1, y: 1 }));
    fireEvent.keyDown(document.activeElement!, ALT_LEFT);
    fireEvent.keyDown(window, ALT_LEFT);
    fireEvent.keyDown(document.activeElement!, ESCAPE);
    expect(m.queryByRole("menu")).toBeNull();
    expect(m.stack()).toEqual(["agent", REMOTE]);
    // A select of the page.
    act(() => m.app.navigation.back());
    const picker = m.getByRole("combobox", { name: "Motor de estos ajustes" });
    fireEvent.click(picker);
    expect(document.querySelector(".koe-ui-select-popup")).not.toBeNull();
    fireEvent.keyDown(document.activeElement!, ESCAPE);
    expect(m.stack()).toEqual(["agent"]);
  });
});

describe("the Settings area", () => {
  it("is the root: another section changes the one shown without stacking, and the page over it goes; its section stays marked", async () => {
    const m = await mount({ features: [engineSection(), enginesSection] });
    const session = sessionRef(OWN_ENGINE_ID, S_APP_2);
    act(() => m.app.navigation.select(session));
    const row = (category: string) => one(m.container, `[data-settings-sidebar] [data-category="${category}"]`);
    const marked = () => all(m.container, '[data-settings-sidebar] [data-category][aria-current="true"]').map((each) => each.dataset["category"]);
    const footer = () => one(m.container, '.koe-sidebar-footer [data-action="settings"]');
    fireEvent.click(footer());
    for (const category of ["agent", "general", "engines"]) {
      fireEvent.click(row(category));
      expect(m.app.navigation.state.value.settings).toEqual([{ kind: "section", id: category }]);
    }
    act(() => m.app.navigation.openEnginePage(REMOTE));
    expect(marked()).toEqual(["engines"]);
    // Opening Settings from inside changes nothing, from the foot, the menu or the keyboard.
    const before = m.app.navigation.state.value.settings;
    fireEvent.click(footer());
    act(() => menuModel(m.app)[0]?.items.find((item) => item.id === "settings")?.run());
    fireEvent.keyDown(window, { key: ",", ctrlKey: true });
    expect(m.app.navigation.state.value.settings).toBe(before);
    // Its own section too: the list, as another one.
    fireEvent.click(row("engines"));
    expect(m.app.navigation.state.value.settings).toEqual([{ kind: "section", id: "engines" }]);
    fireEvent.click(one(m.container, '.koe-window-strip [data-action="back"]'));
    expect(m.app.navigation.state.value).toMatchObject({ settings: [], selected: session });
    // And the next time, the last one seen.
    fireEvent.click(footer());
    expect(marked()).toEqual(["engines"]);
  });

  it("another session leaves Settings: chosen, or the next one", async () => {
    const m = await mount({ features: [engineSection(), enginesSection] });
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, S_APP_2)));
    act(() => m.app.navigation.openSettings("engines"));
    act(() => m.app.navigation.openEnginePage(REMOTE));
    fireEvent.keyDown(window, { key: "Tab", ctrlKey: true });
    expect(m.app.navigation.state.value).toMatchObject({ settings: [], selected: sessionRef(OWN_ENGINE_ID, S_WEB) });
    act(() => m.app.navigation.openSettings());
    act(() => void m.app.navigate({ kind: "session", ref: sessionRef(OWN_ENGINE_ID, S_APP_2) }));
    expect(m.app.navigation.state.value).toMatchObject({ settings: [], selected: sessionRef(OWN_ENGINE_ID, S_APP_2) });
  });

  it("maps settings categories to icons, and each one to the guide page that explains it", () => {
    expect(SETTINGS_CATEGORY_ICONS.agent).toBe("sparkles");
    expect(SETTINGS_CATEGORY_GUIDE_PAGES).toEqual({
      general: "general",
      account: "account",
      conversation: "conversation",
      notifications: "notifications",
      engines: "engines",
      agent: "agents",
      mcp: "mcp",
      help: "help",
    });
  });


  it("lists only the categories with sections, in the Mac's order, and the sections of the one chosen in theirs", async () => {
    const m = await mount({ features: [engineSection()] });
    act(() => void m.app.navigate({ kind: "settings" }));
    // Recording and the others have no sections: they are not there (the shell's own part is on Engines' page, through a slot).
    expect(textsOf(m.container, "[data-settings-sidebar] [data-category]")).toEqual(["General", "Notificaciones", "Agentes"]);
    expect(sectionIds(m.container)).toEqual(["test.general"]);
    fireEvent.click(m.getByRole("button", { name: "Notificaciones" }));
    expect(sectionIds(m.container)).toEqual(["core.notifications"]);
    fireEvent.click(m.getByRole("button", { name: "Agentes" }));
    expect(sectionIds(m.container)).toEqual(["test.agent-app", "test.agent-engine"]);
  });

  it("a common engine picker above the engine sections: the own one first and by default; changing it gives the section the other engineId", async () => {
    const m = await mount({ features: [engineSection()] });
    act(() => void m.app.navigate({ kind: "settings", category: "agent" }));
    const picker = m.getByRole("combobox", { name: "Motor de estos ajustes" });
    expect(optionsOf(picker)).toEqual([
      [OWN_ENGINE_ID, "Este equipo"],
      [REMOTE, "Servidor"],
    ]);
    expect(selectValue(picker)).toBe(OWN_ENGINE_ID);
    const column = one(m.container, "main[data-category] .koe-ui-settings-page-column");
    expect(picker.closest(".koe-ui-form-group")).not.toBeNull();
    expect([...column.querySelectorAll("section[data-section]")].map((c) => (c as HTMLElement).dataset["section"])).toEqual(["test.agent-app", "test.agent-engine"]);
    expect(one(m.container, "[data-engine-of-section]").textContent).toBe(OWN_ENGINE_ID);

    pickOption(picker, REMOTE);
    expect(one(m.container, "[data-engine-of-section]").textContent).toBe(REMOTE);
    expect(m.app.navigation.state.value.settingsEngineId).toBe(REMOTE);
  });

  it("lists the categories as rows with the Mac's symbols, the current one selected, under «Ajustes», with no way back of its own", async () => {
    const m = await mount({ features: [engineSection()] });
    act(() => void m.app.navigate({ kind: "settings", category: "agent" }));
    const sidebar = one(m.container, "[data-settings-sidebar]");
    expect(one(sidebar, ".koe-sidebar-header").textContent).toBe("Ajustes");
    expect(sidebar.querySelector(".koe-sidebar-header button, [data-action='back']")).toBeNull();
    expect(sidebar.querySelectorAll(".koe-settings-group:not(:empty)")).toHaveLength(2);
    const rows = [...sidebar.querySelectorAll<HTMLElement>("[data-category]")];
    expect(rows.map((row) => [row.dataset["category"], row.querySelector("svg")?.getAttribute("data-icon")])).toEqual([
      ["general", "gearshape"],
      ["notifications", "bell.badge"],
      ["agent", "sparkles"],
    ]);
    expect(rows.map((row) => row.getAttribute("aria-current"))).toEqual([null, null, "true"]);
    expect(rows.map((row) => row.hasAttribute("data-selected"))).toEqual([false, false, true]);
    fireEvent.keyDown(rows[0]!, { key: "Enter" });
    expect(m.app.navigation.state.value.settings).toEqual([{ kind: "section", id: "general" }]);
  });

  it("heads each section with its symbol, or its category's, and its title; a section of titled groups gets no header", async () => {
    const sections = feature(
      "test",
      {
        settingsSections: [
          { id: "test.own-icon", category: "general", order: 10, title: "test_files" as TextKey, scope: "app", icon: "globe", render: () => <p>{"a"}</p> },
          { id: "test.no-icon", category: "general", order: 20, title: "test_git" as TextKey, scope: "app", render: () => <p>{"b"}</p> },
          { id: "test.groups", category: "general", order: 30, title: "test_section" as TextKey, scope: "app", titledGroups: true, render: () => <p>{"c"}</p> },
        ],
      },
    );
    const m = await mount({ features: [sections] });
    act(() => void m.app.navigate({ kind: "settings", category: "general" }));
    const header = (id: string) => one(m.container, `section[data-section="${id}"]`).querySelector(".koe-ui-form-group-header");
    expect(header("test.own-icon")?.querySelector("svg")?.getAttribute("data-icon")).toBe("globe");
    expect(header("test.no-icon")?.querySelector("svg")?.getAttribute("data-icon")).toBe("gearshape");
    expect(header("test.groups")).toBeNull();
    // Each section is still a region named by its title, with or without the header.
    const main = within(one(m.container, "main[data-category]"));
    // The core's own «Notificaciones» aside.
    const regions = main.getAllByRole("region").map((region) => region.getAttribute("data-section"));
    expect(regions.filter((id) => id !== "core.notifications")).toEqual(["test.own-icon", "test.no-icon", "test.groups"]);
    // The page is the settings column: no loose headings.
    expect(m.container.querySelector("main[data-category] h3, main[data-category] h4, main[data-category] fieldset")).toBeNull();
    expect(one(m.container, "main[data-category]").firstElementChild?.classList.contains("koe-ui-settings-page")).toBe(true);
  });

  it("when the engine picked leaves the registry, the picker goes back to the own one", async () => {
    const engines = await twoEngines();
    const m = await mount({ engines, features: [engineSection()] });
    act(() => void m.app.navigate({ kind: "settings", category: "agent", engineId: REMOTE }));
    expect(one(m.container, "[data-engine-of-section]").textContent).toBe(REMOTE);
    act(() => engines.entries.set(engines.entries.value.filter((e) => e.engineId !== REMOTE)));
    await m.settle();
    expect(one(m.container, "[data-engine-of-section]").textContent).toBe(OWN_ENGINE_ID);
    expect(m.app.navigation.state.value.settingsEngineId).toBeNull();
  });
});

/** A supervisor whose status the test sets. */
class TestSupervisor implements EngineSupervisor {
  current: OwnEngineStatus;
  private readonly listeners = new Set<(status: OwnEngineStatus) => void>();

  constructor(status: OwnEngineStatus) {
    this.current = status;
  }

  status(): Promise<OwnEngineStatus> {
    return Promise.resolve(this.current);
  }

  ensure(): Promise<OwnEngineStatus> {
    return this.status();
  }

  onChange(listener: (status: OwnEngineStatus) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  set(status: OwnEngineStatus): void {
    this.current = status;
    for (const listener of this.listeners) listener(status);
  }
}

describe("how the own engine runs, on its page", () => {
  /**
   * What the engines feature does on the own engine's page: the slot `settings.ownEngine` (a failure, to act on) and
   * «Cómo funciona el motor» in «Información técnica», here in a section of their own.
   */
  const ownEnginePage = feature("enginespage", {
    settingsSections: [
      {
        id: "enginespage.page",
        category: "engines",
        order: 10,
        title: "settings_engines",
        scope: "app",
        render: () => (
          <section aria-label="Motor">
            <FormGroup>
              <OwnEngineStatusRow />
            </FormGroup>
            <Slot id="settings.ownEngine" ctx={{}} />
          </section>
        ),
      },
    ],
  });

  it("«Cómo funciona el motor» follows the supervisor; only a failure shows on the page itself, with its reason", async () => {
    const supervisor = new TestSupervisor({ state: "adopted", socket: "/tmp/koe.sock" });
    const m = await mount({ supervisor, features: [ownEnginePage] });
    act(() => void m.app.navigate({ kind: "settings", category: "engines" }));
    await m.settle();
    const section = within(m.getByRole("region", { name: "Motor" }));
    expect(one(m.container, '[data-part="own-engine"]').textContent).toContain("Cómo funciona el motor");
    expect(section.getByText("En marcha (arrancado fuera de la app)")).toBeTruthy();
    expect(m.container.querySelector("[data-own-engine-error]")).toBeNull();

    act(() => supervisor.set({ state: "starting" }));
    expect(section.getByText("Arrancando el motor…")).toBeTruthy();
    act(() => supervisor.set({ state: "started", pid: 42 }));
    expect(section.getByText("Arrancado por la app")).toBeTruthy();
    act(() => supervisor.set({ state: "error", reason: { kind: "socket_too_long", message: "socket path too long (120 > 103)" } }));
    expect(section.getAllByText("El motor no ha podido arrancar: La ruta del socket del motor es demasiado larga")).toHaveLength(2);
    expect(section.getByText("socket path too long (120 > 103)").closest(".koe-ui-notice")?.getAttribute("role")).toBe("alert");
  });

  it("is there in English too, and says it does not know without a supervisor", async () => {
    const m = await mount({ language: "en", features: [ownEnginePage] });
    act(() => void m.app.navigate({ kind: "settings", category: "engines" }));
    await m.settle();
    const section = within(m.getByRole("region", { name: "Motor" }));
    expect(section.getByText("How the engine runs")).toBeTruthy();
    expect(section.getByText("Unknown")).toBeTruthy();
  });
});

describe("the welcome", () => {
  const steps = (ready: { value: boolean }): OnboardingStep[] => [
    { id: "test.twenty", order: 20, render: () => <p data-step="">{"20"}</p> },
    {
      id: "test.ten",
      order: 10,
      render: ({ setReady }) => (
        <p data-step="">
          <button type="button" data-action="ready" onClick={() => setReady(true)}>
            {"ready"}
          </button>
          <Holds ready={ready} setReady={setReady} />
          {"10"}
        </p>
      ),
    },
  ];

  it("with an empty profile: the first page, the steps in their order, the last page; a step not ready holds «Siguiente»; it does not come back", async () => {
    const files = new MemoryFiles();
    const ready = { value: false };
    const welcome = feature("test", { onboardingSteps: steps(ready) });
    const m = await mount({ files, welcome: true, features: [welcome] });
    const dialog = () => within(m.getByRole("dialog"));
    expect(m.container.querySelector(".koe-window")).toBeNull();
    expect(one(m.container, ".koe-welcome-page").dataset["page"]).toBe("start");
    fireEvent.click(dialog().getByRole("button", { name: "Empezar" }));

    expect(one(m.container, ".koe-welcome-page").dataset["page"]).toBe("test.ten");
    const next = dialog().getByRole("button", { name: "Siguiente" }) as HTMLButtonElement;
    expect(next.disabled).toBe(true);
    fireEvent.click(one(m.container, '[data-action="ready"]'));
    expect((dialog().getByRole("button", { name: "Siguiente" }) as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(dialog().getByRole("button", { name: "Siguiente" }));

    expect(one(m.container, ".koe-welcome-page").dataset["page"]).toBe("test.twenty");
    fireEvent.click(dialog().getByRole("button", { name: "Siguiente" }));
    expect(one(m.container, ".koe-welcome-page").dataset["page"]).toBe("finish");
    expect(dialog().getByText("Todo listo")).toBeTruthy();
    fireEvent.click(dialog().getByRole("button", { name: "Empezar" }));

    expect(m.container.querySelector(".koe-welcome")).toBeNull();
    expect(one(m.container, ".koe-window")).toBeTruthy();
    await m.stores.flush();
    expect((files.json("store/shell.json") as Record<string, unknown>)[WELCOME_COMPLETED_KEY]).toBe(true);

    // The next launch, over the same profile: straight to the window.
    cleanup();
    const again = await mount({ files, welcome: true, features: [welcome] });
    expect(again.container.querySelector(".koe-welcome")).toBeNull();
    expect(one(again.container, ".koe-window")).toBeTruthy();
  });

  it("draws the Mac's navigation: [Anterior] from the second page, one dot per page with the current one, the primary forward action", async () => {
    const ready = { value: false };
    const m = await mount({ welcome: true, features: [feature("test", { onboardingSteps: steps(ready) })] });
    const bar = () => one(m.container, ".koe-ui-onboarding-bar");
    const dots = () => [...bar().querySelectorAll(".koe-ui-onboarding-dot")].map((dot) => dot.getAttribute("data-current") === "true");
    const buttons = () => [...bar().querySelectorAll<HTMLButtonElement>("button")].map((b) => [b.dataset["action"], b.dataset["variant"], b.disabled]);

    // The first page: no «Anterior», four dots (start, two steps, finish), «Empezar» primary.
    expect(dots()).toEqual([true, false, false, false]);
    expect(m.getByRole("img", { name: "Página 1 de 4" })).toBeTruthy();
    expect(buttons()).toEqual([["start", "primary", false]]);
    // Over the title, the app icon (the Mac's asset, apple/Shared/Assets.xcassets/koecode-icon.imageset) with Koe and its paws on it.
    const tile = one(m.container, '.koe-welcome-page[data-page="start"] .koe-app-tile');
    expect(tile.compareDocumentPosition(one(m.container, ".koe-welcome-page h1")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(tile.querySelector("img")?.getAttribute("src")).toMatch(/koecode-icon\.png$/);
    // Not kept still: it lives as the Mac's KoeAppTileView (at rest here, the tests ask for reduced motion).
    expect(tile.querySelector('svg.koe-fox[data-paws="true"]:not([data-still])')).not.toBeNull();

    // A step that is not ready: «Anterior» default, «Siguiente» primary and disabled.
    fireEvent.click(m.getByRole("button", { name: "Empezar" }));
    expect(dots()).toEqual([false, true, false, false]);
    expect(buttons()).toEqual([
      ["previous", "default", false],
      ["next", "primary", true],
    ]);
    fireEvent.click(one(m.container, '[data-action="ready"]'));
    expect(buttons()).toEqual([
      ["previous", "default", false],
      ["next", "primary", false],
    ]);

    // The last page: the green check over the title, «Empezar» primary.
    fireEvent.click(m.getByRole("button", { name: "Siguiente" }));
    fireEvent.click(m.getByRole("button", { name: "Siguiente" }));
    expect(dots()).toEqual([false, false, false, true]);
    expect(buttons()).toEqual([
      ["previous", "default", false],
      ["finish", "primary", false],
    ]);
    const finish = one(m.container, '.koe-welcome-page[data-page="finish"]');
    expect(finish.querySelector(".koe-ui-onboarding-symbol")?.getAttribute("data-icon")).toBe("checkmark.circle.fill");
    expect(finish.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-green)");
  });

  it("with no steps, the dots count the first and the last page", async () => {
    const m = await mount({ welcome: true });
    expect(one(m.container, ".koe-ui-onboarding-dots").childElementCount).toBe(2);
    fireEvent.click(m.getByRole("button", { name: "Empezar" }));
    expect(one(m.container, ".koe-welcome-page").dataset["page"]).toBe("finish");
  });

  it("goes back a page with «Anterior»", async () => {
    const m = await mount({ welcome: true, features: [feature("test", { onboardingSteps: steps({ value: true }) })] });
    fireEvent.click(m.getByRole("button", { name: "Empezar" }));
    fireEvent.click(m.getByRole("button", { name: "Anterior" }));
    expect(one(m.container, ".koe-welcome-page").dataset["page"]).toBe("start");
  });
});

/** Says the step is not ready when it is painted, unless `ready.value`. */
function Holds({ ready, setReady }: { ready: { value: boolean }; setReady: (ready: boolean) => void }) {
  useOnce(() => setReady(ready.value));
  return null;
}

function useOnce(effect: () => void): void {
  useEffect(effect, []);
}

/*
 * The installed app’s settings, help links, update flow and About dialog.
 */
import { NOTIFICATIONS_SECTION_ID, OWN_ENGINE_SECTION_ID, type AppContext, type FeatureStore, type StoredValue, composeApp, coreFeature } from "@koe/shell";
import { openUrl } from "@koe/platform";
import { settle } from "@koe/testing";
import { type Language, TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  AUTO_UPDATE_CHECK_KEY,
  AboutView,
  type Change,
  type CheckOutcome,
  type DistributionApi,
  DistributionDialogs,
  ENGINE_SERVICE_SECTION_ID,
  KeepEngineToggle,
  type Linger,
  StartAtLoginSection,
  UPDATES_SECTION_ID,
  UpdateFlow,
  type UpdaterApi,
  Updates,
  UpdatesSection,
  type UpdatesStatus,
  type Autostart,
  distributionDialog,
  distributionFeature,
  loadLicenses,
  mountDistributionDialogs,
  showDialog,
} from "../src/index";

// ------------------------------------------------------------------------------------------- doubles

interface Calls {
  linger: boolean[];
  autostart: boolean[];
}

/** The crate's double: linger and autostart as given, and what a change answers. */
function fakeApi(options: {
  linger?: Linger;
  autostart?: Autostart;
  setLinger?: (enabled: boolean) => Change<Linger>;
  setAutostart?: (enabled: boolean) => Change<Autostart>;
} = {}): DistributionApi & { calls: Calls } {
  const calls: Calls = { linger: [], autostart: [] };
  let linger = options.linger ?? { enabled: false };
  let autostart = options.autostart ?? { enabled: false, available: true };
  return {
    calls,
    engineService: () => Promise.resolve({ mode: "service" }),
    onEngineService: () => () => {},
    bundledEngineVersion: () => Promise.resolve(null),
    linger: () => Promise.resolve(linger),
    setLinger: (enabled) => {
      calls.linger.push(enabled);
      const change = options.setLinger?.(enabled) ?? { state: { enabled } };
      linger = change.state;
      return Promise.resolve(change);
    },
    autostart: () => Promise.resolve(autostart),
    setAutostart: (enabled) => {
      calls.autostart.push(enabled);
      const change = options.setAutostart?.(enabled) ?? { state: { enabled, available: true } };
      autostart = change.state;
      return Promise.resolve(change);
    },
  };
}

const ENABLED: UpdatesStatus = { enabled: true, version: "0.3.0", test: false, installed: "deb" };

/** The updater's double: its status and what a check finds. */
function fakeUpdater(status: UpdatesStatus = ENABLED, found: CheckOutcome = { outcome: "up_to_date" }): UpdaterApi & { checks: number } {
  const api = {
    checks: 0,
    status: () => Promise.resolve(status),
    check: () => {
      api.checks += 1;
      return Promise.resolve(found);
    },
    download: () => Promise.resolve({ outcome: "nothing_to_install" as const }),
    install: () => Promise.resolve({ outcome: "nothing_to_install" as const }),
    onProgress: () => () => {},
  };
  return api;
}

function memoryStore(): FeatureStore & { values: Map<string, StoredValue> } {
  const values = new Map<string, StoredValue>();
  return {
    values,
    get: <T extends StoredValue>(key: string) => values.get(key) as T | undefined,
    set: (key, value) => void values.set(key, value),
    delete: (key) => void values.delete(key),
  };
}

function texts(language: Language) {
  return createTexts(language);
}

async function show(node: ReactNode, language: Language = "es"): Promise<HTMLElement> {
  const { container } = render(<TextsProvider texts={texts(language)}>{node}</TextsProvider>);
  await act(async () => {
    await settle();
  });
  return container;
}

async function click(element: Element | null): Promise<void> {
  if (element === null) throw new Error("nothing to click");
  await act(async () => {
    fireEvent.click(element);
    await settle();
  });
}

/** Whether a switch or check box is on, from its `aria-checked`: the controls are Base UI buttons. */
const on = (control: Element): boolean => control.getAttribute("aria-checked") === "true";

function switchOf(container: HTMLElement, setting: string): HTMLButtonElement {
  const input = container.querySelector<HTMLButtonElement>(`[data-setting=${setting}] [role=switch]`);
  if (input === null) throw new Error(`no switch for ${setting}`);
  return input;
}

/** A dialog's accessible name: its title, which names it by `aria-labelledby`. */
function titleOf(dialog: Element | null): string | null | undefined {
  return document.getElementById(dialog?.getAttribute("aria-labelledby") ?? "")?.textContent;
}

afterEach(() => {
  cleanup();
  act(() => showDialog(null));
});

// ------------------------------------------------------------------------------------------ registry

describe("the registries", () => {
  it("put the app's updates in Help, how the engine runs on its page, and «Iniciar con el sistema» in General", () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    const t = createTexts("es").t;
    const help = composition.settingsSections.filter((section) => section.category === "help");
    expect(help.map((section) => section.id)).toEqual([UPDATES_SECTION_ID, "distribution.help"]);
    expect(composition.slot("settings.ownEngine").map((part) => part.id)).toEqual([OWN_ENGINE_SECTION_ID, ENGINE_SERVICE_SECTION_ID]);
    const general = composition.settingsSections.filter((section) => section.category === "general");
    expect(composition.settingsSections.filter((section) => section.category === "notifications").map((section) => section.id)).toEqual([NOTIFICATIONS_SECTION_ID]);
    // The Mac's System group: «Iniciar con el sistema» and «Evitar el reposo».
    expect(t(general[0]!.title)).toBe("Sistema");
    expect(createTexts("en").t(general[0]!.title)).toBe("System");
  });

  it("put «Buscar actualizaciones…», «Acerca de KoeCode» and «Licencias» in the Help menu after the guide and What's new, in es and en", () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    const es = createTexts("es").t;
    const en = createTexts("en").t;
    expect(composition.helpMenu.map((item) => es(item.title))).toEqual(["Guía de KoeCode", "Novedades", "Buscar actualizaciones…", "Acerca de KoeCode", "Licencias"]);
    expect(composition.helpMenu.map((item) => en(item.title))).toEqual(["KoeCode Guide", "What's New", "Check for Updates…", "About KoeCode", "Licenses"]);
    // In the main menu of Linux and Windows: the guide with Settings; What's new, updates and «Acerca de» after them; the
    // licenses only in «Acerca de».
    expect(composition.helpMenu.map((item) => item.mainMenu)).toEqual(["help", "app", "app", "app", undefined]);
  });

  it("«Acerca de» and «Licencias» open their dialogs; «Buscar actualizaciones…» goes to Help and looks", async () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    const item = (id: string) => composition.helpMenu.find((entry) => entry.id === id)!;
    const navigated: unknown[] = [];
    const app = { navigate: (target: unknown) => navigated.push(target) > 0 } as unknown as AppContext;

    item("distribution.about").run(app);
    expect(distributionDialog.value).toBe("about");
    item("distribution.licenses").run(app);
    expect(distributionDialog.value).toBe("licenses");

    const updater = fakeUpdater();
    const saved = Updates.flow;
    Updates.flow = new UpdateFlow(updater);
    try {
      item("distribution.check-updates").run(app);
      await settle();
      expect(navigated).toEqual([{ kind: "settings", category: "help" }]);
      expect(updater.checks).toBe(1);
      expect(Updates.flow.state.value).toEqual({ kind: "up_to_date" });
    } finally {
      Updates.flow = saved;
    }
  });
});

// ------------------------------------------------------------------------------------------- updates

describe("«Actualizaciones»", () => {
  it("shows the app's version, and looks automatically by default", async () => {
    const store = memoryStore();
    const container = await show(<UpdatesSection store={store} flow={new UpdateFlow(fakeUpdater())} />);
    expect(container.querySelector("[data-version=app]")?.textContent).toBe("0.3.0");
    const auto = switchOf(container, "auto-update-check");
    expect(on(auto)).toBe(true);
    expect(container.querySelector("[data-setting=auto-update-check]")?.textContent).toBe("Buscar actualizaciones automáticamente");

    await click(auto);
    expect(on(auto)).toBe(false);
    expect(store.values.get(AUTO_UPDATE_CHECK_KEY)).toBe(false);
  });

  it("«Buscar actualizaciones» looks on demand and offers what it found", async () => {
    const updater = fakeUpdater(ENABLED, { outcome: "available", version: "0.4.0", current: "0.3.0" });
    const container = await show(<UpdatesSection store={memoryStore()} flow={new UpdateFlow(updater)} />);
    const check = container.querySelector<HTMLButtonElement>("[data-action=check-updates]");
    expect(check?.disabled).toBe(false);
    expect(updater.checks).toBe(0);

    await click(check);
    expect(updater.checks).toBe(1);
    expect(container.querySelector("[data-update-text]")?.textContent).toBe("Hay una versión nueva: KoeCode 0.4.0.");
    expect(container.querySelector("[data-action=install-update]")).not.toBeNull();
  });

  it("keeps «Buscar actualizaciones automáticamente» off when the user turned it off", async () => {
    const store = memoryStore();
    store.set(AUTO_UPDATE_CHECK_KEY, false);
    const container = await show(<UpdatesSection store={store} flow={new UpdateFlow(fakeUpdater())} />);
    expect(on(switchOf(container, "auto-update-check"))).toBe(false);
  });

  it("says why a build without a key offers no updates, with the button off, in es and en", async () => {
    const off: UpdatesStatus = { enabled: false, off: "no_key", version: "0.3.0", test: false, installed: "deb" };
    const es = await show(<UpdatesSection store={memoryStore()} flow={new UpdateFlow(fakeUpdater(off))} />);
    expect(es.querySelector<HTMLButtonElement>("[data-action=check-updates]")?.disabled).toBe(true);
    expect(switchOf(es, "auto-update-check").hasAttribute("disabled")).toBe(true);
    expect(on(switchOf(es, "auto-update-check"))).toBe(false);
    expect(es.querySelector("[data-update-text=off]")?.textContent).toContain("no tiene clave");
    cleanup();
    const en = await show(<UpdatesSection store={memoryStore()} flow={new UpdateFlow(fakeUpdater(off))} />, "en");
    expect(en.querySelector("[data-update-text=off]")?.textContent).toContain("no key");
  });
});

// ------------------------------------------------------------------------------------- linger, autostart

describe("«Mantener el motor con la sesión cerrada»", () => {
  it("is off by default and changes the user's linger", async () => {
    const api = fakeApi();
    const container = await show(<KeepEngineToggle api={api} />);
    const toggle = switchOf(container, "keep-engine");
    expect(on(toggle)).toBe(false);
    expect(toggle.disabled).toBe(false);
    expect(container.textContent).toContain("Mantener el motor con la sesión cerrada");

    await click(toggle);
    expect(api.calls.linger).toEqual([true]);
    expect(on(toggle)).toBe(true);
  });

  it("shows the system's state when Settings opens again", async () => {
    const container = await show(<KeepEngineToggle api={fakeApi({ linger: { enabled: true } })} />);
    expect(on(switchOf(container, "keep-engine"))).toBe(true);
  });

  it("goes back with a localized error when the system refuses", async () => {
    const api = fakeApi({ setLinger: () => ({ state: { enabled: false }, error: "Access denied" }) });
    const container = await show(<KeepEngineToggle api={api} />);
    const toggle = switchOf(container, "keep-engine");
    await click(toggle);
    expect(api.calls.linger).toEqual([true]);
    expect(on(toggle)).toBe(false);
    expect(container.querySelector("[role=alert]")?.textContent).toBe("El sistema no ha permitido el cambio.");
  });

  it("cannot be changed without systemd, and says why", async () => {
    const container = await show(<KeepEngineToggle api={fakeApi({ linger: { enabled: false, unavailable: "no_systemd" } })} />);
    const toggle = switchOf(container, "keep-engine");
    expect(toggle.disabled).toBe(true);
    expect(on(toggle)).toBe(false);
    expect(container.querySelector("[data-setting=keep-engine]")?.getAttribute("data-unavailable")).toBe("no_systemd");
    expect(container.textContent).toContain("No disponible en este equipo.");
  });

  it("is in the section of how the engine runs, next to «Motor de este equipo»", async () => {
    const { EngineServiceSection } = await import("../src/index");
    const container = await show(<EngineServiceSection api={fakeApi()} />);
    expect(container.querySelector("[data-setting=keep-engine]")).not.toBeNull();
  });
});

describe("«Iniciar con el sistema»", () => {
  it("is off by default and writes or removes the autostart entry", async () => {
    const api = fakeApi();
    const container = await show(<StartAtLoginSection api={api} />);
    const toggle = switchOf(container, "start-at-login");
    expect(on(toggle)).toBe(false);
    await click(toggle);
    expect(on(toggle)).toBe(true);
    await click(toggle);
    expect(on(toggle)).toBe(false);
    expect(api.calls.autostart).toEqual([true, false]);
  });

  it("goes back with a localized error when the entry cannot be written", async () => {
    const api = fakeApi({ setAutostart: () => ({ state: { enabled: false, available: true }, error: "read-only file system" }) });
    const container = await show(<StartAtLoginSection api={api} />, "en");
    const toggle = switchOf(container, "start-at-login");
    await click(toggle);
    expect(on(toggle)).toBe(false);
    expect(container.querySelector("[role=alert]")?.textContent).toBe("Starting with the system could not be changed.");
  });

  it("cannot be changed outside the installed app, and says why", async () => {
    const container = await show(<StartAtLoginSection api={fakeApi({ autostart: { enabled: false, available: false } })} />);
    expect(switchOf(container, "start-at-login").disabled).toBe(true);
  });
});

// --------------------------------------------------------------------------------------------- about

describe("«Acerca de»", () => {
  it("shows the icon, the name, the app version, the copyright and a button to Licenses", async () => {
    const opened: string[] = [];
    await show(
      <AboutView flow={new UpdateFlow(fakeUpdater())} onLicenses={() => opened.push("licenses")} onClose={() => opened.push("close")} />,
    );
    // The shared dialog renders in the overlay layer, under document.body.
    const container = document.body;
    expect(container.querySelector("img")?.getAttribute("src")).toMatch(/\.png$/);
    expect(container.querySelector("[data-about=name]")?.textContent).toBe("KoeCode");
    expect(container.querySelector("[data-version=app]")?.textContent).toBe("0.3.0");
    expect(container.querySelector("[data-about=copyright]")?.textContent).toBe("© 2026 Think Big Labs");
    const licenses = container.querySelector("[data-action=licenses]");
    expect(licenses?.textContent).toBe("Licencias");
    await click(licenses);
    await click(container.querySelector(".koe-ui-dialog-primary"));
    expect(opened).toEqual(["licenses", "close"]);
  });

  it("has its texts in en", async () => {
    await show(<AboutView flow={new UpdateFlow(fakeUpdater())} onLicenses={() => {}} onClose={() => {}} />, "en");
    const container = document.body;
    expect(container.textContent).toContain("KoeCode version");
    expect(container.querySelector("[data-action=licenses]")?.textContent).toBe("Licenses");
    expect(container.querySelector(".koe-ui-dialog-primary")?.textContent).toBe("Close");
  });

  it("opens from the dialogs' host, goes to Licenses and closes with Escape", async () => {
    await show(<DistributionDialogs flow={new UpdateFlow(fakeUpdater())} />);
    const container = document.body;
    expect(container.querySelector("[role=dialog]")).toBeNull();
    await act(async () => {
      showDialog("about");
      await settle();
    });
    const about = container.querySelector("[role=dialog]");
    expect(about?.getAttribute("data-dialog")).toBe("about");
    expect(titleOf(about)).toBe("Acerca de KoeCode");
    // Close is the default button, and takes the focus.
    expect(document.activeElement).toBe(about?.querySelector(".koe-ui-dialog-primary"));

    await click(container.querySelector("[data-action=licenses]"));
    const licenses = container.querySelector("[role=dialog]");
    expect(licenses?.getAttribute("data-dialog")).toBe("licenses");
    // The app's own list, from its bundle.
    await act(async () => {
      await loadLicenses();
      await settle();
    });
    expect(licenses?.textContent).toContain(createTexts("es").t("licenses_header"));
    expect(licenses?.querySelector("[data-license-entry='KoeCode engine (koecode)'] [data-license=license]")?.textContent).toBe("GPL-3.0-or-later");

    await act(async () => {
      fireEvent.keyDown(document, { key: "Escape" });
      await settle();
    });
    expect(container.querySelector("[role=dialog]")).toBeNull();
    expect(distributionDialog.value).toBeNull();
  });

  it("lives in a root of its own, with the app's texts, until the app closes", async () => {
    const app = texts("en");
    const unmount = mountDistributionDialogs({ t: app.t, language: app.language });
    await act(async () => {
      showDialog("licenses");
      await settle();
    });
    expect(titleOf(document.body.querySelector("[role=dialog][data-dialog=licenses]"))).toBe("Licenses");
    act(() => unmount());
    expect(document.body.querySelector(".koe-distribution-dialogs")).toBeNull();
    expect(document.body.querySelector("[role=dialog]")).toBeNull();
    expect(distributionDialog.value).toBeNull();
  });
});

vi.mock("@koe/platform", () => ({ openUrl: vi.fn(async () => {}) }));

describe("Help and About", () => {
  it.each(["en", "es"] as const)("opens the privacy policy in %s", async (language) => {
    const links = composeApp([coreFeature, distributionFeature]).settingsSections.find(section => section.id === "distribution.help")!;
    const container = await show(links.render({}), language);
    await click(container.querySelector('[data-action="open-privacy"]'));
    expect(openUrl).toHaveBeenLastCalledWith(`https://koecode.ai/privacy-${language}`);
  });

  it("opens each resource from its settings row", async () => {
    const links = composeApp([coreFeature, distributionFeature]).settingsSections.find(section => section.id === "distribution.help")!;
    const previous = Updates.flow;
    Updates.flow = new UpdateFlow(fakeUpdater());
    try {
      const container = await show(links.render({}));
      for (const [action, dialog] of [["open-guide", "guide"], ["open-news", "whats_new"], ["open-licenses", "licenses"]] as const) {
        await click(container.querySelector(`[data-action="${action}"]`));
        expect(distributionDialog.value).toBe(dialog);
      }
    } finally {
      Updates.flow = previous;
    }
  });

  it("restores the saved automatic check preference when writing fails", async () => {
    const store = memoryStore();
    let notify: (saved: boolean) => void = () => {};
    store.onSave = listener => {
      notify = listener;
      return () => {};
    };
    const container = await show(<UpdatesSection store={store} flow={new UpdateFlow(fakeUpdater())} />);
    const toggle = switchOf(container, "auto-update-check");
    await click(toggle);
    expect(on(toggle)).toBe(false);
    store.values.clear();
    act(() => notify(false));
    expect(on(toggle)).toBe(true);
    expect(container.querySelector('[role="alert"]')).not.toBeNull();
  });
});

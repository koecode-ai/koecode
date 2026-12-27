/*
 * The explanation of an engine without connection in the sidebar, against fake engines: the own
 * one on its socket and two paired remote ones behind the in-memory transport. The app is composed as the real entry
 * composes it (the shell's core and this feature), with the engines' services bound as the boot binds them, so the
 * explanation's texts and actions are the ones Settings › Motores has.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { newProjectForm, newSessionForm, sessionsFeature } from "@koe/sessions";
import { ClientDispatcher, ClientStore, sessionRef } from "@koe/state";
import { FakeEngine, FramePipe, KoeWire, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { addEngineOpen, bindEngines, closeAddEngine, enginesFeature } from "../src/index";

const SOCKET = "/tmp/koe-engine-explanation-test/koecode.sock";
const ADDED_AT = Date.UTC(2026, 10, 1, 9, 30);
const STUDIO: PairedEngineInput = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: ADDED_AT };
const LAB: PairedEngineInput = { id: "engine-lab", name: "lab", hosts: ["10.0.0.9"], port: 8765, spkiPin: "9f".repeat(32), addedAt: ADDED_AT };

/**
 * How lab answers: as itself, stopped from the start (never reached: «unreachable» with its why), with another
 * certificate than the paired one, or never (it stays connecting).
 */
type Lab = "itself" | "stopped" | "other-certificate" | "silent";

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeAddEngine();
});

async function mount(o: { lab?: Lab; work?: boolean; koe?: boolean; title?: string } = {}) {
  const transport = new FramePipe();
  const own = new FakeEngine({ name: "laptop", sessions: [KoeWireFixtures.session("laptop-s", { name: "laptop session" })] });
  // Each with a session, which keeps its group in the lists while it is without connection.
  const studio = new FakeEngine({ name: "studio", engineId: STUDIO.id, sessions: [KoeWireFixtures.session("studio-s", { name: "studio session" })] });
  const lab = new FakeEngine({ name: "lab", engineId: LAB.id, sessions: [{ ...KoeWireFixtures.session("lab-s", { name: o.title ?? "lab session" }), ...(o.koe ? { role: "orchestrator" as const, isOrchestrator: true } : {}) }] });
  lab.state.chat.set("lab-s", [KoeWire.assistantItem("answer", ADDED_AT, "Queue checked", { sessionId: "lab-s" })]);
  transport.listen({ kind: "unix", path: SOCKET }, own);
  transport.listen({ kind: "tcp", hosts: [STUDIO.hosts[0]!], port: STUDIO.port, spkiSha256: STUDIO.spkiPin }, studio);
  const labAt = { kind: "tcp", hosts: [LAB.hosts[0]!], port: LAB.port, spkiSha256: LAB.spkiPin } as const;
  switch (o.lab ?? "itself") {
    case "itself":
      transport.listen(labAt, lab);
      break;
    case "stopped":
      transport.listen(labAt, lab);
      lab.stop();
      break;
    case "other-certificate":
      transport.listen(labAt, lab, { spkiSha256: "ee".repeat(32) });
      break;
    case "silent":
      // Takes the connection and never says a word: the client waits for its welcome.
      transport.listen(labAt, { accept: () => undefined });
      break;
  }
  const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO, LAB]));
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature, ...(o.work ? [sessionsFeature] : [])]);
  const texts = createTexts("es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  // Waits long enough that only «Reintentar» brings an engine back within a test.
  const policy = reconnectPolicy({ initialDelayMs: 60_000, maxDelayMs: 600_000 });
  const connections = EngineConnections.create({ registry, dialer, client, policy, logger: () => {} });
  const state = ClientStore.following(connections, registry, { os: "linux", logger: () => {} });
  const dispatcher = new ClientDispatcher(state, { logger: () => {} });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const openUrl = vi.fn(async (_url: string) => {});
  const ensure = vi.fn(async () => ({ state: "starting" as const }));
  const app = new App({ supervisor: { ensure, status: ensure, onChange: () => () => {} }, composition, client: state, dispatcher, stores, texts, logger: () => {} });
  const unbind = bindEngines({ openUrl, registry, connections, dialer, client, logger: () => {}, identity: async () => ({ storage: "keyring", state: "ready" }) });
  const stopFeatures = app.start();
  connections.start();
  registry.setOwnSocket(SOCKET);
  stops.push(() => {
    unbind();
    stopFeatures();
    connections.stop();
    state.close();
  });
  const settle = () =>
    act(async () => {
      for (let i = 0; i < 10; i++) {
        await transport.settle();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await settle();
  const t = texts.t;
  const click = async (element: Element) => {
    fireEvent.click(element);
    await settle();
  };
  const group = (id: string) => {
    const found = view.container.querySelector<HTMLElement>(`.koe-sidebar section.koe-engine-group[data-engine-id="${id}"]`);
    if (found === null) throw new Error(`no sidebar group for ${id}`);
    return found;
  };
  /** The pressable header of engine `id` (null while it is connected). */
  const toggle = (id: string) => group(id).querySelector<HTMLElement>('.koe-engine-header [data-action="explain-engine"]');
  /** The explanation of engine `id` in the sidebar, if shown. */
  const explanation = (id: string) => view.container.querySelector<HTMLElement>(`.koe-sidebar .koe-engine-explanation[data-explains="${id}"]`);
  /** What the explanation says, part by part, and the actions it offers. */
  const said = (element: HTMLElement) => ({
    name: element.querySelector(".koe-engine-explanation-name")?.textContent ?? null,
    state: element.querySelector(".koe-engine-explanation-state")?.textContent ?? null,
    detail: element.querySelector(".koe-engine-explanation-detail")?.textContent ?? null,
    remedy: element.querySelector(".koe-engine-explanation-remedy")?.textContent ?? null,
    actions: [...element.querySelectorAll<HTMLElement>("button")].map((button) => button.textContent),
  });
  const explain = async (id: string) => {
    const header = toggle(id);
    if (header === null) throw new Error(`the header of ${id} does not open its explanation`);
    await click(header);
    const shown = explanation(id);
    if (shown === null) throw new Error(`no explanation of ${id}`);
    return shown;
  };
  return { openUrl, ensure, transport, own, studio, lab, registry, connections, app, view, t, settle, click, group, toggle, explanation, said, explain };
}

describe("the explanation of an engine without connection, in the sidebar", () => {
  it("keeps a failed engine’s presentation when another engine has focus", async () => {
    const m = await mount({ lab: "stopped" });
    const read = (id: string) => m.app.client.state.value.engine(id)!.snapshot.presentation;
    const failure = read(LAB.id);
    expect(failure).toMatchObject({ state: "failed", key: "unreachable" });
    const focus = sessionRef(STUDIO.id, "studio-s");
    await act(async () => m.app.navigation.select(focus));
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(focus);
    expect(read(STUDIO.id).state).toBe("connected");
    expect(read(LAB.id)).toBe(failure);
  });

  it("an unreachable engine's header opens its name, state, why (the Motores page's texts), the iPhone's remedy and «Reintentar»", async () => {
    const m = await mount({ lab: "stopped" });
    expect(m.connections.get(LAB.id)!.state.value.kind).toBe("unreachable");
    expect(m.toggle(STUDIO.id), "a connected engine has nothing to explain").toBeNull();
    const shown = await m.explain(LAB.id);
    expect(m.said(shown)).toEqual({
      name: "lab",
      state: m.t("host_status_unreachable"),
      detail: null,
      remedy: m.t("engine_remedy_unreachable"),
      actions: [m.t("engine_details"), m.t("retry")],
    });
    expect(m.t("engine_remedy_unreachable")).toBe("Comprueba que el equipo del motor está encendido y tiene red. La app sigue intentándolo sola.");

    // The same why as its page in Settings › Motores says under «Conexión».
    await act(async () => m.app.navigation.openEnginePage(LAB.id));
    await m.settle();
    const page = m.view.container.querySelector<HTMLElement>(`.koe-engine-page[data-engine-id="${LAB.id}"]`)!;
    expect(page.querySelector("[data-path]")).toBeNull();
    expect(page.querySelector("[data-action=engine-details]")).toBeNull();
    expect(m.said(page.querySelector<HTMLElement>("[data-explains]")!)).toMatchObject({
      name: "lab", state: m.t("host_status_unreachable"), actions: [m.t("retry")],
    });
  });

  it("«Reintentar» connects that engine now, and only that one; connected, the dot says so and the explanation goes", async () => {
    const m = await mount();
    m.lab.stop();
    m.studio.stop();
    await m.settle();
    const pending = await m.explain(LAB.id);
    expect(m.said(pending).state).toBe(m.t("engine_notice_reconnecting"));
    await act(async () => m.connections.get(LAB.id)!.connect());
    await m.settle();
    expect(m.explanation(LAB.id)).toBe(pending);
    m.lab.start();
    m.studio.start();
    await m.settle();
    expect(m.connections.get(LAB.id)!.state.value.kind, "still waiting for its next try").toBe("unreachable");

    await m.click(within(pending).getByRole("button", { name: m.t("retry") }));
    expect(m.connections.get(LAB.id)!.state.value.kind).toBe("connected");
    expect(m.connections.get(STUDIO.id)!.state.value.kind, "the other one is not touched").toBe("unreachable");
    expect(m.explanation(LAB.id), "no explanation over a connected engine").toBeNull();
    expect(m.toggle(LAB.id)).toBeNull();
    expect(m.group(LAB.id).querySelector(".koe-engine-dot")?.getAttribute("aria-label")).toBe(`lab: ${m.t("engine_state_connected")}`);

    // Dropping again, it does not open by itself.
    m.lab.stop();
    await m.settle();
    expect(m.toggle(LAB.id)?.getAttribute("aria-expanded")).toBe("false");
    expect(m.explanation(LAB.id)).toBeNull();
  });

  it("an engine whose certificate is no longer the paired one says to pair again and offers «Volver a vincular», with its address and port", async () => {
    const m = await mount({ lab: "other-certificate" });
    const state = m.connections.get(LAB.id)!.state.value;
    expect(state.kind !== "connected" && state.kind !== "connecting" && state.error?.kind).toBe("pin_rejected");
    const shown = await m.explain(LAB.id);
    expect(m.said(shown)).toMatchObject({ detail: m.t("host_status_certificate_rejected"), remedy: m.t("engine_remedy_repair"), actions: [m.t("engine_details"), m.t("host_repair_action")] });

    await m.click(within(shown).getByRole("button", { name: m.t("host_repair_action") }));
    expect(addEngineOpen.value).toBe(true);
    const dialog = m.view.getByRole("dialog", { name: m.t("engine_card_window_address") });
    expect((within(dialog).getByLabelText(m.t("engines_add_address")) as HTMLInputElement).value).toBe("10.0.0.9:8765");
    expect(m.view.getAllByRole("dialog"), "one dialog").toHaveLength(1);
  });

  it("«Detalles del motor» opens that engine's page in Settings › Motores", async () => {
    const m = await mount();
    m.lab.stop();
    await m.settle();
    const shown = await m.explain(LAB.id);
    await m.click(within(shown).getByRole("button", { name: m.t("engine_details") }));
    expect(m.app.navigation.state.value).toMatchObject({ settings: [{ kind: "engine", id: LAB.id }] });
    expect(m.view.container.querySelector(`.koe-engine-page[data-engine-id="${LAB.id}"]`)).not.toBeNull();
  });

  const view = (m: Awaited<ReturnType<typeof mount>>) => {
    const strip = () => m.view.container.querySelector<HTMLElement>(".koe-window-main > .koe-window-strip")!;
    return {
      stack: () => m.app.navigation.state.value.settings.map((entry) => entry.id),
      crumbs: () => [...strip().querySelectorAll("[data-crumb]")].map((crumb) => crumb.textContent),
      back: () => strip().querySelector<HTMLElement>('[data-action="back"]')!,
      find: (selector: string) => m.view.container.querySelector<HTMLElement>(selector)!,
    };
  };

  it("back from «Detalles del motor» of a session without connection is that session, not the list", async () => {
    const m = await mount();
    const session = sessionRef(LAB.id, "lab-s");
    await act(async () => m.app.navigation.select(session));
    m.lab.stop();
    await m.settle();
    const shown = await m.explain(LAB.id);
    await m.click(within(shown).getByRole("button", { name: m.t("engine_details") }));
    const v = view(m);
    expect(v.crumbs()).toEqual([m.t("settings"), m.t("settings_engines"), "lab"]);
    await m.click(v.back());
    expect(v.stack()).toEqual([]);
    expect(m.app.navigation.state.value.selected).toEqual(session);
  });

  it("the whole walk with its buttons: session, Settings, Engines, an engine, and back twice to the same session", async () => {
    const m = await mount();
    const session = sessionRef(LAB.id, "lab-s");
    await act(async () => m.app.navigation.select(session));
    const v = view(m);
    await m.click(v.find('.koe-sidebar-footer [data-action="settings"]'));
    await m.click(v.find('[data-settings-sidebar] [data-category="engines"]'));
    await m.click(v.find(`[data-navigates][data-engine-id="${STUDIO.id}"]`));
    expect(v.crumbs()).toEqual([m.t("settings"), m.t("settings_engines"), "studio"]);
    expect(v.find('[data-settings-sidebar] [data-category="engines"]').getAttribute("aria-current")).toBe("true");
    await m.click(v.back());
    expect(v.crumbs()).toEqual([m.t("settings"), m.t("settings_engines")]);
    expect(v.find('[data-engines="list"]')).not.toBeNull();
    expect(v.back().getAttribute("aria-label")).toBe(m.t("back_to", "lab session"));
    await m.click(v.back());
    expect(m.app.navigation.state.value).toMatchObject({ settings: [], selected: session });
    expect(v.find("main.koe-session")).not.toBeNull();
  });

  it("an engine removed with its page open from a link leaves the session under it", async () => {
    const m = await mount();
    const session = sessionRef(LAB.id, "lab-s");
    await act(async () => m.app.navigation.select(session));
    await act(async () => m.app.navigation.openEnginePage(STUDIO.id));
    await m.settle();
    await act(async () => void m.registry.remove(STUDIO.id));
    await m.settle();
    expect(m.app.navigation.state.value).toMatchObject({ settings: [], selected: session });
  });

  it("an engine still connecting says so, with neither «Reintentar» nor «Volver a vincular»", async () => {
    const m = await mount({ lab: "silent" });
    expect(m.connections.get(LAB.id)!.state.value.kind).toBe("connecting");
    const shown = await m.explain(LAB.id);
    expect(m.said(shown)).toEqual({ name: "lab", state: m.t("engine_notice_connecting"), detail: null, remedy: m.t("engine_notice_queue"), actions: [m.t("engine_details")] });
  });

  it("opens the official download for a newer protocol", async () => {
    const m = await mount();
    m.lab.closeOnHello = { code: "protocol_incompatible", message: "test" };
    m.lab.stop();
    await m.settle();
    m.lab.start();
    await act(async () => m.connections.get(LAB.id)!.connect());
    await m.settle();
    const shown = await m.explain(LAB.id);
    expect(m.said(shown).state).toBe(m.t("host_status_update_koecode"));
    await m.click(within(shown).getByRole("button", { name: m.t("update") }));
    expect(m.openUrl).toHaveBeenCalledWith("https://koecode.ai/#download");
  });

  it("asks the supervisor to restart after a startup failure", async () => {
    const m = await mount();
    m.own.stop();
    await m.settle();
    act(() => m.app.client.store(OWN_ENGINE_ID)!.startupFailed({ state: "error", reason: { kind: "timeout", message: "" } }));
    const shown = await m.explain(OWN_ENGINE_ID);
    expect(m.said(shown).state).toBe(m.t("engine_state_failed"));
    await m.click(within(shown).getByRole("button", { name: m.t("retry") }));
    expect(m.ensure).toHaveBeenCalledOnce();
  });

  it("the own engine without connection is retried, never paired again", async () => {
    const m = await mount();
    m.own.stop();
    await m.settle();
    await act(async () => m.connections.get(OWN_ENGINE_ID)!.connect());
    await m.settle();
    expect(m.connections.get(OWN_ENGINE_ID)!.state.value.kind).toBe("unreachable");
    const shown = await m.explain(OWN_ENGINE_ID);
    expect(shown.dataset["recovery"]).toBe("retry");
    expect(m.said(shown)).toMatchObject({ name: "laptop", actions: [m.t("engine_details"), m.t("retry")] });
    m.own.start();
    await m.click(within(shown).getByRole("button", { name: m.t("retry") }));
    expect(m.connections.get(OWN_ENGINE_ID)!.state.value.kind).toBe("connected");
    expect(m.explanation(OWN_ENGINE_ID)).toBeNull();
  });
});

describe("the title connection flyout", () => {
  it.each([false, true])("keeps the menu independent and follows the selected engine through recovery (Koe %s)", async (koe) => {
    const m = await mount({ work: true, koe });
    act(() => m.app.navigation.select(sessionRef(LAB.id, "lab-s")));
    await m.settle();
    const avatar = () => m.view.container.querySelector<HTMLElement>(".koe-session-avatar")!;
    const trigger = () => m.view.container.querySelector<HTMLButtonElement>("button.koe-avatar-target");
    const flyout = () => document.querySelector<HTMLElement>(".koe-connection-flyout");
    const menu = m.view.container.querySelector<HTMLButtonElement>('[data-action="session-title"]')!;
    expect(trigger()).toBeNull();
    expect(avatar().querySelector(".koe-session-title-fox") !== null).toBe(koe);
    const color = avatar().dataset.color;
    m.studio.stop();
    await m.settle();
    expect(trigger()).toBeNull();
    m.lab.stop();
    await m.settle();
    expect(avatar().querySelector('[stroke-dasharray="38 62"]')).not.toBeNull();
    const button = trigger()!;
    expect(button.parentElement).toBe(menu.parentElement);
    expect(button.hasAttribute("data-tauri-drag-region")).toBe(false);
    expect(button.getAttribute("aria-label")).toBe(m.t("engine_status_label", "lab", m.t("engine_notice_reconnecting")));
    button.focus();
    await m.click(button);
    expect(document.activeElement).toBe(flyout()!.querySelector('[data-action="engine-details"]'));
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(flyout()).toBeNull();
    expect(document.activeElement).toBe(button);
    await m.click(button);
    fireEvent.pointerDown(menu);
    await m.click(menu);
    expect(flyout()).toBeNull();
    expect(menu.getAttribute("aria-expanded")).toBe("true");
    const actions = document.querySelector<HTMLElement>(".koe-session-actions[role=menu]")!;
    expect(within(actions).getByRole("menuitem", { name: m.t("engine_details") })).toBeDefined();
    expect(actions.querySelectorAll('[role=menuitem]:not([aria-disabled=true])')).toHaveLength(1);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    await m.settle();
    fireEvent.pointerDown(button);
    await m.click(button);
    const panel = flyout()!;
    expect(m.said(panel).actions).toEqual([m.t("engine_details")]);
    await act(async () => m.connections.get(LAB.id)!.connect());
    await m.settle();
    expect(flyout()).toBe(panel);
    expect(avatar().dataset.color).toBe("red");
    expect(avatar().querySelector("[stroke-dasharray]")).toBeNull();
    expect(button.getAttribute("aria-label")).toContain(m.t("host_status_unreachable"));
    expect(m.said(panel).actions).toEqual([m.t("engine_details"), m.t("retry")]);
    fireEvent.keyDown(document.activeElement!, { key: "Tab" });
    expect(document.activeElement).toBe(panel.querySelector('[data-action="retry"]'));
    m.lab.start();
    await m.click(document.activeElement!);
    expect(flyout()).toBeNull();
    expect(trigger()).toBeNull();
    expect(avatar().dataset.color).toBe(color);
    expect(document.activeElement).toBe(menu);
  });
});

describe("creation with another engine selected", () => {
  it.each([newProjectForm, newSessionForm])("opens the failed engine's details from %s", async (form) => {
    const m = await mount({ work: true, lab: "stopped" });
    act(() => m.app.navigation.select(sessionRef(STUDIO.id, "studio-s")));
    act(() => form(m.app.client).show({ engineId: LAB.id }));
    await m.settle();
    const explanation = document.querySelector<HTMLElement>(`[data-offline-engine="${LAB.id}"] .koe-engine-explanation`)!;
    expect(m.said(explanation)).toMatchObject({ name: "lab", state: m.t("host_status_unreachable") });
    await m.click(within(explanation).getByRole("button", { name: m.t("engine_details") }));
    expect(m.app.navigation.state.value).toMatchObject({ settings: [{ kind: "engine", id: LAB.id }] });
    expect(document.querySelector("[data-offline-engine]")).toBeNull();
  });
});

describe("continuity while both engines are down", () => {
  it("hands a changed certificate from the flyout to a single pairing form for the original address", async () => {
    const m = await mount({ work: true });
    act(() => m.app.navigation.select(sessionRef(LAB.id, "lab-s")));
    m.lab.stop();
    await m.settle();
    m.transport.listen({ kind: "tcp", hosts: LAB.hosts, port: LAB.port, spkiSha256: LAB.spkiPin }, m.lab, { spkiSha256: "ee".repeat(32) });
    m.lab.start();
    act(() => m.connections.get(LAB.id)!.connect());
    await m.settle();
    await m.click(document.querySelector("button.koe-avatar-target")!);
    await m.click(document.querySelector('.koe-connection-flyout [data-action="pair-again"]')!);
    expect(document.querySelector(".koe-connection-flyout")).toBeNull();
    const dialog = m.view.getByRole("dialog");
    expect((within(dialog).getByLabelText(m.t("engines_add_address")) as HTMLInputElement).value).toBe(LAB.hosts[0] + ":" + LAB.port);
  });

  it("the title menu still opens the selected engine’s settings with no connection", async () => {
    const m = await mount({ work: true });
    act(() => m.app.navigation.select(sessionRef(LAB.id, "lab-s")));
    m.lab.stop();
    await m.settle();
    await m.click(document.querySelector('[data-action="session-title"]')!);
    await m.click(document.querySelector('.koe-session-actions [data-action="engine-details"]')!);
    expect(document.querySelector(`.koe-engine-page[data-engine-id="${LAB.id}"]`)).not.toBeNull();
    expect(document.querySelector(".koe-session-actions")).toBeNull();
  });

  it("opens another engine’s actual settings from its list while the avatar belongs to the selected session", async () => {
    const m = await mount({ work: true });
    act(() => m.app.navigation.select(sessionRef(STUDIO.id, "studio-s")));
    m.lab.stop();
    await m.settle();
    const shown = await m.explain(LAB.id);
    await m.click(within(shown).getByRole("button", { name: m.t("engine_details") }));
    expect(document.querySelector(`.koe-engine-page[data-engine-id="${LAB.id}"]`)).not.toBeNull();
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(STUDIO.id, "studio-s"));
  });

  it.each([false, true])("keeps the thread and sends once to its engine after changing focus (Koe %s)", async koe => {
    const title = koe ? "Koe" : "Synchronize offline changes across every project and verify the resulting order ".repeat(3);
    const m = await mount({ work: true, koe, title });
    const ref = sessionRef(LAB.id, "lab-s");
    const focus = sessionRef(STUDIO.id, "studio-s");
    act(() => m.app.navigation.select(ref));
    await m.settle();
    const input = document.querySelector<HTMLTextAreaElement>(".koe-chat-input")!;
    const answer = m.view.getByText("Queue checked");
    const name = document.querySelector(".koe-session-title-name")!;
    const group = m.group(LAB.id);
    expect(name.textContent).toBe(title);
    m.studio.stop();
    await m.settle();
    expect(input.placeholder).toBe(m.t("chat_message_hint"));
    m.lab.stop();
    await m.settle();
    expect(input.placeholder).toBe(m.t("chat_bar_offline_hint"));
    act(() => m.connections.get(LAB.id)!.connect());
    await m.settle();
    expect(input.placeholder).toBe(m.t("chat_bar_offline_hint"));
    expect([name, answer, group, input].every(node => node.isConnected)).toBe(true);
    expect(name.textContent).toBe(title);
    expect(group.querySelector(".koe-engine-name")?.textContent).toBe("lab");
    expect(document.querySelector('[data-action="clear-context"]:disabled')).not.toBeNull();
    fireEvent.change(input, { target: { value: "Verify again" } });
    await m.click(document.querySelector('[data-action="send"]')!);
    expect(document.querySelector('.koe-chat-delivery[data-mark="queued"]')).not.toBeNull();
    act(() => m.app.navigation.select(focus));
    m.studio.start();
    act(() => m.connections.get(STUDIO.id)!.connect());
    await m.settle();
    expect(m.lab.sessionSends).toHaveLength(0);
    m.lab.start();
    act(() => m.connections.get(LAB.id)!.connect());
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(focus);
    expect(m.lab.sessionSends).toMatchObject([{ sessionId: ref.sessionId, text: "Verify again" }]);
    expect(m.studio.sessionSends).toHaveLength(0);
    expect(m.own.sessionSends).toHaveLength(0);
  });
});

describe("ordered connection announcements", () => {
  const frame = () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()));
  it("announces the attempt, failure, recovery and a new reason once, across two retries and multiple surfaces", async () => {
    const m = await mount({ work: true });
    await frame();
    await frame();
    const regions = m.view.container.querySelectorAll<HTMLElement>(`[aria-live="polite"][data-announce-engine="${LAB.id}"]`);
    expect(regions).toHaveLength(1);
    const region = regions[0]!;
    expect(region.firstElementChild?.tagName).toBe("DIV");
    const label = (state: string) => m.t("engine_status_label", "lab", state);
    expect(region.textContent).toBe(label(m.t("engine_state_connected")));
    const emitted: string[] = [];
    const observer = new MutationObserver(records => {
      for (const record of records) emitted.push(record.addedNodes[0]!.textContent!);
    });
    observer.observe(region, { childList: true });
    act(() => m.app.navigation.select(sessionRef(LAB.id, "lab-s")));
    const connect = async () => {
      await act(async () => m.connections.get(LAB.id)!.connect());
      await m.settle();
    };
    m.lab.stop();
    await m.settle();
    await m.explain(LAB.id);
    await connect();
    await connect();
    await connect();
    await frame();
    const attempt = label(m.t("engine_notice_reconnecting"));
    const failed = label(m.t("engine_notice_failed", m.t("host_status_unreachable")));
    expect(emitted).toEqual([attempt, failed]);
    m.lab.start();
    await connect();
    await frame();
    expect(emitted).toEqual([attempt, failed, label(m.t("engine_state_connected"))]);
    m.lab.stop();
    await m.settle();
    await connect();
    const avatar = m.view.container.querySelector<HTMLButtonElement>("button.koe-avatar-target")!;
    expect(avatar.hasAttribute("aria-haspopup")).toBe(false);
    await m.click(avatar);
    const panel = document.querySelector<HTMLElement>(".koe-connection-flyout")!;
    m.lab.closeOnHello = { code: "protocol_incompatible", message: "test" };
    m.lab.start();
    await connect();
    await frame();
    expect(document.querySelector(".koe-connection-flyout")).toBe(panel);
    expect(m.said(panel).state).toBe(m.t("host_status_update_koecode"));
    expect(emitted.slice(3)).toEqual([attempt, failed, label(m.t("engine_notice_failed", m.t("host_status_update_koecode")))]);
    await m.click(within(panel).getByRole("button", { name: m.t("update") }));
    expect(m.openUrl).toHaveBeenCalledOnce();
    expect(panel.isConnected).toBe(false);
    expect(document.activeElement).toBe(avatar);
    act(() => m.registry.allowSeveral(false));
    await m.settle();
    expect(region.isConnected).toBe(false);
    expect(document.querySelector(".koe-connection-flyout")).toBeNull();
    expect(m.view.container.querySelectorAll("[data-announce-engine]")).toHaveLength(1);
    observer.disconnect();
  });
});

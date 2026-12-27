/*
 * The welcome's steps of this feature in the window, with fixed states: the own engine's supervisor (a double), the own
 * fake engine's agent catalogue (`agents.list`), its agent settings (`agents.settings`), and its
 * remote access (a double). The app is composed as the real entry composes it, with the welcome shown on its empty profile. Also Settings › Devices › «Acceso remoto».
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, type EngineSupervisor, type Feature, FeatureStores, MemoryFiles, type OwnEngineStatus, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { type Language, TEXT_TABLES, createTexts } from "@koe/texts";
import { type AgentSettings, type CatalogAgent, type EngineInfo, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, describe, expect, it } from "vitest";
import { WELCOME_AGENT_ICON_SIZE, WELCOME_STEP_ORDER, bindEngines, closeLinkDevice, enginesFeature } from "../src/index";
import { FakeDevices, FakeRemoteAccess, type FakeRemoteAccessOptions } from "../src/testing";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";
/** «Vincula tu móvil»'s common source, read where it is (../assets/mobile-apps). */
const MOBILE_APPS = resolve(import.meta.dirname, "..", "..", "..", "..", "assets", "mobile-apps");
interface SourceStore {
  id: string;
  listing: Record<Language, string>;
  badge: Record<Language, { file: string; text: string; width: number; height: number }>;
}
const SOURCE = JSON.parse(readFileSync(resolve(MOBILE_APPS, "stores.json"), "utf8")) as { stores: SourceStore[] };
const OWN_INFO: EngineInfo = { engineId: "6f1c0000-0000-4000-8000-000000000001", engineName: "laptop", kind: "linux", os: "linux", arch: "amd64", engineVersion: "0.4.2" };
/** The page the engine gives to install each agent it ships with (`install_url`). */
const PAGE: Readonly<Record<string, string>> = {
  claude_code: "https://code.claude.com/docs/en/setup",
  codex: "https://github.com/openai/codex",
  opencode: "https://opencode.ai/docs",
  gemini: "https://github.com/google-gemini/gemini-cli",
  copilot: "https://github.com/github/copilot-cli",
  grok: "https://x.ai/cli",
};
const NATIVE = new Set(["claude_code", "codex", "opencode"]);
/** A catalogue entry of the own engine, with its install page when the engine ships it. */
const agent = (id: string, name: string, installed = true): CatalogAgent => ({
  id,
  name,
  provider: NATIVE.has(id) ? (id as CatalogAgent["provider"]) : "acp",
  origin: id.startsWith("user-") ? "user" : "included",
  installed,
  login: "unchecked",
  ...(PAGE[id] === undefined ? {} : { installUrl: PAGE[id] }),
});
/** The engine's catalogue, in its order, with `installed` the ids found on the machine. */
const catalogue = (...installed: string[]): CatalogAgent[] =>
  [
    agent("claude_code", "Claude Code"),
    agent("opencode", "OpenCode"),
    agent("codex", "Codex"),
    agent("gemini", "Gemini CLI"),
    agent("copilot", "GitHub Copilot CLI"),
    agent("grok", "Grok Build"),
  ].map((entry) => ({ ...entry, installed: installed.includes(entry.id) }));
const SOME_INSTALLED = catalogue("claude_code", "codex");
/** The engine's agent settings, with `sessionAgent` its default agent of new sessions (its own rule: none saved). */
const settingsOf = (sessionAgent: string): AgentSettings => ({ sessionAgent, planAgent: sessionAgent, coAuthorship: false, agents: [] });

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeLinkDevice();
});

/** The supervisor of the own engine, with a fixed status the test changes. */
class FakeSupervisor implements EngineSupervisor {
  reads = 0;
  private readonly listeners = new Set<(status: OwnEngineStatus) => void>();
  now: OwnEngineStatus;
  constructor(now: OwnEngineStatus) {
    this.now = now;
  }
  status(): Promise<OwnEngineStatus> {
    this.reads++;
    return Promise.resolve(this.now);
  }
  ensures = 0;
  ensure(): Promise<OwnEngineStatus> {
    this.ensures++;
    return this.status();
  }
  onChange(listener: (status: OwnEngineStatus) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }
  emit(status: OwnEngineStatus): void {
    this.now = status;
    for (const listener of this.listeners) listener(status);
  }
}

interface MountOptions {
  info?: EngineInfo;
  /** The own engine's catalogue. */
  agents?: CatalogAgent[];
  /** The own engine's default agent of new sessions ; null: the engine fails to say it. */
  sessionAgent?: string | null;
  supervisor?: FakeSupervisor | null;
  ownConnected?: boolean;
  /** Other features beside the engines' (a voice step). */
  features?: Feature[];
  /** Opens on Settings instead of the welcome. */
  settings?: boolean;
  /** The own engine's remote access. */
  remote?: FakeRemoteAccessOptions;
  /** The app's language; Spanish unless said. */
  language?: Language;
}

async function mount(o: MountOptions = {}) {
  const transport = new FramePipe();
  const devices = new FakeDevices({ hosts: ["192.168.1.20", "equipo.tailnet.ts.net"] });
  const remote = o.remote === undefined ? undefined : new FakeRemoteAccess(o.remote);
  const catalog = { agents: o.agents ?? SOME_INSTALLED, sessionAgent: o.sessionAgent === undefined ? "claude_code" : o.sessionAgent };
  const own = new FakeEngine({ engine: o.info ?? OWN_INFO, domains: remote === undefined ? [devices] : [devices, remote] });
  own.handle(RpcMethods.AgentsList, () => ({ agents: catalog.agents }));
  own.handle(RpcMethods.AgentsSettings, () => {
    if (catalog.sessionAgent === null) throw new FakeRpcError("internal");
    return { settings: settingsOf(catalog.sessionAgent) };
  });
  transport.listen({ kind: "unix", path: SOCKET }, own);
  const registry = await EngineRegistry.load(new InMemoryEngineStore([]));
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature, ...(o.features ?? [])]);
  const texts = createTexts(o.language ?? "es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  const policy = reconnectPolicy({ initialDelayMs: 60_000, maxDelayMs: 600_000 });
  const connections = EngineConnections.create({ registry, dialer, client, policy, logger: () => {} });
  const state = ClientStore.following(connections, registry, { os: "linux", logger: () => {} });
  const dispatcher = new ClientDispatcher(state, { logger: () => {} });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const supervisor = o.supervisor === null ? undefined : (o.supervisor ?? new FakeSupervisor({ state: "started", pid: 4242 }));
  const app = new App({ composition, client: state, dispatcher, stores, texts, logger: () => {}, welcome: o.settings !== true, ...(supervisor === undefined ? {} : { supervisor }) });
  const opened: string[] = [];
  const unbind = bindEngines({
    registry,
    connections,
    dialer,
    client,
    logger: () => {},
    identity: async () => ({ storage: "keyring", state: "ready" }),
    openUrl: async (url) => {
      opened.push(url);
    },
  });
  const stopFeatures = app.start();
  connections.start();
  if (o.ownConnected !== false) registry.setOwnSocket(SOCKET);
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
  if (o.settings === true) {
    await act(async () => {
      app.navigate({ kind: "settings", category: "engines", engineId: "own" });
    });
    await settle();
  }
  const t = texts.t;
  const container = view.container;
  const page = () => container.querySelector<HTMLElement>(".koe-welcome-page")!;
  const action = (name: string, within: HTMLElement = container) => within.querySelector<HTMLButtonElement>(`[data-action="${name}"]`);
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  /** Goes from the welcome's first page to the page of step `id`, checking that no page held «Siguiente». */
  const goTo = async (id: string) => {
    if (page().dataset["page"] === "start") await click(action("start")!);
    for (let i = 0; i < 10 && page().dataset["page"] !== id; i++) {
      const next = action("next");
      expect(next, `«Siguiente» on ${page().dataset["page"]}`).not.toBeNull();
      expect(next!.disabled, `«Siguiente» held on ${page().dataset["page"]}`).toBe(false);
      await click(next!);
    }
    expect(page().dataset["page"]).toBe(id);
  };
  /** The ids of the agents of a list of the step (`installed`, `others`), in order. */
  const listed = (list: string) => [...page().querySelectorAll<HTMLElement>(`[data-list="${list}"] [data-agent]`)].map((row) => row.dataset["agent"]);
  const row = (id: string) => page().querySelector<HTMLElement>(`[data-agent="${id}"]`)!;
  const detail = (id: string) => row(id).querySelector<HTMLElement>('[data-text="detail"]')?.textContent ?? null;
  /** The own engine's socket found: the app connects to it. */
  const connectOwn = () => registry.setOwnSocket(SOCKET);
  /** What «Tus agentes» shows: `found`, `none`, `searching`, `engine_failed` or `no_catalog`. */
  const shows = () => page().querySelector<HTMLElement>(".koe-welcome-agents")?.dataset["state"];
  return { catalog, own, devices, remote, app, t, settle, container, page, action, click, goTo, listed, row, detail, opened, supervisor, view, connectOwn, shows };
}

describe("the welcome's steps", () => {
  it.each([
    { login: "unchecked", passed: true, result: "ready" },
    { login: "unchecked", passed: false, result: "voice" },
    { login: "required", passed: false, result: "agent" },
    { login: "required", passed: true, result: "agent" },
  ] as const)("summarizes login $login and trial $passed", async ({ login, passed, result }) => {
    const voice: Feature = {
      id: "voice-test",
      onboardingSteps: [{
        id: "voice.test", order: WELCOME_STEP_ORDER.voiceTest, skippable: true,
        render: ({ setReady }) => <button type="button" data-action="pass" onClick={() => setReady(true)} />,
      }],
    };
    const m = await mount({ agents: [{ ...agent("codex", "Codex"), login }], features: [voice] });
    await m.goTo("voice.test");
    if (passed) await m.click(m.action("pass")!);
    await m.goTo("finish");
    expect(m.page().dataset["result"]).toBe(result);
    expect(m.page().querySelector('[data-summary="voice"]')?.getAttribute("data-state")).toBe(passed ? "ok" : "missing");
  });

  it.each([true, false])("shows the engine default and paired mobile from current data (configured: %s)", async (configured) => {
    const m = await mount({ agents: configured ? catalogue("claude_code", "codex") : catalogue(), sessionAgent: "codex" });
    m.devices.devices.push({
      deviceId: "desktop", name: "Laptop", pairedAt: 1, connected: true,
      client: { kind: "desktop_app", deviceName: "Laptop", appVersion: "1" },
    });
    if (configured) m.devices.devices.push({
      deviceId: "phone", name: "Pixel", pairedAt: 2, connected: false,
      client: { kind: "android", deviceName: "Pixel", appVersion: "1" },
    });
    await m.goTo("finish");
    const rows = [...m.page().querySelectorAll<HTMLElement>("[data-summary]")];
    expect(rows.map((row) => row.dataset["summary"])).toEqual(["agent", "voice", "phone"]);
    expect(rows.map((row) => row.dataset["state"])).toEqual(configured ? ["ok", "missing", "ok"] : ["missing", "missing", "missing"]);
    if (configured) {
      expect(rows[0]?.textContent).toContain("Codex");
      expect(rows[2]?.textContent).toContain("Pixel");
    }
  });

  it("go between the welcome's first and last pages in their order, and none holds «Siguiente»", async () => {
    const m = await mount();
    const pages: string[] = [m.page().dataset["page"]!];
    await m.click(m.action("start")!);
    while (m.action("next") !== null) {
      pages.push(m.page().dataset["page"]!);
      expect(m.action("next")!.disabled, `«Siguiente» held on ${pages.at(-1)}`).toBe(false);
      await m.click(m.action("next")!);
    }
    pages.push(m.page().dataset["page"]!);
    expect(pages).toEqual(["start", "engines.agents", "engines.link-phone", "finish"]);
  });

  it("leave the voice test's place free between «Tus agentes» and linking the phone, with no remote access step", async () => {
    const voice: Feature = { id: "voice-test", onboardingSteps: [{ id: "voice.test", order: WELCOME_STEP_ORDER.voiceTest, render: () => null }] };
    const m = await mount({ features: [voice] });
    const ids = m.app.composition.onboardingSteps.map((step) => step.id);
    expect(ids).toEqual(["engines.agents", "voice.test", "engines.link-phone"]);
  });
});

describe("«Tus agentes»", () => {
  it("shows the installed agents with their icon and a check, the engine's default marked, and nothing of the engine", async () => {
    const m = await mount();
    await m.goTo("engines.agents");
    expect(m.page().querySelector("h1")?.textContent).toBe(m.t("welcome_agents_title"));
    expect(m.page().textContent).toContain(m.t("welcome_agents_found"));
    expect(m.shows()).toBe("found");
    expect(m.listed("installed")).toEqual(["claude_code", "codex"]);
    for (const id of ["claude_code", "codex"]) {
      expect(m.row(id).dataset["state"], id).toBe("ok");
      expect(m.row(id).querySelector('[data-icon="image"]')?.getAttribute("style"), id).toContain(`width: ${WELCOME_AGENT_ICON_SIZE}px`);
      expect(m.row(id).querySelector('[data-icon="checkmark.circle.fill"]'), id).not.toBeNull();
      expect(m.action("install", m.row(id)), id).toBeNull();
    }
    expect(m.detail("claude_code")).toBe(m.t("welcome_agents_default"));
    expect(m.detail("codex")).toBeNull();
    expect(m.page().textContent).toContain(m.t("welcome_agents_default_hint", m.t("settings")));
    // The engine works: it is not on the page.
    expect(m.page().querySelector("[data-engine-error]")).toBeNull();
    expect(m.page().textContent).not.toContain(m.t("own_engine_started"));
    // Nothing to choose: the default is the engine's, and nothing is sent to change it.
    expect(m.page().querySelector('input, select, [role="radio"]')).toBeNull();
    expect(m.own.calls.some((call) => call.rpc.method === RpcMethods.AgentsUpdateSettings.name)).toBe(false);
    expect(m.action("next")!.disabled).toBe(false);
    expect(m.action("next")!.dataset["variant"]).toBe("primary");
  });

  it("shows each agent's version under its name, before the default's mark, and nothing for one without it", async () => {
    const [claude, codex, ...rest] = SOME_INSTALLED;
    const m = await mount({ agents: [{ ...claude!, version: "2.1.340" }, codex!, ...rest] });
    await m.goTo("engines.agents");
    expect(m.detail("claude_code")).toBe(`2.1.340${m.t("welcome_agents_default")}`);
    expect(m.detail("codex")).toBeNull();
  });

  it("keeps the other agents of the catalogue folded behind «Ver otros agentes», each with the engine's install page", async () => {
    const m = await mount();
    await m.goTo("engines.agents");
    const more = m.action("other-agents")!;
    expect(more.textContent).toBe(m.t("welcome_agents_show_others", 4));
    expect(more.getAttribute("aria-expanded")).toBe("false");
    expect(m.listed("others")).toEqual([]);

    await m.click(more);
    expect(m.action("other-agents")!.getAttribute("aria-expanded")).toBe("true");
    expect(m.action("other-agents")!.textContent).toBe(m.t("welcome_agents_hide_others"));
    expect(m.listed("others")).toEqual(["opencode", "gemini", "copilot", "grok"]);
    await m.click(m.action("install", m.row("gemini"))!);
    await m.click(m.action("install", m.row("grok"))!);
    expect(m.opened).toEqual([PAGE["gemini"], PAGE["grok"]]);
  });

  it("without Claude Code, marks the engine's default among the installed ones and offers Claude Code with the others", async () => {
    const m = await mount({ agents: catalogue("codex", "gemini"), sessionAgent: "codex" });
    await m.goTo("engines.agents");
    expect(m.listed("installed")).toEqual(["codex", "gemini"]);
    expect(m.detail("codex")).toBe(m.t("welcome_agents_default"));
    expect(m.detail("gemini")).toBeNull();
    expect(m.page().querySelector(".koe-welcome-recommended")).toBeNull();
    await m.click(m.action("other-agents")!);
    expect(m.listed("others")).toEqual(["claude_code", "opencode", "copilot", "grok"]);
    await m.click(m.action("install", m.row("claude_code"))!);
    expect(m.opened).toEqual([PAGE["claude_code"]]);
  });

  it("with none installed, says to install one and puts Claude Code first, with its «Instalar»", async () => {
    const m = await mount({ agents: catalogue() });
    await m.goTo("engines.agents");
    expect(m.shows()).toBe("none");
    expect(m.page().textContent).toContain(m.t("welcome_agents_none"));
    expect(m.listed("installed")).toEqual([]);
    expect(m.listed("featured")).toEqual(["claude_code", "codex", "opencode", "copilot"]);
    const recommended = m.row("claude_code");
    expect(recommended.dataset["agent"]).toBe("claude_code");
    expect(recommended.textContent).toContain(m.t("welcome_agents_recommended"));
    const install = m.action("install", recommended)!;
    expect(install.dataset["variant"]).toBe("primary");
    // One primary button on the page: «Siguiente» steps back while «Instalar» is there.
    expect(m.action("next")!.dataset["variant"]).toBe("default");
    expect(m.container.querySelectorAll('button[data-variant="primary"]')).toHaveLength(1);
    await m.click(install);
    expect(m.opened).toEqual([PAGE["claude_code"]]);
    // Claude Code is not repeated among the others.
    await m.click(m.action("other-agents")!);
    expect(m.listed("others")).toEqual(["gemini", "grok"]);
    // Nothing installed does not hold the welcome.
    expect(m.action("next")!.disabled).toBe(false);
  });

  it("does not count as ready an installed agent the engine cannot run: its reason, no check and no «Instalar»", async () => {
    const outdated = (...installed: string[]) =>
      catalogue(...installed).map((entry) => (entry.id === "claude_code" ? { ...entry, version: "1.0.0", unavailable: { code: "unknown_code", text: "Claude Code 1.0.0 is too old" } } : entry));
    const m = await mount({ agents: outdated("claude_code", "codex") });
    await m.goTo("engines.agents");
    expect(m.listed("installed")).toEqual(["codex"]);
    await m.click(m.action("other-agents")!);
    const checks = () => {
      expect(m.detail("claude_code")).toBe("Claude Code 1.0.0 is too old");
      expect(m.row("claude_code").dataset["state"]).toBe("missing");
      expect(m.row("claude_code").querySelector(".koe-requirement-mark")!.children).toHaveLength(0);
    };
    checks();

    m.catalog.agents = outdated("claude_code");
    await m.click(m.action("check-again", m.page())!);
    expect(m.shows()).toBe("none");
    checks();
    expect(m.action("next")!.dataset["variant"]).toBe("primary");
  });

  it("reads the catalogue again on «Volver a buscar»: an agent installed meanwhile shows with its check", async () => {
    const m = await mount({ agents: catalogue() });
    await m.goTo("engines.agents");
    expect(m.shows()).toBe("none");
    const listCalls = () => m.own.calls.filter((call) => call.rpc.method === RpcMethods.AgentsList.name).length;
    const asked = listCalls();

    m.catalog.agents = catalogue("claude_code");
    await m.click(m.action("check-again", m.page())!);
    expect(listCalls()).toBe(asked + 1);
    expect(m.shows()).toBe("found");
    expect(m.listed("installed")).toEqual(["claude_code"]);
    expect(m.detail("claude_code")).toBe(m.t("welcome_agents_default"));
    // Nothing to install first any more: «Siguiente» is the primary button again.
    expect(m.action("next")!.dataset["variant"]).toBe("primary");
  });

  it("lists whatever the engine's catalogue has: an agent the app does not know, with the generic icon and no install page", async () => {
    const m = await mount({ agents: [...catalogue("claude_code"), agent("user-qwen-code", "Qwen Code", true), agent("newcomer", "Newcomer CLI", false)] });
    await m.goTo("engines.agents");
    expect(m.listed("installed")).toEqual(["claude_code", "user-qwen-code"]);
    expect(m.row("user-qwen-code").querySelector('[data-icon="image"]')).not.toBeNull();
    await m.click(m.action("other-agents")!);
    expect(m.listed("others")).toContain("newcomer");
    expect(m.action("install", m.row("newcomer"))).toBeNull();
  });

  it("when the own engine failed, offers recovery, and «Volver a buscar» starts it", async () => {
    const supervisor = new FakeSupervisor({ state: "error", reason: { kind: "binary_missing", message: "no engine in the bundle" } });
    const m = await mount({ supervisor, ownConnected: false });
    await m.goTo("engines.agents");
    const error = m.page().querySelector<HTMLElement>("[data-engine-error]")!;
    expect(error).not.toBeNull();
    expect(error.textContent).toContain(m.t("welcome_engine_failed"));
    // The reason once, as a sentence: not the supervisor's «Error: …» again under the title.
    expect(error.querySelector("[data-text=reason]")).toBeNull();
    expect(error.textContent).not.toContain(m.t("engine_state_failed"));
    expect(m.page().querySelector("[data-agent]")).toBeNull();
    expect(m.action("next")!.disabled).toBe(false);

    const ensured = supervisor.ensures;
    await m.click(m.action("check-again", error)!);
    expect(supervisor.ensures).toBe(ensured + 1);
  });

  it("while the own engine starts, looks for the agents, and shows them once it is connected", async () => {
    const supervisor = new FakeSupervisor({ state: "starting" });
    const m = await mount({ supervisor, ownConnected: false });
    await m.goTo("engines.agents");
    expect(m.shows()).toBe("searching");
    expect(m.page().textContent).toContain(m.t("welcome_agents_searching"));
    expect(m.page().querySelector("[data-engine-error]")).toBeNull();

    await act(async () => supervisor.emit({ state: "started", pid: 4242 }));
    m.connectOwn();
    await m.settle();
    expect(m.shows()).toBe("found");
    expect(m.listed("installed")).toEqual(["claude_code", "codex"]);
  });

  it("while the default agent is unknown, marks none", async () => {
    const m = await mount({ sessionAgent: null });
    await m.goTo("engines.agents");
    expect(m.listed("installed")).toEqual(["claude_code", "codex"]);
    expect(m.detail("claude_code")).toBeNull();
    expect(m.page().textContent).not.toContain(m.t("welcome_agents_default_hint", m.t("settings")));
  });
});

describe("the link-the-phone step", () => {
  it("opens the same «Vincular dispositivo» window on the own engine, and the welcome goes on after it", async () => {
    const m = await mount();
    await m.goTo("engines.link-phone");
    expect(m.page().querySelector("h1")?.textContent).toBe(m.t("welcome_link_phone_title"));
    // The shared dialog renders in the overlay layer, under document.body.
    expect(within(document.body).queryByRole("dialog", { name: m.t("engine_card_window_title") })).toBeNull();

    await m.click(m.action("link-phone")!);
    const sheet = within(document.body).getByRole("dialog", { name: m.t("engine_card_window_title") });
    expect(m.devices.windows).toHaveLength(1);
    // The QR only: no addresses and no Tailscale (639e2b11).
    expect(sheet.querySelector(".koe-link-device-qr svg")).not.toBeNull();
    expect(sheet.querySelector("[data-host], [data-warning]")).toBeNull();

    await m.click(within(sheet).getByRole("button", { name: m.t("cancel") }));
    expect(within(document.body).queryByRole("dialog", { name: m.t("engine_card_window_title") })).toBeNull();

    await m.click(m.action("next")!);
    expect(m.page().dataset["page"]).toBe("finish");
  });

  it("shows the devices over the title, the short text, the stores' badges, «Vincular dispositivo» and that it is optional, in that order", async () => {
    const m = await mount();
    await m.goTo("engines.link-phone");
    const page = m.page().querySelector<HTMLElement>(".koe-link-phone-step")!;
    const parts = [...page.children].map((child) =>
      child.matches(".koe-devices-art") ? "art" : child.matches("h1") ? "title" : child.matches(".koe-ui-onboarding-subtitle") ? "text" : child.matches(".koe-link-phone-stores") ? "badges" : child.matches('[data-action="link-phone"]') ? "link" : child.matches(".koe-requirements-hint") ? "optional" : null,
    );
    expect(parts.filter((part) => part !== null)).toEqual(["art", "title", "text", "badges", "link", "optional"]);
    // No icon on its own over the title: the illustration is the art.
    expect(page.querySelector(".koe-ui-onboarding-symbol")).toBeNull();
    expect(page.querySelector(".koe-ui-onboarding-subtitle")?.textContent).toBe(m.t("welcome_link_phone_message"));
    expect(m.t("welcome_link_phone_message")).toBe("Usa tus sesiones desde el móvil: instala KoeCode y escanea el código.");
    // «En tu móvil», without naming iPhone, iPad or Android, in every language.
    for (const language of ["es", "en"] as const) {
      expect(TEXT_TABLES[language]["welcome_link_phone_message"]).not.toMatch(/iPhone|iPad|Android/);
    }
  });

  for (const language of ["es", "en"] as const) {
    it(`links each store's listing in ${language} with its official badge in ${language}, the App Store's first, both 40 px high`, async () => {
      const m = await mount({ language });
      await m.goTo("engines.link-phone");
      const links = within(m.page()).getAllByRole("link");
      expect(links.map((link) => link.dataset["store"])).toEqual(["app_store", "google_play"]);
      for (const [link, store] of links.map((link, i) => [link, SOURCE.stores[i]!] as const)) {
        // The listing in the app's language: the App Store's storefront, Google Play's hl.
        expect(link.getAttribute("href")).toBe(store.listing[language]);
        expect(link.getAttribute("href")).toMatch(store.id === "app_store" ? new RegExp(`^https://apps\\.apple\\.com/${language === "es" ? "es" : "us"}/app/`) : new RegExp(`[?&]hl=${language}$`));
        // Named by what its badge says, in the app's language.
        expect(within(m.page()).getByRole("link", { name: store.badge[language].text })).toBe(link);
        const badge = link.querySelector("img")!;
        expect(badge.getAttribute("src")).toContain(store.badge[language].file.replace("badges/", ""));
        expect(Number(badge.getAttribute("height"))).toBe(40);
        expect(Number(badge.getAttribute("width"))).toBeCloseTo((40 * store.badge[language].width) / store.badge[language].height, 6);
      }
      const names = language === "es" ? ["Consíguelo en el App Store", "Descargar en Google Play"] : ["Download on the App Store", "Get it on Google Play"];
      expect(links).toEqual(names.map((name) => within(m.page()).getByRole("link", { name })));
    });
  }

  it("opens a badge's listing in the system's browser, never in the window", async () => {
    const m = await mount();
    await m.goTo("engines.link-phone");
    for (const link of within(m.page()).getAllByRole("link")) {
      // fireEvent.click answers false when the click's default (following the link in the window) was prevented.
      let followed = true;
      await act(async () => {
        followed = fireEvent.click(link);
      });
      expect(followed).toBe(false);
    }
    expect(m.opened).toEqual(SOURCE.stores.map((store) => store.listing.es));
    expect(m.page().dataset["page"]).toBe("engines.link-phone");
  });


  it("can be skipped without linking anything", async () => {
    const m = await mount();
    await m.goTo("engines.link-phone");
    expect(m.page().textContent).toContain(m.t("welcome_link_phone_later", m.t("settings"), m.t("settings_engines")));
    await m.click(m.action("next")!);
    expect(m.page().dataset["page"]).toBe("finish");
    expect(m.devices.windows).toHaveLength(0);
    await m.click(m.action("finish")!);
    expect(m.app.welcome.value).toBe(false);
  });
});

it("keeps device management without duplicate connection controls", async () => {
  const m = await mount({ settings: true });
  expect(m.container.querySelector('.koe-devices')).not.toBeNull();
  expect(m.container.querySelectorAll('[data-part="connections"]')).toHaveLength(1);
});

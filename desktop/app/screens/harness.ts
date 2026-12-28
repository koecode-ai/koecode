/*
 * Boots the app the way main.tsx does, over doubles instead of Tauri: the frame pipe with the fake engine of the
 * sample world on the own engine's socket, a supervisor that says the engine started, the core's platform commands
 * over maps (FakePlatformIpc, the app tests' double), fake notifications and no menu. The features are the app's
 * (src/features.ts) with voice over its page double (voice.ts) and the Web tab's page webviews over theirs (they draw
 * nothing, so the tab's surface stays empty), and the Files tab's folder of copies over memory (previews.ts); the
 * others that need the core (the folder picker) find no Tauri and show their unavailable state. The account is the
 * world's, over the page's own core (account.ts).
 */
import { FakeRemoteAccess } from "@koe/engines/testing";
import { Distribution, TauriDistribution, Updates, WHATS_NEW_SEEN_KEY } from "@koe/distribution";
import { FakeNotificationSystem } from "@koe/platform";
import { OWN_ENGINE_ID, reconnectPolicy } from "@koe/koewire-client";
import { setPageWebViews } from "@koe/project";
import { FakePageWebViews } from "@koe/project/testing";
import { type App, type EngineSupervisor, type Feature, type OwnEngineStatus, type SessionTabId, FakeContextMenu, inertWindowControls } from "@koe/shell";
import { type FakeEngine, FramePipe } from "@koe/testing";
import type { Language } from "@koe/texts";
import { FakePlatformIpc } from "../../packages/platform/test/fakeIpc";
import { type Booted, bootApp } from "../src/boot";
import { features } from "../src/features";
import { harnessVoiceFeature } from "./voice";
import { SAMPLE_NOW } from "./clock";
import { HARNESS_CHROME, type HarnessOs } from "./os";
import { HarnessAccountCore } from "./account";
import { HarnessPreviews } from "./previews";
import { type SampleWorld, engineOf, remoteEngineOf } from "./sample";

/** Where the own engine listens in the pipe. */
const SOCKET = "/run/user/1000/koecode/koecode.sock";

/** The engine of this computer, already started, still starting or failed (the core's supervisor in the app). */
class SampleSupervisor implements EngineSupervisor {
  private readonly state: SampleWorld["ownEngine"];
  constructor(state: SampleWorld["ownEngine"]) {
    this.state = state;
  }
  status(): Promise<OwnEngineStatus> {
    switch (this.state) {
      case "started":
        return Promise.resolve({ state: "started", pid: 4242, socket: SOCKET });
      case "starting":
        return Promise.resolve({ state: "starting" });
      case "failed":
        return Promise.resolve({ state: "error", reason: { kind: "launch_failed", message: "koecode: permission denied" } });
    }
  }
  ensure(): Promise<OwnEngineStatus> {
    return this.status();
  }
  onChange(): () => void {
    return () => {};
  }
}

/**
 * The app's feature `feature`, or its harness version: voice over its page double, the project's pages over `pages`
 * (as on Linux: a remote engine's page carries its loopback through the tunnel).
 */
function harnessFeature(feature: Feature, pages: FakePageWebViews, voice: Feature): Feature {
  if (feature.id === voice.id) return voice;
  if (feature.id !== "project") return feature;
  return {
    ...feature,
    // Before the feature makes the app's pages.
    start: (app) => {
      setPageWebViews(app.client, pages);
      return feature.start?.(app);
    },
  };
}

/** What a screen's `open` gets: the booted app, the fake engine and the world it serves, and a few helpers. */
export interface ScreenContext {
  readonly app: App;
  readonly booted: Booted;
  readonly engine: FakeEngine;
  readonly remote: FakeEngine | undefined;
  readonly pipe: FramePipe;
  readonly world: SampleWorld;
  readonly platform: FakePlatformIpc;
  /** The Web tab's page webviews: a screen tells a page's events with `emit`. */
  readonly pageWebViews: FakePageWebViews;
  /** The Files tab's folder of copies, in memory (a screen holds a download half way with `holdFrom`). */
  readonly previews: HarnessPreviews;
  /** Lets the pipe and React deliver everything pending. */
  settle(): Promise<void>;
  /** The first element that matches `selector`, once there is one (it throws after `timeoutMs`). */
  waitFor(selector: string, timeoutMs?: number): Promise<HTMLElement>;
  /** Resolves once `done()` holds (it throws after `timeoutMs`, naming `what`). */
  waitUntil(done: () => boolean, what: string, timeoutMs?: number): Promise<void>;
  /** Resolves once the Monaco frame inside `selector` has drawn its lines (the editor and the diff load late). */
  monacoDrawn(selector: string): Promise<void>;
  /** Clicks the first element that matches `selector`, once there is one. */
  click(selector: string): Promise<void>;
  /**
   * Selects session `sessionId` of the sample engine (or of `engineId`, the remote one), on `tab` (its saved tab,
   * Agent at first, unless said).
   */
  openSession(sessionId: string, tab?: SessionTabId, engineId?: string): Promise<void>;
  /** Takes the sample engine away: it stops answering and its connection is cut, so the app has it offline. */
  offline(): Promise<void>;
}

/** Boots the app over the fake engine of `world`, in `language`, with the window chrome the core reports on `os`. */
export async function bootHarness(world: SampleWorld, language: Language, os: HarnessOs): Promise<ScreenContext> {
  // The installed app's power and login controls, without touching the host running the screenshots.
  let enabled = false;
  let linger = false;
  const version = "2.1.0";
  world.stores["distribution"] = { [WHATS_NEW_SEEN_KEY]: version, ...world.stores["distribution"] };
  Updates.flow = undefined;
  Updates.current = {
    status: async () => os === "windows"
      ? { enabled: false, off: "not_packaged", installed: "not_packaged", version, test: false }
      : { enabled: true, installed: "deb", version, test: false },
    check: async () => ({ outcome: "up_to_date" }),
    download: async () => ({ outcome: "nothing_to_install" }),
    install: async () => ({ outcome: "nothing_to_install" }),
    onProgress: () => () => {},
  };
  Distribution.current = new TauriDistribution({
    listen: async () => () => {},
    invoke: async (command, args) => {
      switch (command) {
        case "plugin:koe-distribution|bundled_engine_version":
          return { version: "0.4.0" };
        case "plugin:koe-distribution|engine_service":
          return { mode: "service", manager: os === "windows" ? "scheduled_task" : "systemd" };
        case "plugin:koe-distribution|linger":
          return HARNESS_CHROME[os].os === "linux" ? { enabled: linger } : { enabled: false, unavailable: "unsupported_system" };
        case "plugin:koe-distribution|set_linger":
          linger = args?.["enabled"] === true;
          return { linger: { enabled: linger } };
        case "plugin:koe-distribution|autostart":
          return { enabled, available: true };
        case "plugin:koe-distribution|set_autostart":
          enabled = args?.["enabled"] === true;
          return { autostart: { enabled, available: true } };
        case "plugin:koe-platform|sleep_modes":
          return os === "windows" ? ["never", "idle_only"] : ["never", "idle_only", "always"];
        case "plugin:koe-platform|set_sleep_prevention":
          return;
        default:
          throw new Error(command);
      }
    },
  });
  const pipe = new FramePipe();
  const engine = engineOf(world);
  const unlisten = pipe.listen({ kind: "unix", path: SOCKET }, engine);
  const platform = new FakePlatformIpc();
  // A screen of what only Linux's app may call (`desktop_app`) has the core say Linux; the chrome stays the system's.
  platform.system = { ...HARNESS_CHROME[os], ...(world.linuxRole ? { os: "linux" as const } : {}), language, locale: language === "es" ? "es_ES.UTF-8" : "en_US.UTF-8", hostname: "sam-workstation" };
  platform.hasTray = false;
  // The paired engines in the registry (`engines.json`): the remote one answered by its own fake engine at its TCP
  // address, the offline ones by nothing.
  const paired = [...(world.remote === undefined ? [] : [world.remote]), ...world.moreRemotes, ...world.offlineEngines].map((engine) => ({
    kind: "remote",
    id: engine.engineId,
    name: engine.engineName,
    hosts: engine.hosts,
    port: engine.port,
    spkiPin: engine.spkiPin,
    addedAt: SAMPLE_NOW - 86_400_000,
    ...("forward" in engine && engine.forward ? { tailcat: engine.forward.address } : {}),
    ...("color" in engine && engine.color !== undefined ? { color: engine.color } : {}),
  }));
  let remoteEngine: FakeEngine | undefined;
  if (world.remote !== undefined) {
    const remote = world.remote;
    remoteEngine = remoteEngineOf(remote);
    if (remote.forward) {
      const listener = remoteEngine;
      const forwarder = world.extraDomains.find(domain => domain instanceof FakeRemoteAccess);
      if (forwarder) forwarder.onForward = ({ port }) => {
        pipe.listen(FramePipe.forwardAddress(port), listener, { spkiSha256: remote.spkiPin });
      };
    }
    else pipe.listen({ kind: "tcp", hosts: remote.hosts, port: remote.port, spkiSha256: remote.spkiPin }, remoteEngine);
  }
  for (const more of world.moreRemotes) {
    pipe.listen({ kind: "tcp", hosts: more.hosts, port: more.port, spkiSha256: more.spkiPin }, remoteEngineOf(more));
  }
  if (paired.length > 0) platform.roots.data.set("engines.json", new TextEncoder().encode(JSON.stringify({ version: 1, engines: paired })));
  for (const [feature, values] of Object.entries(world.stores)) {
    platform.roots.data.set(`store/${feature}.json`, new TextEncoder().encode(JSON.stringify(values)));
  }
  const pageWebViews = new FakePageWebViews();
  const previews = new HarnessPreviews().install();
  const voice = harnessVoiceFeature(os === "windows");
  const booted = await bootApp(
    features({ screenshot: true }).map((feature) => harnessFeature(feature, pageWebViews, voice)),
    {
    transport: pipe,
    ...(world.manualRetries && { policy: reconnectPolicy({ initialDelayMs: 3_600_000, maxDelayMs: 3_600_000 }) }),
    supervisor: new SampleSupervisor(world.ownEngine),
    platform,
    account: new HarnessAccountCore(world.account, os === "windows" ? "windows" : "linux"),
    notifications: Object.assign(new FakeNotificationSystem(), { permissionState: world.notificationsDisabled ? "denied" : "allowed" }),
    menu: { setAppMenu: async () => {} },
    windowControls: inertWindowControls,
    // The context menu's double: the app draws it as in the app, and a screen can pick its entries.
    contextMenu: new FakeContextMenu(),
    exit: () => {},
    appVersion: "1.0.0",
    logger: () => {},
    },
  );
  const settle = async (): Promise<void> => {
    for (let i = 0; i < 5; i++) {
      await pipe.settle();
      await nextFrame();
    }
  };
  const waitUntil = async (done: () => boolean, what: string, timeoutMs = 10_000): Promise<void> => {
    const until = performance.now() + timeoutMs;
    while (!done()) {
      if (performance.now() > until) throw new Error(`no ${what}`);
      await settle();
    }
  };
  const waitFor = async (selector: string, timeoutMs = 10_000): Promise<HTMLElement> => {
    let found: HTMLElement | null = null;
    await waitUntil(() => (found = document.querySelector<HTMLElement>(selector)) !== null, `element matches ${selector}`, timeoutMs);
    return found!;
  };
  return {
    app: booted.app,
    remote: remoteEngine,
    pipe,
    booted,
    engine,
    world,
    platform,
    pageWebViews,
    previews,
    settle,
    waitFor,
    waitUntil,
    monacoDrawn: async (selector) => {
      const frame = (await waitFor(`${selector} iframe[data-monaco-page]`)) as HTMLIFrameElement;
      // The frame is same-origin: its document is readable.
      const diff = frame.dataset["monacoPage"] === "diff";
      await waitUntil(() => {
        const page = frame.contentDocument;
        if (page?.querySelector(".monaco-editor .view-line") == null) return false;
        // A diff draws its text first and its inserted and deleted lines when the worker has compared them.
        return !diff || page.querySelector(".line-insert, .line-delete") !== null;
      }, `Monaco lines in ${selector}`);
      // Then colours, widths and scroll bars, which Monaco shows on the first layout and fades out on a timer: wait
      // until the editor has stayed the same for a second.
      let last = "";
      let since = performance.now();
      await waitUntil(() => {
        const now = frame.contentDocument?.body.innerHTML ?? "";
        if (now !== last) {
          last = now;
          since = performance.now();
        }
        return performance.now() - since >= 1000;
      }, `a settled Monaco in ${selector}`);
    },
    click: async (selector) => {
      const element = await waitFor(selector);
      // As the pointer does: its press first (a menu it opens highlights nothing, ui/inputModality), then the click.
      element.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, cancelable: true, pointerType: "mouse" }));
      // A select opens on the mouse's press, not on the click.
      if (element.getAttribute("role") === "combobox") element.dispatchEvent(new MouseEvent("mousedown", { bubbles: true, cancelable: true }));
      element.click();
      await settle();
    },
    openSession: async (sessionId, tab, engineId = OWN_ENGINE_ID) => {
      const ref = { engineId, sessionId };
      const until = performance.now() + 10_000;
      // The session list comes with the engine's first answers.
      while (booted.app.client.state.value.session(ref) === undefined) {
        if (performance.now() > until) throw new Error(`no session ${sessionId}`);
        await settle();
      }
      booted.app.navigate({ kind: "session", ref, ...(tab === undefined ? {} : { tab }) });
      await settle();
    },
    offline: async () => {
      unlisten();
      pipe.cut(OWN_ENGINE_ID);
      await waitUntil(() => booted.app.client.state.value.engines.find((each) => each.engineId === OWN_ENGINE_ID)?.isConnected !== true, "the sample engine offline");
    },
  };
}

function nextFrame(): Promise<void> {
  return new Promise((resolve) => requestAnimationFrame(() => resolve()));
}

/*
 * What the tests of the window share: a state of two engines (the own one with two projects, a remote one
 * with one session), test features with their texts, and the app mounted as the real entry mounts it.
 */
import { type ConnectionLogger, OWN_ENGINE_ID, type ReadonlyState, StateValue, type TunnelDemand } from "@koe/koewire-client";
import { ClientDispatcher, ClientStore, type DesktopOs, type EngineLinkEntry, type EnginePairings, EngineStore } from "@koe/state";
import { FakeHost, FakeLink, KoeWireFixtures, settle } from "@koe/testing";
import { type Language, TEXT_TABLES, type TextTable, createTexts } from "@koe/texts";
import type { Capability, MachineKind, Project, Session } from "@koecode/koewire";
import { type RenderResult, act, render } from "@testing-library/react";
import { App, type AppFiles, AppProvider, type ByteFiles, type EngineSupervisor, type Feature, FeatureStores, MemoryFiles, type Notifications, SHELL_STORE_IDS, Window, type WindowChrome, type WindowControls, composeApp, coreFeature } from "../src/index";

export const REMOTE = "engine-b";
export const P_APP = "11111111-1111-4111-8111-111111111111";
export const P_WEB = "22222222-2222-4222-8222-222222222222";
export const P_REMOTE = "33333333-3333-4333-8333-333333333333";
/** A session id both engines have: only its `SessionRef` tells them apart. */
export const SHARED = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
export const S_APP_2 = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
export const S_WEB = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
export const S_LOOSE = "dddddddd-dddd-4ddd-8ddd-dddddddddddd";

export interface Engine {
  readonly host: FakeHost;
  readonly link: FakeLink;
  readonly store: EngineStore;
}

export interface TwoEngines {
  readonly own: Engine;
  readonly remote: Engine;
  readonly entries: StateValue<readonly EngineLinkEntry[]>;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
}

function engine(engineId: string, projects: readonly Project[], sessions: readonly Session[], os: DesktopOs): Engine {
  const host = new FakeHost(engineId);
  host.projects = projects;
  host.sessions = sessions;
  const link = new FakeLink(host);
  // The role of the own socket is Linux's (`desktop_app`), as in the app this is the reference for.
  return { host, link, store: new EngineStore(link, { os }) };
}

/**
 * The own engine (projects «koecode app» with two sessions, one of them waiting for the user and one
 * stopped, and «web» with one; a session outside any project) and a remote one («Servidor», one session
 * whose id the own engine has too). Both connected, the own one first, as the registry orders them.
 */
export async function twoEngines(
  o: {
    connectRemote?: boolean;
    os?: DesktopOs;
    capabilities?: readonly Capability[];
    tunnels?: TunnelDemand;
    /** The pairings kept, hidden ones too (`ClientStore.forgotten`). */
    pairings?: ReadonlyState<EnginePairings>;
    /** The kind of computer each engine says it runs on (`EngineInfo.machine`); none unless said. */
    machines?: { readonly own?: MachineKind; readonly remote?: MachineKind };
  } = {},
): Promise<TwoEngines> {
  const os = o.os ?? "linux";
  const own = engine(
    OWN_ENGINE_ID,
    [KoeWireFixtures.project(P_APP, { name: "koecode app" }), KoeWireFixtures.project(P_WEB, { name: "web", color: "#3366FF" })],
    [
      KoeWireFixtures.session(SHARED, { name: "app main", projectId: P_APP, sortOrder: 0, awaitingSince: 1_000 }),
      KoeWireFixtures.session(S_APP_2, { name: "app tests", projectId: P_APP, sortOrder: 1, status: "stopped" }),
      KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2 }),
      KoeWireFixtures.session(S_LOOSE, { name: "scratch", sortOrder: 3 }),
    ],
    os,
  );
  const remote = engine(REMOTE, [KoeWireFixtures.project(P_REMOTE, { name: "backend" })], [KoeWireFixtures.session(SHARED, { name: "remote api", projectId: P_REMOTE })], os);
  const stores = new Map([own, remote].map((e) => [e.link as unknown, e.store]));
  const entries = new StateValue<readonly EngineLinkEntry[]>([
    { engineId: OWN_ENGINE_ID, name: undefined, kind: "own", link: own.link },
    { engineId: REMOTE, name: "Servidor", kind: "remote", link: remote.link },
  ]);
  const client = new ClientStore(
    entries,
    (link) => {
      const store = stores.get(link);
      if (store === undefined) throw new Error(`no store for ${link.engineId}`);
      return store;
    },
    [],
    o.tunnels,
    o.pairings,
  );
  for (const e of [own, remote]) e.host.capabilities = new Set(o.capabilities ?? []);
  own.host.machine = o.machines?.own;
  remote.host.machine = o.machines?.remote;
  own.link.connect();
  if (o.connectRemote !== false) remote.link.connect({ transport: "tcp" });
  await settle();
  return { own, remote, entries, client, dispatcher: new ClientDispatcher(client) };
}

/** The texts of the test features (`test_files`…), which the app built by {@link buildApp} has besides the catalog's. */
export const TEST_TEXTS: Readonly<Record<Language, TextTable>> = {
  en: { test_files: "Files (test)", test_git: "Git (test)", test_plan: "Plan (test)", test_about: "About (test)", test_licenses: "Licenses (test)", test_section: "Section (test)" },
  es: { test_files: "Archivos (prueba)", test_git: "Git (prueba)", test_plan: "Plan (prueba)", test_about: "Acerca de (prueba)", test_licenses: "Licencias (prueba)", test_section: "Sección (prueba)" },
};

/** The catalog's tables with {@link TEST_TEXTS}. */
export const TABLES_WITH_TEST_TEXTS: Readonly<Record<Language, TextTable>> = {
  en: { ...TEXT_TABLES.en, ...TEST_TEXTS.en },
  es: { ...TEXT_TABLES.es, ...TEST_TEXTS.es },
};

/** A test feature: `id` and what it contributes. */
export function feature(id: string, parts: Omit<Feature, "id"> = {}): Feature {
  return { id, ...parts };
}

export interface LogEntry {
  readonly event: string;
  readonly fields: Readonly<Record<string, unknown>>;
}

export interface Mounted extends RenderResult {
  readonly app: App;
  readonly engines: TwoEngines;
  readonly files: MemoryFiles;
  readonly stores: FeatureStores;
  readonly log: LogEntry[];
  readonly exits: { count: number };
  /** Lets the stores and the fakes run, inside React's `act`. */
  settle(): Promise<void>;
}

export interface MountOptions {
  readonly features?: readonly Feature[];
  readonly engines?: TwoEngines;
  readonly files?: MemoryFiles;
  readonly language?: Language;
  readonly notifications?: Notifications;
  readonly supervisor?: EngineSupervisor;
  readonly imageCache?: ByteFiles;
  /** Whether the welcome may show (the app's entry: yes; most tests: no). */
  readonly welcome?: boolean;
  /** The window's chrome and controls (the system's traffic lights and inert controls unless said). */
  readonly windowChrome?: WindowChrome;
  readonly windowControls?: WindowControls;
}

/** The app composed as the real entry composes it, without mounting the window. */
export async function buildApp(o: MountOptions = {}): Promise<Omit<Mounted, keyof RenderResult | "settle">> {
  const engines = o.engines ?? (await twoEngines());
  const files = o.files ?? new MemoryFiles();
  const composition = composeApp([coreFeature, ...(o.features ?? [])]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts(o.language ?? "es", {
    tables: TABLES_WITH_TEST_TEXTS,
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const stores = await FeatureStores.open(files as AppFiles, [...SHELL_STORE_IDS, ...composition.features.map((f) => f.id)]);
  const log: LogEntry[] = [];
  const logger: ConnectionLogger = (event, fields) => void log.push({ event, fields: fields ?? {} });
  const exits = { count: 0 };
  const app = new App({
    composition,
    client: engines.client,
    dispatcher: engines.dispatcher,
    stores,
    texts,
    logger,
    exit: () => void exits.count++,
    ...(o.notifications === undefined ? {} : { notifications: o.notifications }),
    ...(o.supervisor === undefined ? {} : { supervisor: o.supervisor }),
    ...(o.imageCache === undefined ? {} : { imageCache: o.imageCache }),
    ...(o.welcome === undefined ? {} : { welcome: o.welcome }),
    ...(o.windowChrome === undefined ? {} : { windowChrome: o.windowChrome }),
    ...(o.windowControls === undefined ? {} : { windowControls: o.windowControls }),
  });
  return { app, engines, files, stores, log, exits };
}

/** {@link buildApp} with the window painted: `<AppProvider app><Window/></AppProvider>`. */
export async function mount(o: MountOptions = {}): Promise<Mounted> {
  const built = await buildApp(o);
  const result = render(
    <AppProvider app={built.app}>
      <Window />
    </AppProvider>,
  );
  return {
    ...result,
    ...built,
    settle: () => act(async () => settle()),
  };
}

/** The element of `container` that matches `selector`; fails when there is none. */
export function one(container: Element, selector: string): HTMLElement {
  const found = container.querySelector<HTMLElement>(selector);
  if (found === null) throw new Error(`nothing matches ${selector}`);
  return found;
}

export function all(container: Element, selector: string): HTMLElement[] {
  return [...container.querySelectorAll<HTMLElement>(selector)];
}

/** The texts of the elements that match `selector`, in the order they are painted. */
export function textsOf(container: Element, selector: string): string[] {
  return all(container, selector).map((element) => element.textContent ?? "");
}

/**
 * Gives the session's panels a size, as a window would: the panels' container (`.koe-panels`) and its root split
 * measure `width` × `height` (jsdom lays nothing out), and a fake ResizeObserver tells the session view when
 * `resize` changes it. Call it before mounting; `restore` undoes both.
 */
export function sizedPanels(width: number, height: number): { resize(width: number, height: number): void; restore(): void } {
  let size = { width, height };
  const original = Element.prototype.getBoundingClientRect;
  Element.prototype.getBoundingClientRect = function (this: Element): DOMRect {
    if (!this.matches(".koe-panels, .koe-panels > .koe-split")) return original.call(this);
    const rect = { x: 0, y: 0, left: 0, top: 0, width: size.width, height: size.height, right: size.width, bottom: size.height };
    return { ...rect, toJSON: () => rect } as DOMRect;
  };
  const observed = new Set<{ callback: ResizeObserverCallback; targets: Set<Element> }>();
  const previous = globalThis.ResizeObserver;
  globalThis.ResizeObserver = class {
    private readonly entry: { callback: ResizeObserverCallback; targets: Set<Element> };
    constructor(callback: ResizeObserverCallback) {
      this.entry = { callback, targets: new Set() };
      observed.add(this.entry);
    }
    observe(target: Element): void {
      this.entry.targets.add(target);
    }
    unobserve(target: Element): void {
      this.entry.targets.delete(target);
    }
    disconnect(): void {
      observed.delete(this.entry);
    }
  } as unknown as typeof ResizeObserver;
  return {
    resize(nextWidth, nextHeight) {
      size = { width: nextWidth, height: nextHeight };
      act(() => {
        for (const entry of [...observed]) {
          const targets = [...entry.targets].filter((target) => target.matches(".koe-panels"));
          if (targets.length === 0) continue;
          const entries = targets.map((target) => ({ target, contentRect: target.getBoundingClientRect() }) as unknown as ResizeObserverEntry);
          entry.callback(entries, {} as ResizeObserver);
        }
      });
    },
    restore() {
      Element.prototype.getBoundingClientRect = original;
      globalThis.ResizeObserver = previous;
    },
  };
}

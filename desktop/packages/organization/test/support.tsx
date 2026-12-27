/*
 * What the component tests of @koe/organization share: the app composed as the real entry composes it (the
 * shell's core and this feature), connected through the frame pipe to a `FakeEngine` that serves this package's
 * domains (`src/testing/`), and the window painted on a session.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import type { NotificationService } from "@koe/platform";
import { App, AppProvider, FeatureStores, MemoryFiles, type SessionTabId, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, type SessionRef } from "@koe/state";
import { type FakeEngine, FramePipe } from "@koe/testing";
import { type Language, createTexts } from "@koe/texts";
import { type RenderResult, act, render } from "@testing-library/react";
import { organizationFeature } from "../src/index";

export const SOCKET = "/tmp/koe-e4-test/koecode.sock";

export interface Mounted extends RenderResult {
  readonly app: App;
  readonly pipe: FramePipe;
  readonly engine: FakeEngine;
  readonly connections: EngineConnections;
  /** Lets the pipe, the stores and React run. */
  settle(): Promise<void>;
  /** Goes to a session's tab, and lets it paint; `engineId` the own engine unless said. */
  open(sessionId: string, tab: SessionTabId, engineId?: string): Promise<void>;
  /** Pairs `remote` as an engine reached by TCP with mTLS (the `device` role), connects it and lets it load. */
  addRemote(remote: FakeEngine): Promise<string>;
  /** Stops the connections and the state. */
  stop(): void;
}

/** The app with `engine` as the engine of this computer, the window painted, and its first state loaded. */
/** `files`: the app's data, shared with an earlier mount to see what it kept between launches. */
/** `notifications`: @koe/platform's service (with its double of the system's), attached to the app's navigation. */
export async function mountApp(
  engine: FakeEngine,
  o: { language?: Language; files?: MemoryFiles; notifications?: NotificationService } = {},
): Promise<Mounted> {
  const pipe = new FramePipe();
  pipe.listen({ kind: "unix", path: SOCKET }, engine);
  const composition = composeApp([coreFeature, organizationFeature]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts(o.language ?? "es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const registry = await EngineRegistry.load(new InMemoryEngineStore());
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(pipe),
    client: () => composition.protocol.describe({ deviceName: "test", appVersion: "0.0.0-test" }),
    logger: () => {},
  });
  const client = ClientStore.following(connections, registry, { os: "linux", logger: () => {} });
  const dispatcher = new ClientDispatcher(client, { logger: () => {} });
  const stores = await FeatureStores.open(o.files ?? new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client, dispatcher, stores, texts, logger: () => {}, ...(o.notifications === undefined ? {} : { notifications: o.notifications }) });
  const detach = o.notifications?.attach((target) => app.navigate(target));
  const stopFeatures = app.start();
  connections.start();
  registry.setOwnSocket(SOCKET);

  const settle = () =>
    act(async () => {
      for (let i = 0; i < 8; i++) {
        await pipe.settle();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await settle();
  return {
    ...view,
    app,
    pipe,
    engine,
    connections,
    settle,
    async open(sessionId, tab, engineId = OWN_ENGINE_ID) {
      const ref: SessionRef = { engineId, sessionId };
      await act(async () => {
        if (!app.navigate({ kind: "session", ref, tab })) throw new Error(`cannot open ${tab} of ${sessionId}`);
      });
      await settle();
    },
    async addRemote(remote) {
      const id = remote.engine.engineId;
      const spkiPin = "ab".repeat(32);
      pipe.listen({ kind: "tcp", hosts: ["10.0.0.2"], port: 8767, spkiSha256: spkiPin }, remote);
      registry.upsert({ id, name: remote.engine.engineName, hosts: ["10.0.0.2"], port: 8767, spkiPin, addedAt: 0 });
      await settle();
      return id;
    },
    stop() {
      detach?.();
      stopFeatures();
      connections.stop();
      client.close();
    },
  };
}

/** The element of `container` that matches `selector`; fails when there is none. */
export function one(container: ParentNode, selector: string): HTMLElement {
  const found = container.querySelector<HTMLElement>(selector);
  if (found === null) throw new Error(`nothing matches ${selector}`);
  return found;
}

export function all(container: ParentNode, selector: string): HTMLElement[] {
  return [...container.querySelectorAll<HTMLElement>(selector)];
}

/** The texts of the elements that match `selector`, in the order they are painted. */
export function textsOf(container: ParentNode, selector: string): string[] {
  return all(container, selector).map((element) => element.textContent ?? "");
}

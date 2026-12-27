import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer } from "@koe/koewire-client";
import { composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore, hostOs, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import { RpcMethods, type Session } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { WebPages, projectFeature } from "../src/index";
import { FakePageWebViews } from "../src/testing/index";

/*
 * A session's page against a real engine: the app publishes the session's page with
 * `session.set_web_view` by the path the Web tab and the device calls take (`WebPages.openByUser`, then the tab's
 * close: `WebPages.close`), through the Rust core by koe-conn-bridge. A second client (its own core and connection,
 * the iPhone's role here) asks `session.list` and sees the `web_view` with the URL as given, then none after the
 * close. The page webviews are the double: nothing is drawn here, only published.
 */

const composition = composeApp([coreFeature, projectFeature]);
const URL = "http://localhost:5173/e3?vista=web";

let engines: RealEngines | undefined;
let A: RealEngine;
const apps: App[] = [];
let sessionId: string;
const log: string[] = [];

interface App {
  readonly bridge: BridgeTransport;
  readonly connections: EngineConnections;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
}

/** One client of the engine, as the app wires it (app/src/boot.ts): its own Rust core, connection and store. */
async function connect(name: string): Promise<App> {
  const bridge = BridgeTransport.start({ binary: bridgeBinary(), deviceName: name });
  const logger = (event: string, fields?: Record<string, unknown>) => log.push(`${new Date().toISOString()} [${name}] ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  const connections = EngineConnections.create({
    registry,
    dialer: new TransportDialer(bridge),
    client: () => composition.protocol.describe({ deviceName: name, appVersion: "0.0.0" }),
    deviceRpc: composition.protocol.deviceRpc.answer,
    logger,
  });
  const client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  const app = { bridge, connections, client, dispatcher: new ClientDispatcher(client, { logger }) };
  apps.push(app);
  connections.start();
  return app;
}

beforeAll(async () => {
  engines = await startEngines(1);
  [A] = engines.engines as [RealEngine];
  const folder = join(engines.root, "projects", "webview-e3");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "webview-e3", folder);
  const session = await A.clientJson<{ id: string }>("session", "create", "webview-e3", "--name", "webview-e3");
  sessionId = session.id;
}, 15 * 60_000);

afterAll(async () => {
  for (const app of apps.reverse()) {
    app.connections.stop();
    app.client.close();
    await app.bridge.stop();
  }
  await engines?.cleanup();
}, 60_000);

/** Waits for `condition`, polling; fails with `what` after `ms`. */
async function within(ms: number, what: string, condition: () => boolean): Promise<void> {
  const until = Date.now() + ms;
  while (!condition()) {
    if (Date.now() > until) throw new Error(`not within ${ms} ms: ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

/** The session as `session.list` of `app` gives it. */
async function listed(app: App): Promise<Session | undefined> {
  const result = await app.dispatcher.request(OWN_ENGINE_ID, RpcMethods.SessionList, {});
  if (result.kind !== "done") throw new Error(`session.list: ${result.kind}`);
  return result.value.sessions.find((session) => session.id === sessionId);
}

describe("the session's page published and closed by the app against a real engine, seen by a second client", () => {
  it("session.set_web_view with the URL as given, in another client's session.list; after the close, none", async () => {
    onTestFailed(() => {
      console.log(`--- log ---\n${log.join("\n")}`);
    });
    const app = await connect("Vitest (E-3 web, app)");
    await within(30_000, "the app connected", () => app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    const ref = sessionRef(OWN_ENGINE_ID, sessionId);
    await within(10_000, "the session in the app's state", () => app.client.state.value.session(ref) !== undefined);
    expect(app.dispatcher.canCall(OWN_ENGINE_ID, RpcMethods.SessionSetWebView)).toBe(true);
    const other = await connect("Vitest (E-3 web, second client)");
    await within(30_000, "the second client connected", () => other.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
    expect((await listed(other))?.webView).toBeUndefined();

    // The app's pages, as the window has them (the page webviews are the double).
    const pages = new WebPages(
      { client: app.client, dispatcher: app.dispatcher, canCall: (engineId, method) => app.dispatcher.canCall(engineId, method) },
      new FakePageWebViews(),
    );
    try {
      // The user types the address in the Web tab (or an agent's webview.open): published as given.
      const published = await pages.openByUser(ref, URL);
      expect(published.kind).toBe("done");
      expect((await listed(other))?.webView).toEqual({ url: URL });
      await within(10_000, "the second client's state has the page", () => other.client.state.value.session(ref)?.webView?.url === URL);
      // The app's own publication coming back by session.patch keeps its page, as it was.
      await within(10_000, "the app's state has the page", () => app.client.state.value.session(ref)?.webView?.url === URL);
      expect(pages.page(ref)).toMatchObject({ url: URL, origin: "client" });

      // The user closes the Web tab: `session.set_web_view` without `web_view`.
      expect(pages.close(ref, pages.page(ref)!.generation)).toBe(true);
      await within(10_000, "the second client's state without the page", () => other.client.state.value.session(ref)?.webView === undefined);
      expect((await listed(other))?.webView).toBeUndefined();
      expect(pages.page(ref)).toBeUndefined();
    } finally {
      pages.stop();
    }
  });
});

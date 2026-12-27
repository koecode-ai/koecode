/*
 * What this package brings to the protocol registries and what it forgets with an engine:
 *
 * - The `hello`: `deflate`, `device_rpc` and `localhost_tunnel` in `capabilities`,
 *   `webview`, `console_logs` and `editor` in `device_capabilities`, and `screenshot` only where the page webview
 *   captures; the `webview.*` and `editor.*` methods in the device dispatcher.
 * - The 10 s limit: a call of this feature that takes longer gets `internal` from the
 *   dispatcher, and the app answers the next ones meanwhile.
 * - An engine that leaves the registry takes its pages (and their page webviews, and, for a remote engine, its tunnels and
 *   its pages' stores in the core), terminals, git watches,
 *   summaries and the tabs' memories with it; the other engine's stay. (Each piece has its own case too: terminals.test,
 *   GitWatchesTest.)
 */
import { DEVICE_RPC_TIMEOUT_MESSAGE, DEVICE_RPC_TIMEOUT_MS, type DeviceAnswer, OWN_ENGINE_ID, type RpcFields, answerSafely } from "@koe/koewire-client";
import { sessionsFeature } from "@koe/sessions";
import { composeApp, coreFeature } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { REMOTE, SHARED, mount, twoEngines } from "../../shell/test/support";
import {
  TerminalSlot,
  createProjectFeature,
  editorViewsOf,
  filesMemoryOf,
  gitSummariesOf,
  gitTabMemoryOf,
  gitWatchesOf,
  pageIdOf,
  projectFeature,
  setPageWebViews,
  terminalsOf,
  webPagesOf,
} from "../src/index";
import { FakeFiles, FakeGit, FakePageWebViews, installFiles, installGit, installSessionWebViews } from "../src/testing/index";

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const REMOTE_MAIN = sessionRef(REMOTE, SHARED);
const ROOT = "/Users/dev/app main";
const REMOTE_ROOT = "/Users/dev/remote api";

class QuietResizeObserver {
  observe(): void {}
  disconnect(): void {}
  unobserve(): void {}
}

const started: (() => void)[] = [];

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", QuietResizeObserver);
});

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const fieldsOf = (params: Record<string, unknown>): RpcFields => new Map(Object.entries(params).map(([key, value]) => [key, KoeValue.of(value)]));

describe("the hello", () => {
  it("announces the project's capabilities and device capabilities through the registries, with device_rpc and screenshot where it captures", () => {
    const { protocol } = composeApp([coreFeature, createProjectFeature({ screenshot: true })]);
    expect([...protocol.capabilities].sort()).toEqual(["deflate", "device_rpc", "localhost_tunnel"]);
    expect([...protocol.deviceCapabilities].sort()).toEqual(["console_logs", "editor", "screenshot", "webview"]);
    expect([...protocol.deviceRpc.methods].sort()).toEqual(["editor.open_file", "editor.state", "webview.console_logs", "webview.navigate", "webview.open", "webview.screenshot"]);
    const hello = protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0" });
    expect(hello.capabilities).toEqual(protocol.capabilities);
    expect(hello.deviceCapabilities).toEqual(protocol.deviceCapabilities);
  });

  it("where the page webview does not capture, neither screenshot nor webview.screenshot", () => {
    const { protocol } = composeApp([coreFeature, createProjectFeature({ screenshot: false })]);
    expect([...protocol.deviceCapabilities].sort()).toEqual(["console_logs", "editor", "webview"]);
    expect(protocol.deviceRpc.methods).not.toContain("webview.screenshot");
    expect(protocol.capabilities).toContain("device_rpc");
  });

  it("with the other features, each brings its own: the lists join without repeats", () => {
    const { protocol } = composeApp([coreFeature, sessionsFeature, projectFeature]);
    expect(protocol.capabilities.filter((c) => c === "device_rpc")).toHaveLength(1);
    expect(protocol.deviceCapabilities).toEqual(expect.arrayContaining(["webview", "console_logs", "editor", "clipboard"]));
  });
});

describe("the 10 s limit", () => {
  it("an editor.* call that takes longer gets internal from the dispatcher; the app answers other calls meanwhile", async () => {
    const engines = await twoEngines();
    const feature = createProjectFeature({ screenshot: false });
    const m = await mount({ features: [sessionsFeature, feature], engines });
    started.push(m.app.start());
    // The own session's Files tab whose editor never answers (a page that hangs).
    editorViewsOf(m.app.client).register(OWN_MAIN, { root: ROOT, shown: () => new Promise(() => {}) });
    const logged: string[] = [];
    const answer = m.app.composition.protocol.deviceRpc.answer;

    vi.useFakeTimers();
    let slow: DeviceAnswer | undefined;
    void answerSafely(answer, OWN_ENGINE_ID, "editor.state", fieldsOf({ session_id: SHARED }), (event) => logged.push(event)).then((a) => {
      slow = a;
    });
    // Meanwhile another call is answered at once.
    const other = await answerSafely(answer, REMOTE, "editor.state", fieldsOf({ session_id: SHARED }), () => {});
    expect(other.kind === "result" ? other.value.get("open") : other).toEqual(KoeValue.of(false));
    expect(slow).toBeUndefined();

    await vi.advanceTimersByTimeAsync(DEVICE_RPC_TIMEOUT_MS - 1);
    expect(slow).toBeUndefined();
    await vi.advanceTimersByTimeAsync(1);
    expect(slow).toEqual({ kind: "error", code: "internal", message: DEVICE_RPC_TIMEOUT_MESSAGE });
    expect(logged).toEqual(["p4_device_rpc_timeout"]);
  });
});

describe("an engine that leaves the registry", () => {
  it("takes its pages, terminals, git watches, summaries and the tabs' memories with it; the other engine's stay", async () => {
    const engines = await twoEngines();
    const views = new FakePageWebViews();
    setPageWebViews(engines.client, views);
    const m = await mount({ features: [sessionsFeature, projectFeature], engines });
    started.push(m.app.start());
    for (const [e, root, file] of [
      [m.engines.own, ROOT, "main.ts"],
      [m.engines.remote, REMOTE_ROOT, "server.go"],
    ] as const) {
      installFiles(e.host, new FakeFiles().seed({ [`${root}/${file}`]: "x\n" }));
      installGit(e.host, e.link, new FakeGit().seed(root, "main", {}));
      installSessionWebViews(e.host, e.link);
    }
    const settle = async () => {
      for (let i = 0; i < 3; i++) await m.settle();
    };
    const call = async (engineId: string, method: string, params: Record<string, unknown>) => {
      await act(async () => {
        await m.app.composition.protocol.deviceRpc.answer(engineId, method, fieldsOf(params), new AbortController().signal);
      });
      await settle();
    };

    // On both engines' session with the same id: a page on screen, a file opened by the agent, a shell, the Git
    // tab's memory, a watch and a summary.
    const client = m.app.client;
    const shell = { sessionId: SHARED, slot: TerminalSlot.SHELL };
    const handles = [];
    for (const ref of [OWN_MAIN, REMOTE_MAIN]) {
      act(() => m.app.navigation.select(ref));
      await settle();
      await call(ref.engineId, "webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
      await call(ref.engineId, "editor.open_file", { session_id: SHARED, path: ref === OWN_MAIN ? "main.ts" : "server.go" });
      handles.push(terminalsOf(client).attach(ref.engineId, shell, { frame() {} }, 80, 24));
      gitTabMemoryOf(client).of(ref).message = "a medias";
      gitWatchesOf(client).follow(ref.engineId, { sessionId: SHARED, repoRoot: ref === OWN_MAIN ? ROOT : REMOTE_ROOT }, () => {});
      gitSummariesOf(m.app.context).remember(ref);
      await settle();
    }
    const pages = webPagesOf(m.app.context);
    expect([pages.page(OWN_MAIN)?.url, pages.page(REMOTE_MAIN)?.url]).toEqual(["https://example.com/", "https://example.com/"]);
    expect(views.pages.has(pageIdOf(REMOTE_MAIN))).toBe(true);
    expect([filesMemoryOf(client).has(OWN_MAIN), filesMemoryOf(client).has(REMOTE_MAIN)]).toEqual([true, true]);
    expect(editorViewsOf(client).view(REMOTE_MAIN)).toBeDefined();
    expect(terminalsOf(client).viewsOf(REMOTE, shell)).toBe(1);
    expect(gitSummariesOf(m.app.context).summaries(REMOTE_MAIN)).toBeDefined();
    expect(gitWatchesOf(client).engine(REMOTE)).toBeDefined();
    const unwatched = () => m.engines.remote.host.callsOf(RpcMethods.GitUnwatch.name).length;
    const unwatchedBefore = unwatched();

    expect(views.forgottenEngines).toEqual([]);

    // The remote engine leaves the registry.
    act(() => m.engines.entries.set(m.engines.entries.value.filter((entry) => entry.engineId !== REMOTE)));
    await settle();

    expect(pages.page(REMOTE_MAIN)).toBeUndefined();
    expect(views.pages.has(pageIdOf(REMOTE_MAIN)), "its page webview closed").toBe(false);
    // The core closes its page webviews with their tunnels and removes its pages' stores.
    expect(views.forgottenEngines).toEqual([REMOTE]);
    expect(pages.console(REMOTE_MAIN).size).toBe(0);
    expect(filesMemoryOf(client).has(REMOTE_MAIN)).toBe(false);
    expect(editorViewsOf(client).view(REMOTE_MAIN)).toBeUndefined();
    expect(gitTabMemoryOf(client).has(REMOTE_MAIN)).toBe(false);
    expect(terminalsOf(client).registry(REMOTE)).toBeUndefined();
    expect(terminalsOf(client).viewsOf(REMOTE, shell)).toBe(0);
    expect(gitWatchesOf(client).engine(REMOTE)).toBeUndefined();
    expect(gitSummariesOf(m.app.context).summaries(REMOTE_MAIN)).toBeUndefined();
    // Nothing is sent to an engine that left.
    expect(unwatched()).toBe(unwatchedBefore);

    // The own engine's, with the same session id, stay.
    expect(pages.page(OWN_MAIN)?.url).toBe("https://example.com/");
    expect(views.pages.has(pageIdOf(OWN_MAIN))).toBe(true);
    expect(filesMemoryOf(client).has(OWN_MAIN)).toBe(true);
    expect(gitTabMemoryOf(client).of(OWN_MAIN).message).toBe("a medias");
    expect(terminalsOf(client).viewsOf(OWN_ENGINE_ID, shell)).toBe(1);
    expect(gitSummariesOf(m.app.context).summaries(OWN_MAIN)).toBeDefined();
    for (const handle of handles) handle?.close();

    // The app stops: the engines that remain keep their stores (only a forgotten engine loses them).
    for (const stop of started.splice(0)) stop();
    engines.client.close();
    expect(views.forgottenEngines).toEqual([REMOTE]);
  });
});

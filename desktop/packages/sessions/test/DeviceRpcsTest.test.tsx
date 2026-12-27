/*
 * The engine's calls to this computer and its notices. The cases of Android's
 * `device/DeviceRpcsTest.kt` for `clipboard.copy`, `browser.open_url` and `app.select_session`, by name, with the
 * desktop's differences said where they are (the engine has no call to show a notification: alerts come as `alert.*`); then the `hello`, the
 * dispatcher's `unknown_method` and `engine.notice` in the window. Over the app's window with two fake engines: the
 * calls go through the app's own dispatcher (`composition.protocol.deviceRpc`), as a connection hands them.
 */
import { type DeviceAnswer, OWN_ENGINE_ID, type RpcFields } from "@koe/koewire-client";
import { PlatformError } from "@koe/platform";
import { type AppNotification, type Notifications, composeApp, coreFeature } from "@koe/shell";
import { refKey, sessionRef } from "@koe/state";
import { KoeWire } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { KoeValue, type RpcErrorCode } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Mounted, REMOTE, SHARED, S_APP_2, all, mount, one, textsOf } from "../../shell/test/support";
import {
  type DeviceSystem,
  NOTICE_MS,
  WindowForeground,
  noticesOf,
  sessionAskedId,
  sessionsFeature,
  setDeviceSystem,
  setForeground,
  setSessionWebOpener,
} from "../src/index";

const es = createTexts("es").t;

/** The session that asks (the call's `session_id`) and another one of the own engine. */
const SESSION = SHARED;
const OTHER = S_APP_2;

/** The system's clipboard and browser, as Android's `DeviceDoubles`. */
class FakeDevice implements DeviceSystem {
  readonly copied: string[] = [];
  readonly browsed: string[] = [];
  browserCanOpen = true;
  clipboardWorks = true;

  copy(text: string): Promise<void> {
    if (!this.clipboardWorks) return Promise.reject(new PlatformError("unavailable", "no clipboard"));
    this.copied.push(text);
    return Promise.resolve();
  }

  open(url: string): Promise<void> {
    if (!/^https?:\/\//i.test(url)) return Promise.reject(new PlatformError("invalid", "not an http or https url"));
    if (!this.browserCanOpen) return Promise.reject(new PlatformError("unavailable", "no browser"));
    this.browsed.push(url);
    return Promise.resolve();
  }

  openFolder(): Promise<void> {
    return Promise.resolve();
  }
}

/** The app's notifications, as the system would get them. */
class RecordedNotifications implements Notifications {
  readonly shown: AppNotification[] = [];
  readonly withdrawn: string[] = [];
  show(notification: AppNotification): void {
    this.shown.push(notification);
  }
  withdraw(id: string): void {
    this.withdrawn.push(id);
  }
}

interface Rig {
  readonly m: Mounted;
  readonly device: FakeDevice;
  readonly foreground: WindowForeground;
  readonly notifications: RecordedNotifications;
  /** What went to a session's Web tab (the project feature's opener's double): `engine/session url`. */
  readonly webOpened: string[];
  /** Removes the Web tab's opener, as an app without the project feature. */
  unsetWebOpener(): void;
  call(method: string, params?: Record<string, unknown> | null, engineId?: string): Promise<DeviceAnswer>;
}

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

async function rig(): Promise<Rig> {
  const notifications = new RecordedNotifications();
  const m = await mount({ features: [sessionsFeature], notifications });
  const device = new FakeDevice();
  const foreground = new WindowForeground(true);
  setDeviceSystem(m.app.client, device);
  setForeground(m.app.client, foreground);
  started.push(m.app.start());
  const webOpened: string[] = [];
  const unsetWebOpener = setSessionWebOpener(m.app.client, async (ref, url) => {
    webOpened.push(`${ref.engineId}/${ref.sessionId} ${url}`);
    return { kind: "done", value: {} };
  });
  await m.settle();
  const call = async (method: string, params: Record<string, unknown> | null = {}, engineId: string = OWN_ENGINE_ID) => {
    const fields: RpcFields | undefined = params === null ? undefined : new Map(Object.entries(params).map(([key, value]) => [key, KoeValue.of(value)]));
    let answer: DeviceAnswer | undefined;
    await act(async () => {
      answer = await m.app.composition.protocol.deviceRpc.answer(engineId, method, fields, new AbortController().signal);
    });
    if (answer === undefined) throw new Error("no answer");
    return answer;
  };
  return { m, device, foreground, notifications, webOpened, unsetWebOpener, call };
}

function result(fields: Record<string, unknown> = {}): DeviceAnswer {
  return { kind: "result", value: new Map(Object.entries(fields).map(([key, value]) => [key, KoeValue.of(value)])) };
}

function error(code: RpcErrorCode, message: string): DeviceAnswer {
  return { kind: "error", code, message };
}

const invalid = (message: string) => error("invalid_params", message);

const unavailable = (message: string) => error("unavailable", message);

describe("DeviceRpcsTest", () => {
  let r: Rig;
  beforeEach(async () => {
    r = await rig();
  });

  // --- clipboard.copy ---

  it("copyPutsTheTextInTheClipboard", async () => {
    expect(await r.call("clipboard.copy", { session_id: SESSION, text: "npm test" })).toEqual(result({ copied: true }));
    expect(r.device.copied).toEqual(["npm test"]);
  });

  it("copyWorksInTheBackgroundToo", async () => {
    r.foreground.set(false);
    expect(await r.call("clipboard.copy", { text: "x" })).toEqual(result({ copied: true }));
    expect(r.device.copied).toEqual(["x"]);
  });

  it("copyWithoutTextIsTheIphonesError", async () => {
    expect(await r.call("clipboard.copy", { session_id: SESSION })).toEqual(invalid("missing text"));
    expect(await r.call("clipboard.copy", { text: "" })).toEqual(invalid("missing text"));
    expect(r.device.copied).toEqual([]);
  });

  // Desktop: the system's clipboard may be missing (no display); Android's never fails.
  it("copyWithoutAClipboardIsUnavailable", async () => {
    r.device.clipboardWorks = false;
    expect(await r.call("clipboard.copy", { text: "x" })).toEqual(unavailable("clipboard unavailable"));
  });

  // --- app.select_session ---

  it("selectSessionOpensItsChatInTheForeground", async () => {
    expect(await r.call("app.select_session", { session_id: SESSION, target_session_id: OTHER })).toEqual(result({ selected: true }));
    expect(r.m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, OTHER));
    expect(r.notifications.shown).toEqual([]);
  });

  // Desktop: behind, the session is selected without bringing the window up, and a notification asks too.
  it("selectSessionInTheBackgroundIsANotification", async () => {
    r.foreground.set(false);
    expect(await r.call("app.select_session", { target_session_id: OTHER })).toEqual(result({ selected: true }));
    const ref = sessionRef(OWN_ENGINE_ID, OTHER);
    expect(r.m.app.navigation.state.value.selected).toEqual(ref);
    expect(r.notifications.shown).toEqual([
      { id: sessionAskedId(ref), title: es("device_session_asked_title", "app tests"), body: es("device_session_asked_text"), target: { kind: "session", ref } },
    ]);
    expect(sessionAskedId(ref)).toBe(`device/select_session/${refKey(ref)}`);
  });

  // Desktop: a session the app does not know is `selected: false`, and nothing moves.
  it("selectSessionOfASessionNotKnownYetIsNotSelected", async () => {
    r.foreground.set(false);
    const before = r.m.app.navigation.state.value.selected;
    expect(await r.call("app.select_session", { target_session_id: "99999999-9999-4999-8999-999999999999" })).toEqual(result({ selected: false }));
    expect(r.m.app.navigation.state.value.selected).toEqual(before);
    expect(r.notifications.shown).toEqual([]);
  });

  it("selectSessionWithoutAValidTargetIsTheIphonesError", async () => {
    const before = r.m.app.navigation.state.value.selected;
    const missing = invalid("missing or invalid target_session_id");
    expect(await r.call("app.select_session", { session_id: SESSION })).toEqual(missing);
    expect(await r.call("app.select_session", { target_session_id: "not-a-uuid" })).toEqual(missing);
    expect(await r.call("app.select_session", { target_session_id: 42 })).toEqual(missing);
    expect(r.m.app.navigation.state.value.selected).toEqual(before);
  });

  // The id is looked up only on the engine that calls.
  it("selectSessionIsOfTheEngineThatCalls", async () => {
    expect(await r.call("app.select_session", { target_session_id: SHARED.toUpperCase() }, REMOTE)).toEqual(result({ selected: true }));
    expect(r.m.app.navigation.state.value.selected).toEqual(sessionRef(REMOTE, SHARED));
    expect(await r.call("app.select_session", { target_session_id: OTHER }, REMOTE)).toEqual(result({ selected: false }));
    expect(r.m.app.navigation.state.value.selected).toEqual(sessionRef(REMOTE, SHARED));
  });

  // --- browser.open_url ---

  // Desktop: a remote engine's loopback is only reached through its tunnel, in the session's Web tab, as it is.
  it("openUrlOfARemoteLoopbackOpensTheSessionsWebTab", async () => {
    // The remote engine is reached by TCP through `host-engine-b` (the fake link's): nothing becomes that host.
    expect(await r.call("browser.open_url", { session_id: SESSION, url: "http://localhost:5173/app?x=1" }, REMOTE)).toEqual(result());
    expect(await r.call("browser.open_url", { session_id: SESSION, url: "http://[::1]:3000/" }, REMOTE)).toEqual(result());
    expect(r.webOpened).toEqual([`${REMOTE}/${SESSION} http://localhost:5173/app?x=1`, `${REMOTE}/${SESSION} http://[::1]:3000/`]);
    expect(r.device.browsed).toEqual([]);
  });

  // Desktop: with no session the app knows, a remote engine's loopback opens nowhere.
  it("openUrlOfARemoteLoopbackWithoutAKnownSessionIsUnavailable", async () => {
    const nowhere = unavailable("no session to open url in");
    // The own engine's other session is not the remote engine's.
    expect(await r.call("browser.open_url", { session_id: OTHER, url: "http://127.0.0.1:3000" }, REMOTE)).toEqual(nowhere);
    expect(await r.call("browser.open_url", { url: "http://127.0.0.1:3000" }, REMOTE)).toEqual(nowhere);
    expect(await r.call("browser.open_url", { session_id: "not-a-uuid", url: "http://0.0.0.0:3000" }, REMOTE)).toEqual(nowhere);
    // An app without the Web tab (no project feature) opens it nowhere either.
    r.unsetWebOpener();
    expect(await r.call("browser.open_url", { session_id: SESSION, url: "http://localhost:3000" }, REMOTE)).toEqual(nowhere);
    expect(r.webOpened).toEqual([]);
    expect(r.device.browsed).toEqual([]);
  });

  // Desktop: the own engine is on this computer, reached by its socket: its `localhost` is this one's.
  it("openUrlOfTheOwnEngineKeepsLocalhost", async () => {
    await r.call("browser.open_url", { url: "http://127.0.0.1:3000" });
    await r.call("browser.open_url", { session_id: OTHER, url: "http://localhost:5173" });
    expect(r.device.browsed).toEqual(["http://127.0.0.1:3000", "http://localhost:5173"]);
    expect(r.webOpened).toEqual([]);
  });

  // Another host of a remote engine goes to the system's browser, with its session or without.
  it("openUrlKeepsOtherHosts", async () => {
    await r.call("browser.open_url", { url: "https://koecode.ai/docs" }, REMOTE);
    expect(await r.call("browser.open_url", { session_id: SESSION, url: "https://example.com" }, REMOTE)).toEqual(result());
    expect(r.device.browsed).toEqual(["https://koecode.ai/docs", "https://example.com"]);
    expect(r.webOpened).toEqual([]);
  });

  // Desktop: no background limit; the browser opens with the window behind too (Android asks with a notification).
  it("openUrlInTheBackgroundOpensItToo", async () => {
    r.foreground.set(false);
    expect(await r.call("browser.open_url", { url: "https://koecode.ai" }, REMOTE)).toEqual(result());
    expect(r.device.browsed).toEqual(["https://koecode.ai"]);
    expect(r.notifications.shown).toEqual([]);
  });

  it("openUrlWithNothingToOpenItIsUnavailable", async () => {
    r.device.browserCanOpen = false;
    expect(await r.call("browser.open_url", { url: "https://koecode.ai" })).toEqual(unavailable("no app can open url"));
  });

  it("openUrlWithoutAUrlIsTheIphonesError", async () => {
    const error = invalid("invalid or missing url");
    expect(await r.call("browser.open_url", { session_id: SESSION })).toEqual(error);
    expect(await r.call("browser.open_url", { url: "/no-scheme" })).toEqual(error);
    expect(r.device.browsed).toEqual([]);
  });

  // Desktop: only http and https; Android opens any scheme.
  it("openUrlOfAnotherSchemeIsInvalid", async () => {
    const error = invalid("invalid or missing url");
    for (const url of ["mailto:a@b.c", "file:///etc/passwd", "javascript:alert(1)", "ftp://host/x", "http://"]) {
      expect(await r.call("browser.open_url", { url })).toEqual(error);
    }
    expect(r.device.browsed).toEqual([]);
  });

  // --- the rest ---

  it("methodsNotServedAreUnknown", async () => {
    expect(await r.call("editor.open_file", { path: "a.kt" })).toEqual({ kind: "unknown" });
    expect(await r.call("device.whatever")).toEqual({ kind: "unknown" });
    // A device method the desktop does not serve is the dispatcher's `unknown_method`.
    expect(await r.call("webview.open", { session_id: SESSION, url: "http://localhost:3000" })).toEqual({ kind: "unknown" });
  });

  it("noParamsAtAllIsAMissingParam", async () => {
    expect(await r.call("clipboard.copy", null)).toEqual(invalid("missing text"));
  });

  // The feature is one value for every app: before it starts, or once stopped, its calls are unavailable.
  it("aCallWithTheAppStoppedIsUnavailable", async () => {
    for (const stop of started.splice(0)) stop();
    expect(await r.call("clipboard.copy", { text: "x" })).toEqual(unavailable("app not ready"));
    expect(r.device.copied).toEqual([]);
  });
});

describe("the hello", () => {
  it("announces the package's capabilities and device capabilities through the app's registries, with device_rpc", () => {
    const { protocol } = composeApp([coreFeature, sessionsFeature]);
    expect([...protocol.capabilities].sort()).toEqual(["deflate", "device_rpc", "localhost_tunnel"]);
    expect([...protocol.deviceCapabilities].sort()).toEqual(["clipboard", "open_url", "select_session"]);
    expect(protocol.deviceRpc.methods).toEqual(expect.arrayContaining(["clipboard.copy", "browser.open_url", "app.select_session"]));
    const hello = protocol.describe({ deviceName: "dev-laptop", capabilities: [], deviceCapabilities: [] } as never);
    expect(hello.capabilities).toEqual(protocol.capabilities);
    expect(hello.deviceCapabilities).toEqual(protocol.deviceCapabilities);
  });
});

describe("engine.notice", () => {
  const notice = (level: string, code: string, text: string, sessionId?: string) =>
    KoeWire.event({ type: "engine.notice", level: level as "info", message: { code, text }, ...(sessionId === undefined ? {} : { sessionId }) });

  it("shows each one as a passing notice with its level and, with more than one engine, the engine that sends it", async () => {
    const { m } = await rig();
    act(() => m.engines.remote.link.current.emit(notice("warning", "unknown_code_x", "Disk almost full")));
    act(() => m.engines.own.link.current.emit(notice("error", "unknown_code_y", "Engine error")));
    act(() => m.engines.own.link.current.emit(notice("info", "unknown_code_z", "All good")));
    await m.settle();
    // Stacked, newest last, none covering the others.
    const shown = all(m.container, '.koe-notice[data-source="engine"]');
    expect(shown.map((n) => [n.dataset["level"], n.dataset["engine"]])).toEqual([
      ["warning", REMOTE],
      ["error", OWN_ENGINE_ID],
      ["info", OWN_ENGINE_ID],
    ]);
    // A code the app does not know shows its fallback text.
    expect(textsOf(m.container, '.koe-notice[data-source="engine"] .koe-notice-text')).toEqual(["Disk almost full", "Engine error", "All good"]);
    expect(textsOf(m.container, '.koe-notice[data-source="engine"] .koe-notice-source')).toEqual(["Servidor", es("engines_this_computer"), es("engines_this_computer")]);
  });

  it("each notice is the shell's Notice in its level's tone and symbol, with no side bar, and a close button", async () => {
    const { m } = await rig();
    act(() => m.engines.remote.link.current.emit(notice("warning", "unknown_code_x", "Disk almost full")));
    act(() => m.engines.own.link.current.emit(notice("error", "unknown_code_y", "Engine error")));
    act(() => m.engines.own.link.current.emit(notice("info", "unknown_code_z", "All good")));
    await m.settle();
    const panels = all(m.container, ".koe-notice > .koe-ui-notice");
    expect(panels.map((panel) => panel.dataset["tone"])).toEqual(["warning", "error", "info"]);
    expect(panels.map((panel) => panel.querySelector(".koe-ui-notice-icon")?.getAttribute("data-icon"))).toEqual([
      "exclamationmark.triangle",
      "xmark.octagon",
      "info.circle",
    ]);
    // An error announces itself; the others are read by the polite stack.
    expect(panels.map((panel) => panel.getAttribute("role"))).toEqual([null, "alert", null]);
    for (const panel of panels) expect(panel.style.borderLeftWidth).toBe("");
    expect(all(m.container, ".koe-notice .koe-notice-close").map((button) => button.getAttribute("aria-label"))).toEqual([es("close"), es("close"), es("close")]);
  });

  it("renders the message in the app's language when the app knows its code", async () => {
    const { m } = await rig();
    act(() => m.engines.own.link.current.emit(notice("warning", "koe_agent_busy", "Koe is busy")));
    await m.settle();
    const text = one(m.container, '.koe-notice[data-source="engine"] .koe-notice-text').textContent;
    expect(text).not.toBe("");
    expect(text).not.toBe("Koe is busy");
  });

  it("an unknown level is painted as info", async () => {
    const { m } = await rig();
    act(() => m.engines.own.link.current.emit(notice("critical", "unknown_code", "Something")));
    await m.settle();
    expect(one(m.container, '.koe-notice[data-source="engine"]').dataset["level"]).toBe("info");
  });

  it("with only one engine, it does not name it", async () => {
    const { m } = await rig();
    act(() => m.engines.entries.set(m.engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID)));
    await m.settle();
    act(() => m.engines.own.link.current.emit(notice("info", "unknown_code", "Hello")));
    await m.settle();
    expect(all(m.container, ".koe-notice-source")).toEqual([]);
    expect(textsOf(m.container, ".koe-notice-text")).toEqual(["Hello"]);
  });

  it("with session_id, it takes to that session of its engine", async () => {
    const { m } = await rig();
    act(() => m.engines.remote.link.current.emit(notice("error", "unknown_code", "Agent crashed", SHARED)));
    await m.settle();
    const link = one(m.container, '.koe-notice [data-action="go-to-session"]');
    expect(link.textContent).toBe(es("waiting_escalation_go_to_session"));
    act(() => fireEvent.click(link));
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(REMOTE, SHARED));
    expect(all(m.container, '.koe-notice[data-source="engine"]')).toEqual([]);
    // One without a session has no way to one.
    act(() => m.engines.remote.link.current.emit(notice("info", "unknown_code", "No session")));
    await m.settle();
    expect(all(m.container, '.koe-notice [data-action="go-to-session"]')).toEqual([]);
  });

  it("goes away by itself after a while, or when closed", async () => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      const { m } = await rig();
      act(() => m.engines.own.link.current.emit(notice("info", "unknown_code", "First")));
      act(() => m.engines.own.link.current.emit(notice("info", "unknown_code", "Second")));
      await m.settle();
      act(() => fireEvent.click(one(m.container, ".koe-notice .koe-notice-close")));
      expect(textsOf(m.container, ".koe-notice-text")).toEqual(["Second"]);
      act(() => vi.advanceTimersByTime(NOTICE_MS));
      expect(all(m.container, ".koe-notice")).toEqual([]);
      expect(noticesOf(m.app.client).state.value).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });

  it("is not shown once the app stopped", async () => {
    const { m } = await rig();
    for (const stop of started.splice(0)) stop();
    act(() => m.engines.own.link.current.emit(notice("info", "unknown_code", "Late")));
    await m.settle();
    expect(all(m.container, ".koe-notice")).toEqual([]);
  });
});

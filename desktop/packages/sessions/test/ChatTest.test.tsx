/*
 * The chat of a session (also when the session or its engine goes with the chat open), over the app's window and its fake engines with two engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, page, settle } from "@koe/testing";
import { type ChatItem, KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, REMOTE, SHARED, S_APP_2, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { createTexts } from "@koe/texts";
import { engineText, sessionsFeature, setDeviceSystem, setSessionWebOpener } from "../src/index";

afterEach(cleanup);

const es = createTexts("es").t;

const STOPPED = sessionRef(OWN_ENGINE_ID, S_APP_2);
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const chatOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(ref)}"]`);
const entryIds = (m: Mounted, ref: SessionRef): string[] => all(chatOf(m, ref), "[data-entry]").map((element) => element.dataset.entry ?? "");
/** The pages asked for on purpose; what a chat missed before it was watched (`after`) is not one. */
const historyCalls = (m: Mounted) =>
  m.engines.own.host.callsOf(RpcMethods.ChatHistory).map((call) => call.paramsOf(RpcMethods.ChatHistory)).filter((params) => params.after === undefined);
const watches = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.ChatWatch).map((call) => call.paramsOf(RpcMethods.ChatWatch).sessionIds);

const user = (id: string, ts: number, text: string, sessionId = S_APP_2, o: { rev?: number } = {}): ChatItem =>
  KoeWire.userItem(id, ts, text, { sessionId, ...(o.rev === undefined ? {} : { rev: o.rev }) });
const assistant = (id: string, ts: number, text: string, sessionId = S_APP_2, o: { rev?: number } = {}): ChatItem =>
  KoeWire.assistantItem(id, ts, text, { sessionId, ...(o.rev === undefined ? {} : { rev: o.rev }) });

describe("ChatTest", () => {
  it("opening a stopped session asks for its history and never starts it; the chat on screen is watched", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = (sessionId) => (sessionId === S_APP_2 ? page([user("u1", 1_000, "hola"), assistant("a1", 2_000, "¿Qué tal?")]) : page([]));
    await open(m, STOPPED);

    expect(historyCalls(m)).toEqual([{ sessionId: S_APP_2 }]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionStart)).toEqual([]);
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a1"]);
    expect(watches(m).at(-1)).toEqual([S_APP_2]);
    // The other engine watches none of its chats: nothing of it is on screen.
    expect(m.engines.remote.host.callsOf(RpcMethods.ChatWatch).at(-1)?.paramsOf(RpcMethods.ChatWatch).sessionIds).toEqual([]);

    // Another session on screen: the watch follows it, and the first chat is not asked for again.
    await open(m, WEB);
    expect(watches(m).at(-1)).toEqual([S_WEB]);
    await open(m, STOPPED);
    expect(historyCalls(m).filter((params) => params.sessionId === S_APP_2 && params.after === undefined).length).toBe(1);
  });

  it("a chat opened while its engine is down shows it is not available and loads once it comes back", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = (sessionId) => (sessionId === S_APP_2 ? page([user("u1", 1_000, "hola")]) : page([]));
    act(() => m.engines.own.link.drop());
    await open(m, STOPPED);
    expect(historyCalls(m)).toEqual([]);
    expect(textsOf(chatOf(m, STOPPED), "[data-note]")).toEqual([es("session_unavailable")]);

    act(() => void m.engines.own.link.connect());
    await m.settle();
    expect(historyCalls(m)).toEqual([{ sessionId: S_APP_2 }]);
    expect(entryIds(m, STOPPED)).toEqual(["u1"]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionStart)).toEqual([]);
  });

  it("an empty chat says so, and a history the engine refuses can be asked for again", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.failing.set(RpcMethods.ChatHistory.name, "unavailable");
    await open(m, STOPPED);
    expect(textsOf(chatOf(m, STOPPED), "[data-note]")).toEqual([es("chat_history_failed")]);

    m.engines.own.host.failing.delete(RpcMethods.ChatHistory.name);
    fireEvent.click(one(chatOf(m, STOPPED), '[data-action="retry-history"]'));
    await m.settle();
    expect(textsOf(chatOf(m, STOPPED), "[data-note]")).toEqual([es("chat_empty")]);
  });

  it("scrolling through loaded history during a cut never requests a missing page", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = () => page([user("u3", 3_000, "tres")], { hasMore: true, cursor: "u3" });
    await open(m, STOPPED);
    act(() => m.engines.own.link.drop());
    await m.settle();
    expect(one(chatOf(m, STOPPED), '[data-action="load-older"]').hasAttribute("disabled")).toBe(true);
    fireEvent.scroll(one(chatOf(m, STOPPED), ".koe-chat-list"));
    await m.settle();
    expect(entryIds(m, STOPPED)).toEqual(["u3"]);
    expect(historyCalls(m)).toHaveLength(1);
  });

  it("reaching the top asks for the page before, in order and without duplicates", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = (_sessionId, before) => {
      if (before === undefined) return page([user("u3", 3_000, "tres"), assistant("a3", 3_000, "tres bis")], { hasMore: true, cursor: "u3" });
      if (before === "u3") return page([user("u1", 1_000, "uno"), assistant("a2", 2_000, "dos"), user("u3", 3_000, "tres")], { hasMore: false, cursor: "u1" });
      return page([]);
    };
    await open(m, STOPPED);
    expect(entryIds(m, STOPPED)).toEqual(["u3", "a3"]);
    expect(one(chatOf(m, STOPPED), '[data-action="load-older"]').textContent).toBe(es("chat_load_older"));

    fireEvent.scroll(one(chatOf(m, STOPPED), ".koe-chat-list"));
    await m.settle();
    expect(historyCalls(m).at(-1)).toEqual({ sessionId: S_APP_2, before: "u3" });
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a2", "u3", "a3"]);
    // Nothing further back: the top says it is the beginning, and scrolling asks for nothing more.
    expect(textsOf(chatOf(m, STOPPED), '[data-note="beginning"]')).toEqual([es("chat_no_older")]);
    fireEvent.scroll(one(chatOf(m, STOPPED), ".koe-chat-list"));
    await m.settle();
    expect(historyCalls(m).length).toBe(2);
  });

  it("a chat.upsert with a higher rev replaces the item in its place; a lower or equal one is ignored", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = () => page([user("u1", 1_000, "hola"), assistant("a1", 2_000, "Primera versión", S_APP_2, { rev: 2 }), user("u2", 3_000, "otra")]);
    await open(m, STOPPED);
    const text = (): string => one(chatOf(m, STOPPED), '[data-entry="a1"]').textContent ?? "";

    act(() => m.engines.own.link.current.emit(KoeWire.chat(assistant("a1", 2_000, "Segunda versión", S_APP_2, { rev: 3 }))));
    await m.settle();
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a1", "u2"]);
    expect(text()).toContain("Segunda versión");

    act(() => m.engines.own.link.current.emit(KoeWire.chat(assistant("a1", 2_000, "Vieja", S_APP_2, { rev: 3 }))));
    act(() => m.engines.own.link.current.emit(KoeWire.chat(assistant("a1", 2_000, "Más vieja", S_APP_2, { rev: 1 }))));
    await m.settle();
    expect(text()).toContain("Segunda versión");
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a1", "u2"]);
  });

  it("back on a chat loaded before, what arrived meanwhile appears, also after a cut", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const held = [user("u1", 1_000, "¿Qué tal?")];
    m.engines.own.host.history = (sessionId, _before, after) => {
      if (sessionId !== S_APP_2) return page([]);
      if (after === undefined) return page(held);
      const at = held.findIndex((item) => item.id === after);
      return page(held.slice(at + 1));
    };
    await open(m, STOPPED);
    expect(entryIds(m, STOPPED)).toEqual(["u1"]);

    // The user goes to another session: the reply's chat.upsert goes elsewhere (the chat is not watched).
    await open(m, WEB);
    held.push(assistant("a2", 2_000, "Todo bien."));
    await open(m, STOPPED);
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a2"]);
    expect(historyCalls(m).filter((params) => params.sessionId === S_APP_2)).toHaveLength(1);

    // Again, with the connection cut while away: the next session catches it up, with nothing twice.
    await open(m, WEB);
    act(() => m.engines.own.link.drop());
    held.push(user("u3", 3_000, "¿Y ahora?"), assistant("a4", 4_000, "Sigo."));
    await open(m, STOPPED);
    act(() => void m.engines.own.link.connect());
    await m.settle();
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a2", "u3", "a4"]);
  });

  it("a chat.upsert of a chat not opened breaks nothing, and shows when it opens, once", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = (sessionId) => (sessionId === S_APP_2 ? page([user("u1", 1_000, "hola"), assistant("a1", 2_000, "llegó antes")]) : page([]));
    await open(m, WEB);
    act(() => m.engines.own.link.current.emit(KoeWire.chat(assistant("a1", 2_000, "llegó antes"))));
    act(() => m.engines.own.link.current.emit(KoeWire.chat(assistant("x9", 9_000, "otra", "ffffffff-ffff-4fff-8fff-ffffffffffff"))));
    await m.settle();
    expect(m.log.filter((entry) => entry.event === "contribution_failed")).toEqual([]);
    await open(m, STOPPED);
    expect(entryIds(m, STOPPED)).toEqual(["u1", "a1"]);
  });

  it("a session deleted with its chat open closes it with a notice", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, STOPPED);
    expect(all(m.container, ".koe-chat")).toHaveLength(1);

    act(() => m.engines.own.link.current.emit(KoeWire.removed(S_APP_2)));
    await m.settle();
    expect(all(m.container, ".koe-chat")).toEqual([]);
    expect(m.app.navigation.state.value.selected).toBeNull();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([es("chat_session_gone", "app tests")]);
    fireEvent.click(one(m.container, ".koe-notice button"));
    expect(all(m.container, ".koe-notice")).toEqual([]);
  });

  it("a session deleted with Settings open over it leaves Settings where it was, over the home", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, STOPPED);
    act(() => m.app.navigation.openSettings("agent"));
    const back = () => one(m.container, '.koe-window-strip [data-action="back"]');
    expect(back().getAttribute("aria-label")).toBe(es("back_to", "app tests"));

    act(() => m.engines.own.link.current.emit(KoeWire.removed(S_APP_2)));
    await m.settle();
    expect(m.app.navigation.state.value).toMatchObject({ selected: null, settings: [{ kind: "section", id: "agent" }] });
    expect(back().getAttribute("aria-label")).toBe(es("back_to", es("navigation_home")));
    fireEvent.click(back());
    expect(one(m.container, ".koe-window").dataset["view"]).toBe("sessions");
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([es("chat_session_gone", "app tests")]);
  });

  it("an engine taken out of the registry with a chat of it open closes it with a notice", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const remote = sessionRef(REMOTE, SHARED);
    await open(m, remote);
    expect(all(m.container, ".koe-chat")).toHaveLength(1);

    act(() => m.engines.entries.set(m.engines.entries.value.filter((entry) => entry.engineId !== REMOTE)));
    await m.settle();
    expect(all(m.container, ".koe-chat")).toEqual([]);
    expect(m.app.navigation.state.value.selected).toBeNull();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([es("chat_engine_gone", "remote api")]);
  });

  it("a selection that names a session not loaded yet is left alone", async () => {
    const engines = await twoEngines({ connectRemote: false });
    const m = await mount({ features: [sessionsFeature], engines });
    const ghost = sessionRef(REMOTE, "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee");
    await open(m, ghost);
    act(() => void engines.remote.link.connect({ transport: "tcp" }));
    await settle();
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(ghost);
    expect(all(m.container, ".koe-notice")).toEqual([]);
  });
});

/** A notice of the app grouping two plans, one section each, as the engine sends it to Koe. */
const APP_NOTICE = "[KoeCode] Plan 3 · Pagos\n- El paso 2 está parado\n\n[KoeCode] Plan 4 · Web\n- El plan terminó";

describe("ChatItemsTest", () => {
  const ts = 1_000;
  const items: ChatItem[] = [
    user("u1", ts, "Arregla el login"),
    { ...KoeWire.item("u2", 1, ts + 1, "user", { sessionId: S_APP_2, user: { text: "Para", voice: false, delivery: "discarded" } }) },
    assistant("a1", ts + 2, "**Hecho**: primera línea\nsegunda línea\n\n- uno\n- dos\n\n```ts\nconst x = 1;\n```\n[web](https://koecode.ai) [mal](javascript:alert(1))"),
    {
      ...KoeWire.item("t1", 2, ts + 3, "tool", { sessionId: S_APP_2 }),
      tool: {
        toolUseId: "t1",
        name: "Edit",
        input: new Map([["file_path", KoeValue.str("src/login.ts")]]),
        state: "succeeded",
        detail: { primaryInfo: "src/login.ts", resultInfo: "1 cambio" },
        diff: { filePath: "src/login.ts", isNewFile: false, hunks: [{ oldStart: 1, oldLines: 1, newStart: 1, newLines: 1, lines: ["-a", "+b"] }] },
      },
    },
    {
      ...KoeWire.item("s1", 1, ts + 4, "subagent", { sessionId: S_APP_2 }),
      subagent: { agentId: "ag", toolUseId: "t9", subagentType: "Explore", description: "Busca el login", currentTool: "Grep", toolCount: 1, running: true },
    },
    { ...KoeWire.item("p1", 1, ts + 5, "peer", { sessionId: S_APP_2 }), peer: { messageId: "m", text: "Revisa esto", outgoing: false, peerKind: "koe" } },
    { ...KoeWire.item("p2", 1, ts + 6, "peer", { sessionId: S_APP_2 }), peer: { messageId: "n", text: "Listo", outgoing: true, peerKind: "session", sessionName: "web main" } },
    { ...KoeWire.item("p3", 1, ts + 7, "peer", { sessionId: S_APP_2 }), peer: { messageId: "o", text: "Terminó", outgoing: false, peerKind: "background_task" } },
    { ...KoeWire.item("koewire", 1, ts + 8, "peer", { sessionId: S_APP_2 }), peer: { messageId: "q", text: "¿?", outgoing: false, peerKind: "robot" as never } },
    { ...KoeWire.item("p5", 1, ts + 8, "peer", { sessionId: S_APP_2 }), peer: { messageId: "r", text: APP_NOTICE, outgoing: false, peerKind: "app" } },
    // A user's prompt that reads like a notice is still the user's: the item's kind decides, never its text.
    user("u3", ts + 8, "[KoeCode] esto lo escribí yo"),
    { ...KoeWire.permissionItem("toolu_1", ts + 9, 2, "allowed"), sessionId: S_APP_2 },
    { ...KoeWire.item("f1", 1, ts + 10, "files", { sessionId: S_APP_2 }), files: { files: [{ path: "src/login.ts", status: "modified", additions: 3, deletions: 1 }] } },
    { ...KoeWire.statusItem("st1", ts + 11, "cancelled"), sessionId: S_APP_2 },
    { ...KoeWire.statusItem("st2", ts + 12, "background_turn"), sessionId: S_APP_2 },
    { ...KoeWire.item("st3", 1, ts + 13, "status", { sessionId: S_APP_2, status: { code: "rebooted" as never, text: "Engine rebooted" } }) },
    // A command the agent does not support, with the engine's message.
    {
      ...KoeWire.item("st4", 1, ts + 13, "status", {
        sessionId: S_APP_2,
        status: {
          code: "command_unsupported",
          text: "Codex does not support the command /usage",
          message: { code: "chat_command_unsupported", text: "Codex does not support the command /usage", args: new Map([["agent", KoeValue.str("Codex")], ["command", KoeValue.str("/usage")]]) },
        },
      }),
    },
    {
      ...KoeWire.item("e1", 1, ts + 14, "error", { sessionId: S_APP_2 }),
      error: { message: { code: "agent_error", args: new Map([["message", KoeValue.str("se cayó")]]), text: "Agent error: se cayó" } },
    },
    { ...KoeWire.item("x1", 1, ts + 15, "hologram" as never, { sessionId: S_APP_2 }) },
  ];

  async function painted(): Promise<{ m: Mounted; chat: HTMLElement; at: (id: string) => HTMLElement }> {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = () => page(items);
    await open(m, STOPPED);
    const chat = chatOf(m, STOPPED);
    return { m, chat, at: (id) => one(chat, `[data-entry="${id}"]`) };
  }

  it("every kind is painted with its form, the engine's texts resolved in the app's language", async () => {
    const { chat, at } = await painted();
    // Answered permissions are steps. Files remain in history without a row.
    expect(all(chat, "[data-entry]").map((element) => element.dataset.kind)).toEqual([
      "user",
      "user",
      "assistant",
      "tool",
      "subagent",
      "peer",
      "peer",
      "peer",
      "peer",
      "peer",
      "user",
      "status",
      "status",
      "status",
      "status",
      "error",
      "unknown",
    ]);

    // Prompts: no mark under one that went out; the one the agent never saw stays, marked «Cancelado».
    expect(at("u1").dataset.delivery).toBe("received");
    expect(at("u1").querySelector(".koe-chat-footer")).toBeNull();
    expect(at("u2").dataset.delivery).toBe("discarded");
    expect(one(at("u2"), ".koe-chat-delivery").textContent).toBe(es("message_cancelled"));

    // Markdown with single line breaks kept, lists, code; only http(s) links are links.
    const markdown = one(at("a1"), ".koe-markdown");
    expect(one(markdown, "strong").textContent).toBe("Hecho");
    expect(all(markdown, "p")[0]?.querySelectorAll("br")).toHaveLength(1);
    expect(textsOf(markdown, "li")).toEqual(["uno", "dos"]);
    expect(one(markdown, "pre code").textContent).toBe("const x = 1;");
    expect(all(markdown, "a").map((a) => a.getAttribute("href"))).toEqual(["https://koecode.ai"]);

    // The tool, a pill with its summary and its diff card open without a click; unfolded, its input and result.
    expect(one(at("t1"), ".koe-chat-tool-summary").textContent).toBe("src/login.ts");
    expect(all(at("t1"), '[data-field="tool-detail"]')).toEqual([]);
    expect(all(at("t1"), ".koe-diff-line").map((line) => line.dataset.line)).toEqual(["removed", "added"]);
    fireEvent.click(one(at("t1"), "button"));
    expect(textsOf(at("t1"), ".koe-chat-detail-title")).toEqual([es("tool_input"), es("tool_result")]);
    expect(one(at("t1"), "button").getAttribute("aria-expanded")).toBe("true");

    // The subagent: its type named, its task, what it runs.
    expect(at("s1").textContent).toContain(es("subagent_type_explore"));
    expect(at("s1").textContent).toContain(es("subagent_current_tool", "Grep"));
    expect(at("s1").textContent).toContain(es("subagent_tool_count", 1));

    // The other side of a message between sessions, by its peer_kind.
    const peer = (id: string): string => one(at(id), '[data-field="peer-name"]').textContent ?? "";
    expect(peer("p1")).toBe(es("peer_message_delegated_by_koe"));
    expect(peer("p2")).toBe("web main");
    expect(peer("p3")).toBe(es("chat_peer_background_task"));
    expect(peer("koewire")).toBe(es("queue_sender_session"));
    expect(at("p2").dataset.outgoing).toBe("true");
    // A notice of the app is KoeCode's, not the user's: its own message, read whole with its line breaks.
    expect(at("p5").dataset.kind).toBe("peer");
    expect(at("p5").dataset.peerKind).toBe("app");
    expect(peer("p5")).toBe(es("peer_message_from", es("app_name")));
    expect(at("p5").querySelector(".koe-chat-bubble")).toBeNull();
    const disclosure = one(at("p5"), "button");
    expect(disclosure.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(disclosure);
    expect(disclosure.getAttribute("aria-expanded")).toBe("true");
    expect(all(at("p5"), "li").map((item) => item.textContent)).toEqual(["El paso 2 está parado", "El plan terminó"]);
    fireEvent.click(disclosure);
    expect(disclosure.getAttribute("aria-expanded")).toBe("false");
    // The user's «[KoeCode]» text stays the user's bubble.
    expect(at("u3").dataset.kind).toBe("user");
    expect(at("u3").dataset.outgoing).toBe("true");
    expect(one(at("u3"), ".koe-chat-bubble").textContent).toBe("[KoeCode] esto lo escribí yo");
    expect(at("u3").querySelector('[data-field="peer-name"]')).toBeNull();

    // The answered permission without its call: a step with what it asked, in Spanish, and the answer in grey.
    const permission = one(chat, '[data-step="perm-toolu_1"]');
    expect(one(permission, ".koe-thread-object").textContent).toBe(
      engineText({ code: "permission_run", args: new Map([["command", KoeValue.str("rm -rf build/")]]), text: "Run: rm -rf build/" }, "es"),
    );
    expect(one(permission, ".koe-thread-answer").textContent).toBe(es("allow"));

    expect(chat.querySelector("[data-summary]")).toBeNull();
    // The status lines by code (an unknown code shows the engine's
    // text), the error resolved.
    expect(at("st1").textContent).toBe(es("chat_status_cancelled"));
    expect(at("st2").textContent).toBe(es("chat_status_background_turn"));
    expect(at("st3").textContent).toBe("Engine rebooted");
    expect(at("st4").textContent).toBe("Codex no admite el comando /usage");
    expect(one(at("e1"), ".koe-chat-plain").textContent).toBe("se cayó");
    expect(at("x1").textContent).toBe(es("chat_unknown_item", "hologram"));
  });

  it("a link of the agent follows the session's rule: a remote engine's loopback to its Web tab, the rest to the browser", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const browsed: string[] = [];
    const webOpened: string[] = [];
    setDeviceSystem(m.app.client, { copy: async () => {}, open: async (url) => void browsed.push(url), openFolder: async () => {} });
    setSessionWebOpener(m.app.client, async (ref, url) => {
      webOpened.push(`${refKey(ref)} ${url}`);
      return { kind: "done", value: {} };
    });
    const text = "[la app](http://localhost:3000/x) y http://127.0.0.1:8080/y, aparte https://example.com/docs";
    m.engines.own.host.history = (sessionId) => page([assistant("a1", 2_000, text, sessionId)]);
    m.engines.remote.host.history = (sessionId) => page([assistant("a1", 2_000, text, sessionId)]);
    const clickAll = (ref: SessionRef) => {
      for (const link of all(chatOf(m, ref), '[data-entry="a1"] a')) fireEvent.click(link);
    };

    const remote = sessionRef(REMOTE, SHARED);
    await open(m, remote);
    clickAll(remote);
    await m.settle();
    expect(webOpened).toEqual([`${refKey(remote)} http://localhost:3000/x`, `${refKey(remote)} http://127.0.0.1:8080/y`]);
    expect(browsed).toEqual(["https://example.com/docs"]);

    // The own engine's links all go to the browser, as before.
    await open(m, STOPPED);
    clickAll(STOPPED);
    await m.settle();
    expect(webOpened).toHaveLength(2);
    expect(browsed).toEqual(["https://example.com/docs", "http://localhost:3000/x", "http://127.0.0.1:8080/y", "https://example.com/docs"]);
  });
});

/*
 * Writing in a chat: the chat bar's field, the ticks of a prompt through
 * the app's outbox, the echo of other devices, the stop button only for the user's turns, «Trabajando en segundo
 * plano», what a cancel leaves, the drafts and the focus of each session, and the status bar. Over the app's window
 * with its doubles of two engines.
 */
import * as platform from "@koe/platform";
import { CallError, OWN_ENGINE_ID, ProtocolTimeouts } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { FakeRpcError, Gate, KoeWire, KoeWireFixtures, page } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type ChatItem, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { useLayoutEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type TextKey, slot, useApp } from "../../shell/src/index";
import { type Mounted, P_WEB, REMOTE, SHARED, S_APP_2, S_WEB, all, feature, mount, one, textsOf } from "../../shell/test/support";
import { chatDrafts, CHAT_FIELD_MAX_LINES, barVoice, barWave, sessionsFeature, shownAgentTerminals, shownChats, stopHandlers, toolDisplayName } from "../src/index";
import { koeSession } from "../src/testing";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const es = createTexts("es").t;

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const STOPPED = sessionRef(OWN_ENGINE_ID, S_APP_2);
const REMOTE_API = sessionRef(REMOTE, SHARED);
const KOE = "0a0a0a0a-0000-4000-8000-00000000000a";

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const chatOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(ref)}"]`);
const barOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat-bar[data-ref="${refKey(ref)}"]`);
const notesOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat-bar-notes[data-ref="${refKey(ref)}"]`);
const inputOf = (m: Mounted, ref: SessionRef): HTMLTextAreaElement => one(barOf(m, ref), ".koe-chat-input") as HTMLTextAreaElement;
const entryIds = (m: Mounted, ref: SessionRef): string[] => all(chatOf(m, ref), "[data-entry]").map((element) => element.dataset.entry ?? "");
const deliveryOf = (m: Mounted, ref: SessionRef, id: string): string | undefined => one(chatOf(m, ref), `[data-entry="${id}"]`).dataset.delivery;
const sends = (m: Mounted, engine: "own" | "remote" = "own") => m.engines[engine].host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));
const stopButton = (m: Mounted, ref: SessionRef): HTMLElement[] => all(barOf(m, ref), '[data-action="stop"]');
const processingLine = (m: Mounted, ref: SessionRef): string | undefined => all(chatOf(m, ref), ".koe-chat-processing")[0]?.dataset.processing;

function type(m: Mounted, ref: SessionRef, text: string): void {
  fireEvent.change(inputOf(m, ref), { target: { value: text } });
}

const voicePrompt = () => ({ language: "es-ES", sent: () => {} });

function enter(m: Mounted, ref: SessionRef, o: { shiftKey?: boolean } = {}): void {
  fireEvent.keyDown(inputOf(m, ref), { key: "Enter", ...o });
}

/** A wave as voice's: it says it shows (`barWave`) while it does. */
function Wave({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  useLayoutEffect(() => barWave(app.dispatcher).hold(sessionRef), [app, sessionRef]);
  return <button type="button" data-action="activate-voice" />;
}

/** The engine's view of web main, at `rev`, with `changes`. */
function web(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
}

async function emit(m: Mounted, ...frames: Parameters<Mounted["engines"]["own"]["link"]["current"]["emit"]>[0][]): Promise<void> {
  act(() => {
    for (const frame of frames) m.engines.own.link.current.emit(frame);
  });
  await m.settle();
}

const item = (o: { id: string; ts: number; kind: "assistant" | "status"; text?: string; rev?: number; sessionId?: string }): ChatItem =>
  o.kind === "assistant"
    ? KoeWire.assistantItem(o.id, o.ts, o.text ?? "", { sessionId: o.sessionId ?? S_WEB, rev: o.rev ?? 1 })
    : KoeWire.item(o.id, o.rev ?? 1, o.ts, "status", { sessionId: o.sessionId ?? S_WEB, status: { code: "cancelled" } });

describe("ChatFieldTest", () => {
  it("claims native drops only over the field and consumes a Linux file paste without its path", async () => {
    const m = await mount({features:[sessionsFeature]});
    const {host,link} = m.engines.own;
    await open(m, STOPPED);
    act(() => link.drop());
    await m.settle();
    host.sessions = [web(3,{status:"running",imageInput:true})];
    act(() => { link.connect(); });
    await m.settle();
    const listeners = new Set<(id:number,x:number,y:number)=>void>();
    const subscription = vi.spyOn(platform,"listenImageDrops").mockImplementation(async handler => {
      listeners.add(handler);
      return () => { listeners.delete(handler); };
    });
    const ipc = vi.spyOn(platform.tauriPlatformIpc,"invoke").mockResolvedValue(new Uint8Array([1,0,0,0,42]).buffer);
    const previous = document.elementFromPoint;
    const os = vi.spyOn(navigator,"platform","get").mockReturnValue("Linux");
    vi.stubGlobal("isTauri", true);
    try {
      await open(m, WEB);
      const input = inputOf(m,WEB);
      document.elementFromPoint = x => x === 20 ? input : document.body;
      const send = (x:number) => listeners.forEach(handler => handler(7,x,10));
      act(() => send(1));
      expect(ipc).not.toHaveBeenCalled();
      expect(fireEvent.drop(document.body,{dataTransfer:{types:["Files"]}})).toBe(false);
      act(() => send(20));
      await m.settle();
      expect(ipc).toHaveBeenCalledWith("plugin:koe-platform|clipboard_images",{dropId:7});
      ipc.mockClear();
      const paste = (text:string, types = ["text/plain"]) => fireEvent.paste(input, {clipboardData:{
        getData:(type:string) => type === "text/plain" ? text : "", types, files:[],
      }});
      fireEvent.mouseDown(input, {button:1});
      expect(paste("/tmp/selected.png", ["text/uri-list"])).toBe(true);
      expect(fireEvent.keyDown(input,{key:"v",ctrlKey:true})).toBe(true);
      expect(paste("a\tb", ["text/plain","Files"])).toBe(true);
      expect(paste("/tmp/image.png")).toBe(true);
      expect(ipc).not.toHaveBeenCalled();
      expect(paste("/tmp/image.png", ["text/plain","text/uri-list"])).toBe(false);
      await m.settle();
      expect(input.value).toBe("");
      expect(chatDrafts(m.app.dispatcher).files.get(refKey(WEB))).toHaveLength(2);
    } finally {
      document.elementFromPoint = previous;
      os.mockRestore();
      subscription.mockRestore();
      ipc.mockRestore();
      vi.unstubAllGlobals();
    }
  });

  it("previews a draft without editing it and removes just the selected attachment", async () => {
    const m = await mount({features:[sessionsFeature]});
    const draft = chatDrafts(m.app.dispatcher);
    const files = [1,2,3].map(() => new File(["photo"], "sample.png", { type: "image/png" }));
    draft.files.set(refKey(STOPPED), files);
    draft.setDraft(STOPPED, "keep this");
    await open(m, WEB);
    await open(m, STOPPED);
    const notes = one(document.body, ".koe-chat-composer .koe-chat-attachments");
    const second = all(notes, "button.koe-chat-image-open")[1]!;
    expect(second.getAttribute("aria-label")).toBeTruthy();
    fireEvent.click(second);
    await m.settle();
    fireEvent.click(one(document.body, ".koe-chat-image-dialog .koe-ui-dialog-cancel"));
    await m.settle();
    expect(draft.files.get(refKey(STOPPED))).toBe(files);
    fireEvent.click(second);
    await m.settle();
    fireEvent.click(one(document.body, ".koe-chat-image-dialog .koe-ui-dialog-footer > button"));
    await m.settle();
    expect(document.querySelector(".koe-chat-image-dialog")).toBeNull();
    const remaining = draft.files.get(refKey(STOPPED))!;
    expect(remaining).toHaveLength(2);
    expect(remaining[0]).toBe(files[0]);
    expect(remaining[1]).toBe(files[2]);
    expect(draft.draft(STOPPED)).toBe("keep this");
    fireEvent.click(all(notes, ".koe-chat-remove")[0]!);
    expect(draft.files.get(refKey(STOPPED))).toHaveLength(1);
  });

  it("a host copy after the lost acknowledgement replaces the local photo and its retry draft", async () => {
    const m = await mount({features:[sessionsFeature]});
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { imageInput: true })));
    m.engines.own.host.failing.set(RpcMethods.SessionSend.name, "internal");
    const images = [{mimeType:"image/jpeg",data:new Uint8Array([5])}];
    act(() => { m.app.dispatcher.send(WEB,"photo",undefined,images); });
    await m.settle();
    const id = entryIds(m, WEB)[0]!;
    expect(inputOf(m,WEB).value).toBe("photo");
    await emit(m,KoeWire.chat(KoeWire.userItem(id,6000,"photo",{sessionId:S_WEB,rev:2,delivery:"delivered"})));
    expect(entryIds(m,WEB)).toEqual([id]);
    expect(inputOf(m,WEB).value).toBe("");
    expect(chatDrafts(m.app.dispatcher).files.get(refKey(WEB))).toEqual([]);
  });

  it("loses the acknowledgement after acceptance and merges the replay with the retried id", async () => {
    const m = await mount({features:[sessionsFeature]});
    const {host,link} = m.engines.own;
    act(() => link.drop());
    await m.settle();
    host.sessions = [web(3,{status:"running", imageInput:true})];
    act(() => void link.connect());
    await open(m,WEB);
    const first = link.current;
    const call = first.call.bind(first);
    vi.spyOn(first,"call").mockImplementation(async (method,params) => {
      const result = await call(method,params);
      if (method === RpcMethods.SessionSend.name) {
        link.drop();
        throw CallError.disconnected(method,null);
      }
      return result;
    });
    const images = [{mimeType:"image/jpeg",data:new Uint8Array([5])}];
    act(() => { m.app.dispatcher.send(WEB,"photo",undefined,images); });
    await m.settle();
    const id = sends(m)[0]!.messageId;
    act(() => link.continuity.outbox.flush(link.connect()));
    await m.settle();
    await emit(m,KoeWire.chat(KoeWire.userItem(id,6000,"photo",{sessionId:S_WEB,rev:2,delivery:"delivered"})));
    expect(sends(m).map(x=>x.messageId)).toEqual([id,id]);
    expect(entryIds(m,WEB)).toEqual([id]);
    expect(inputOf(m,WEB).value).toBe("");
    expect(chatDrafts(m.app.dispatcher).files.get(refKey(WEB))).toEqual([]);
  });

  it("waits for the image capability patch without requesting another list", async () => {
    const m = await mount({features:[sessionsFeature]});
    const {host, link} = m.engines.own;
    act(() => link.drop());
    await m.settle();
    host.sessions = [web(2, {status:"running"})];
    const images = [{mimeType:"image/png", data:new Uint8Array([5,6])}];
    let id: string | null = null;
    act(() => { id = m.app.dispatcher.send(WEB, "", undefined, images); });
    let after: string | null = null;
    act(() => { after = m.app.dispatcher.send(WEB, "after"); });
    expect(sends(m)).toEqual([]);
    act(() => {
      const session = link.connect();
      link.continuity.outbox.flush(session);
      link.continuity.outbox.flush(session);
    });
    await m.settle();
    expect(sends(m)).toEqual([]);
    const lists = host.callsOf(RpcMethods.SessionList).length;
    await emit(m, KoeWire.patch(3, {imageInput:true}, {sessionId:S_WEB}));
    expect(host.callsOf(RpcMethods.SessionList)).toHaveLength(lists);
    expect(sends(m)).toEqual([{sessionId:S_WEB,messageId:id,text:"",images}, {sessionId:S_WEB,messageId:after,text:"after"}]);
  });

  it("reconnects with one image-only prompt and the original id", async () => {
    const m = await mount({features:[sessionsFeature]});
    const {host, link} = m.engines.own;
    act(() => link.drop());
    await m.settle();
    host.sessions = [web(2, {status:"running", imageInput:true})];
    const images = [{mimeType:"image/png", data:new Uint8Array([5,6])}];
    let id: string | null = null;
    act(() => { id = m.app.dispatcher.send(WEB, "", undefined, images); });
    let after: string | null = null;
    act(() => { after = m.app.dispatcher.send(WEB, "after"); });
    expect(sends(m)).toEqual([]);
    act(() => {
      const session = link.connect();
      link.continuity.outbox.flush(session);
      link.continuity.outbox.flush(session);
    });
    await m.settle();
    expect(sends(m)).toEqual([{sessionId:S_WEB,messageId:id,text:"",images}, {sessionId:S_WEB,messageId:after,text:"after"}]);
  });

  it("a prompt sent shows at once, then reaches the engine and the agent, in one element and with no mark under it", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const gate = new Gate();
    m.engines.own.host.gates.set(RpcMethods.SessionSend.name, gate);

    type(m, WEB, "hola");
    enter(m, WEB);
    // On screen in the key's own turn, before anything is awaited and while the engine holds its answer (the
    // gate): at once, which is what «within 100 ms of the key» asks, without timing a test machine.
    const [id] = entryIds(m, WEB);
    expect(id).toBeDefined();
    expect(deliveryOf(m, WEB, id as string)).toBe("sending");
    expect(inputOf(m, WEB).value).toBe("");
    await m.settle();
    expect(sends(m)).toEqual([{ sessionId: S_WEB, messageId: id, text: "hola" }]);
    expect(deliveryOf(m, WEB, id as string)).toBe("sending");

    act(() => gate.open());
    await m.settle();
    expect(deliveryOf(m, WEB, id as string)).toBe("received");

    // The engine's item, with the prompt's message_id, takes the same place.
    await emit(m, KoeWire.chat(KoeWire.userItem(id as string, 5_000, "hola", { sessionId: S_WEB, rev: 2, delivery: "delivered" })));
    expect(entryIds(m, WEB)).toEqual([id]);
    expect(deliveryOf(m, WEB, id as string)).toBe("delivered");
    // The work thread draws no tick: a prompt that went out says nothing under its bubble.
    expect(one(chatOf(m, WEB), `[data-entry="${id}"]`).querySelector(".koe-chat-footer")).toBeNull();
  });

  it("a prompt written while the engine is down waits with its clock and goes once, with the same message_id, when it is back", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    act(() => m.engines.own.link.drop());
    await m.settle();

    type(m, WEB, "en cola");
    enter(m, WEB);
    await m.settle();
    const [id] = entryIds(m, WEB);
    expect(deliveryOf(m, WEB, id as string)).toBe("queued");
    expect(sends(m)).toEqual([]);

    act(() => {
      const session = m.engines.own.link.connect();
      // What a real protocol session does once its handshake is done (`KoeWireSession`), here twice: it goes once.
      m.engines.own.link.continuity.outbox.flush(session);
      m.engines.own.link.continuity.outbox.flush(session);
    });
    await m.settle();
    expect(sends(m)).toEqual([{ sessionId: S_WEB, messageId: id, text: "en cola" }]);
    expect(entryIds(m, WEB)).toEqual([id]);
    expect(deliveryOf(m, WEB, id as string)).toBe("received");
  });

  it("a prompt the outbox gives up on reads «No enviado» and its retry sends it again with the same message_id", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    vi.useFakeTimers();
    act(() => m.engines.own.link.drop());
    type(m, WEB, "perdido");
    enter(m, WEB);
    await act(async () => vi.advanceTimersByTimeAsync(ProtocolTimeouts.OUTBOX_TTL_MS + 1));
    await m.settle();
    const [id] = entryIds(m, WEB);
    expect(deliveryOf(m, WEB, id as string)).toBe("failed");
    expect(textsOf(chatOf(m, WEB), `[data-entry="${id}"] .koe-chat-delivery`)).toEqual([es("message_not_sent")]);
    vi.useRealTimers();

    act(() => void m.engines.own.link.connect());
    await m.settle();
    expect(sends(m)).toEqual([]);
    fireEvent.click(one(chatOf(m, WEB), `[data-entry="${id}"] [data-action="retry"]`));
    await m.settle();
    expect(sends(m)).toEqual([{ sessionId: S_WEB, messageId: id, text: "perdido" }]);
    expect(entryIds(m, WEB)).toEqual([id]);
    expect(deliveryOf(m, WEB, id as string)).toBe("received");
  });

  it("restores a prompt refused by the terminal and retries it under its original id", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const host = m.engines.own.host;
    host.handlers.set(RpcMethods.SessionSend.name, () => {
      throw new FakeRpcError("conflict", "input", {detail: {code: "session_input_in_use", text: "input"}});
    });
    type(m, WEB, "chat");
    enter(m, WEB);
    await m.settle();
    expect(inputOf(m, WEB).value).toBe("chat");
    expect(chatOf(m, WEB).textContent).toContain("borrador");
    host.handlers.delete(RpcMethods.SessionSend.name);
    enter(m, WEB);
    await m.settle();
    const [id] = entryIds(m, WEB);
    expect(sends(m).map(p => p.messageId)).toEqual([id, id]);
    expect(inputOf(m, WEB).value).toBe("");
  });

  it("a prompt the engine refuses is «No enviado», with its retry", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    m.engines.own.host.failing.set(RpcMethods.SessionSend.name, "unavailable");
    type(m, WEB, "rechazado");
    enter(m, WEB);
    await m.settle();
    const [id] = entryIds(m, WEB);
    expect(deliveryOf(m, WEB, id as string)).toBe("failed");

    m.engines.own.host.failing.delete(RpcMethods.SessionSend.name);
    fireEvent.click(one(chatOf(m, WEB), `[data-entry="${id}"] [data-action="retry"]`));
    await m.settle();
    expect(sends(m).map((params) => params.messageId)).toEqual([id, id]);
    expect(deliveryOf(m, WEB, id as string)).toBe("received");
  });

  it("writing to a stopped session sends with session.send, without a session.start first", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, STOPPED);
    type(m, STOPPED, "despierta");
    enter(m, STOPPED);
    await m.settle();
    expect(sends(m)).toEqual([{ sessionId: S_APP_2, messageId: entryIds(m, STOPPED)[0], text: "despierta" }]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionStart)).toEqual([]);
  });

  it("a prompt written on another device or in the terminal shows in its place by ts, without reloading", async () => {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = () => page([KoeWire.userItem("u1", 1_000, "uno", { sessionId: S_WEB }), KoeWire.assistantItem("a3", 3_000, "tres", { sessionId: S_WEB })]);
    await open(m, WEB);
    const histories = m.engines.own.host.callsOf(RpcMethods.ChatHistory).length;

    await emit(m, KoeWire.chat(KoeWire.userItem("u2", 2_000, "desde el iPhone", { sessionId: S_WEB })));
    expect(entryIds(m, WEB)).toEqual(["u1", "u2", "a3"]);
    expect(one(chatOf(m, WEB), '[data-entry="u2"]').textContent).toContain("desde el iPhone");
    expect(m.engines.own.host.callsOf(RpcMethods.ChatHistory).length).toBe(histories);
  });

  it("a prompt sent here takes the chat down to it; one from another device leaves the view where the user put it", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const list = one(chatOf(m, WEB), ".koe-chat-list");
    let top = 100;
    Object.defineProperty(list, "scrollHeight", { configurable: true, get: () => 1_000 });
    Object.defineProperty(list, "clientHeight", { configurable: true, get: () => 200 });
    Object.defineProperty(list, "scrollTop", { configurable: true, get: () => top, set: (value: number) => (top = value) });
    fireEvent.scroll(list);

    await emit(m, KoeWire.chat(KoeWire.userItem("u2", 2_000, "desde el iPhone", { sessionId: S_WEB })));
    expect(entryIds(m, WEB)).toContain("u2");
    expect(top).toBe(100);

    type(m, WEB, "desde aquí");
    enter(m, WEB);
    await m.settle();
    expect(top).toBe(1_000);
  });

  it("a notice of the app reaching Koe while its input has text is its own message: the draft stays, nothing is sent", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const koe = koeSession(KOE);
    m.engines.own.host.sessions = [...m.engines.own.host.sessions, koe];
    await emit(m, KoeWire.upsert(koe));
    const ref = sessionRef(OWN_ENGINE_ID, KOE);
    await open(m, ref);
    type(m, ref, "hola, quiero");
    act(() => inputOf(m, ref).focus());

    const notice = "[KoeCode] Plan 3 · Pagos\n- El paso 2 está parado\n\n[KoeCode] Plan 4 · Web\n- El plan terminó";
    await emit(m, KoeWire.chat({ ...KoeWire.item("n1", 1, 2_000, "peer", { sessionId: KOE }), peer: { messageId: "n1", text: notice, outgoing: false, peerKind: "app" } }));

    expect(inputOf(m, ref).value).toBe("hola, quiero");
    expect(document.activeElement).toBe(inputOf(m, ref));
    expect(sends(m)).toEqual([]);
    const entry = one(chatOf(m, ref), '[data-entry="n1"]');
    expect(entry.dataset.kind).toBe("peer");
    expect(entry.dataset.peerKind).toBe("app");
    expect(one(entry, '[data-field="peer-name"]').textContent).toBe(es("peer_message_from", es("app_name")));
    expect(one(entry, ".koe-markdown").textContent).toBe(notice);
    expect(all(chatOf(m, ref), '[data-kind="user"]')).toEqual([]);
  });

  it("the stop button is offered only while a turn of the user's works or compacts, and calls session.cancel", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    expect(stopButton(m, WEB)).toEqual([]);
    expect(processingLine(m, WEB)).toBeUndefined();

    // A turn without turn_origin is the user's.
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    expect(stopButton(m, WEB)).toHaveLength(1);
    expect(processingLine(m, WEB)).toBe("user");
    expect(textsOf(chatOf(m, WEB), ".koe-chat-processing")).toEqual([es("processing")]);

    await emit(m, KoeWire.upsert(web(3, { activity: "compacting", turnOrigin: "user" })));
    expect(stopButton(m, WEB)).toHaveLength(1);

    fireEvent.click(one(barOf(m, WEB), '[data-action="stop"]'));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.SessionCancel).map((call) => call.paramsOf(RpcMethods.SessionCancel))).toEqual([{ sessionId: S_WEB }]);

    await emit(m, KoeWire.upsert(web(4, { activity: "idle" })));
    expect(stopButton(m, WEB)).toEqual([]);
    expect(processingLine(m, WEB)).toBeUndefined();
  });

  it("a stop the engine refuses says so", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    m.engines.own.host.failing.set(RpcMethods.SessionCancel.name, "unavailable");
    fireEvent.click(one(barOf(m, WEB), '[data-action="stop"]'));
    await m.settle();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([es("chat_stop_failed")]);
  });

  it("a turn of the engine's own reads «Trabajando en segundo plano», discreetly, without stop, also while it compacts", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working", turnOrigin: "background" })));
    expect(processingLine(m, WEB)).toBe("background");
    expect(textsOf(chatOf(m, WEB), ".koe-chat-processing")).toEqual([es("working_in_background")]);
    expect(stopButton(m, WEB)).toEqual([]);

    await emit(m, KoeWire.upsert(web(3, { activity: "compacting", turnOrigin: "background" })));
    expect(processingLine(m, WEB)).toBe("background");
    expect(stopButton(m, WEB)).toEqual([]);
  });

  it("a prompt the engine discarded stays, grey and «Cancelado», with the turn's cancelled line", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, KoeWire.chat(KoeWire.userItem("u1", 1_000, "para", { sessionId: S_WEB })));
    await emit(m, KoeWire.chat(KoeWire.userItem("u1", 1_000, "para", { sessionId: S_WEB, rev: 2, delivery: "discarded" })), KoeWire.chat(item({ id: "s1", ts: 2_000, kind: "status" })));
    expect(entryIds(m, WEB)).toEqual(["u1", "s1"]);
    expect(deliveryOf(m, WEB, "u1")).toBe("discarded");
    expect(textsOf(chatOf(m, WEB), '[data-entry="u1"] .koe-chat-delivery')).toEqual([es("message_cancelled")]);
    expect(one(chatOf(m, WEB), '[data-entry="s1"]').textContent).toBe(es("chat_status_cancelled"));
  });

  it("after a cancel, what the turn sends next is painted, and the stop comes back only for a turn of the user's", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working", turnOrigin: "user" })), KoeWire.chat(KoeWire.userItem("u1", 1_000, "haz algo", { sessionId: S_WEB })));
    fireEvent.click(one(barOf(m, WEB), '[data-action="stop"]'));
    await m.settle();
    await emit(m, KoeWire.chat(item({ id: "s1", ts: 2_000, kind: "status" })), KoeWire.upsert(web(3, { activity: "idle" })));
    expect(stopButton(m, WEB)).toEqual([]);

    // The turn went on: everything that comes after the cancel is in its place.
    await emit(m, KoeWire.upsert(web(4, { activity: "working", turnOrigin: "user" })), KoeWire.chat(item({ id: "a1", ts: 3_000, kind: "assistant", text: "sigo" })), KoeWire.chat(KoeWire.toolItem("t1", 4_000, "running", 1)));
    expect(entryIds(m, WEB)).toEqual(["u1", "s1", "a1"]);
    expect(stopButton(m, WEB)).toHaveLength(1);

    await emit(m, KoeWire.upsert(web(5, { activity: "working", turnOrigin: "background" })), KoeWire.chat(item({ id: "a2", ts: 5_000, kind: "assistant", text: "en segundo plano" })));
    expect(entryIds(m, WEB)).toEqual(["u1", "s1", "a1", "a2"]);
    expect(stopButton(m, WEB)).toEqual([]);
  });

  it("Enter sends, Shift+Enter breaks the line, and a blank text is not sent", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const sendButton = (): HTMLButtonElement => one(barOf(m, WEB), '[data-action="send"]') as HTMLButtonElement;

    type(m, WEB, "   \n  ");
    expect(sendButton().disabled).toBe(true);
    enter(m, WEB);
    fireEvent.click(sendButton());
    await m.settle();
    expect(entryIds(m, WEB)).toEqual([]);
    expect(sends(m)).toEqual([]);

    // An Enter that an input method takes (composing, or WebKit's key code 229) never sends.
    type(m, WEB, "にほん");
    expect(fireEvent.keyDown(inputOf(m, WEB), { key: "Enter", isComposing: true })).toBe(true);
    expect(fireEvent.keyDown(inputOf(m, WEB), { key: "Enter", keyCode: 229 })).toBe(true);
    await m.settle();
    expect(sends(m)).toEqual([]);

    type(m, WEB, "primera");
    const event = fireEvent.keyDown(inputOf(m, WEB), { key: "Enter", shiftKey: true });
    // Shift+Enter is left to the input, which breaks the line.
    expect(event).toBe(true);
    expect(entryIds(m, WEB)).toEqual([]);
    type(m, WEB, "primera\nsegunda");
    expect(fireEvent.keyDown(inputOf(m, WEB), { key: "Enter" })).toBe(false);
    await m.settle();
    expect(sends(m).map((params) => params.text)).toEqual(["primera\nsegunda"]);

    // Send keeps the focus in the field: a press does not take it, and once sent (the button goes) it comes back.
    type(m, WEB, "con el botón");
    expect(sendButton().disabled).toBe(false);
    expect(fireEvent.mouseDown(sendButton())).toBe(false);
    act(() => sendButton().focus());
    fireEvent.click(sendButton());
    await m.settle();
    expect(sends(m).map((params) => params.text)).toEqual(["primera\nsegunda", "con el botón"]);
    expect(document.activeElement).toBe(inputOf(m, WEB));
  });

  it("each session keeps its own draft, across engines; the shown session's field takes the focus, as on the Mac", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    expect(document.activeElement).toBe(inputOf(m, WEB));
    type(m, WEB, "a medio escribir");

    await open(m, REMOTE_API);
    expect(inputOf(m, REMOTE_API).value).toBe("");
    expect(document.activeElement).toBe(inputOf(m, REMOTE_API));
    type(m, REMOTE_API, "otro motor");

    await open(m, STOPPED);
    expect(inputOf(m, STOPPED).value).toBe("");

    await open(m, WEB);
    expect(inputOf(m, WEB).value).toBe("a medio escribir");
    expect(document.activeElement).toBe(inputOf(m, WEB));
    await open(m, REMOTE_API);
    expect(inputOf(m, REMOTE_API).value).toBe("otro motor");
    expect(document.activeElement).toBe(inputOf(m, REMOTE_API));

    // Sending empties only its own draft.
    enter(m, REMOTE_API);
    await m.settle();
    expect(sends(m, "remote").map((params) => params.text)).toEqual(["otro motor"]);
    expect(inputOf(m, REMOTE_API).value).toBe("");
    await open(m, WEB);
    expect(inputOf(m, WEB).value).toBe("a medio escribir");
  });

  it("the field does not take the focus from another field the user types in, nor while a dialog is open", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const elsewhere = document.createElement("input");
    document.body.append(elsewhere);
    try {
      act(() => elsewhere.focus());
      await open(m, WEB);
      expect(document.activeElement).toBe(elsewhere);

      act(() => elsewhere.blur());
      const dialog = document.createElement("div");
      dialog.setAttribute("aria-modal", "true");
      document.body.append(dialog);
      await open(m, REMOTE_API);
      expect(document.activeElement).not.toBe(inputOf(m, REMOTE_API));
      dialog.remove();
      await open(m, WEB);
      expect(document.activeElement).toBe(inputOf(m, WEB));
    } finally {
      elsewhere.remove();
    }
  });

  it("the field grows with its lines up to six, then scrolls, and fits again when its width changes", async () => {
    // The field's observer, told when the field's box changes.
    const observed: { element: Element; callback: () => void }[] = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        private readonly callback: () => void;
        constructor(callback: () => void) {
          this.callback = callback;
        }
        observe(element: Element): void {
          observed.push({ element, callback: this.callback });
        }
        disconnect(): void {}
      },
    );
    const resized = (element: Element): void => observed.filter((o) => o.element === element).forEach((o) => o.callback());
    try {
      const m = await mount({ features: [sessionsFeature] });
      await open(m, WEB);
      const input = inputOf(m, WEB);
      input.style.lineHeight = "20px";
      let content = 20;
      let width = 600;
      Object.defineProperty(input, "scrollHeight", { configurable: true, get: () => content });
      Object.defineProperty(input, "clientWidth", { configurable: true, get: () => width });
      type(m, WEB, "una");
      expect(input.style.height).toBe("20px");
      content = 60;
      type(m, WEB, "una\ndos\ntres");
      expect(input.style.height).toBe("60px");
      content = 900;
      type(m, WEB, "muchas líneas\n".repeat(40));
      expect(input.style.height).toBe(`${20 * CHAT_FIELD_MAX_LINES}px`);

      // A narrower window wraps a line more: the same text, one line taller.
      content = 20;
      type(m, WEB, "una línea larga que se parte");
      expect(input.style.height).toBe("20px");
      content = 40;
      width = 300;
      act(() => resized(input));
      expect(input.style.height).toBe("40px");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("one bar at the session's foot, on every tab, the whole width: the turn's stop on the left, the field in its frame with send inside its end, the voice button on the right; the agent is in the status bar, its permission mode nowhere (as on the Mac)", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working", permissionMode: "plan", provider: "codex" })));
    const bar = barOf(m, WEB);
    expect(bar.parentElement!.dataset.slot).toBe("session.statusBar");
    expect(bar.dataset.shows).toBe("field");
    expect(chatOf(m, WEB).querySelector(".koe-chat-input")).toBeNull();
    expect(all(one(bar, ".koe-chat-bar-start"), "[data-action]").map((e) => e.dataset.action)).toEqual(["stop"]);
    const frame = one(bar, ".koe-chat-bar-frame");
    expect([...frame.children].map((e) => e.className.split(" ").find((c) => c.startsWith("koe-chat-")))).toEqual(["koe-chat-input", "koe-chat-bar-send"]);
    // Without voice send stays inside the field, disabled while it is empty.
    expect((one(frame, '[data-action="send"]') as HTMLButtonElement).disabled).toBe(true);
    // One stop in the whole window.
    expect(all(m.container, '[data-action="stop"]')).toHaveLength(1);
    expect(shownChats(m.app.dispatcher).has(WEB)).toBe(true);
    const status = one(m.container, '.koe-agent-tab > .koe-slot[data-slot="session.agentStatus"]');
    expect(one(status, '[data-field="session-agent"]').getAttribute("aria-label")).toBe(es("session_agent", es("provider_codex")));
    expect(all(status, '[data-field="session-mode"]')).toEqual([]);
    expect(status.textContent).not.toContain(es("agent_mode_plan"));
  });

  it("the voice button stays on the right; send shows inside the field's end once it has text", async () => {
    let running = false;
    const voice = feature("voice-test", { slots: [slot("session.barButton", { id: "voice", order: 0, render: ({ ref }) => (running ? <Wave sessionRef={ref} /> : null) })] });
    const m = await mount({ features: [sessionsFeature, voice] });
    await open(m, WEB);
    const end = (): string[] => all(one(barOf(m, WEB), ".koe-chat-bar-end"), "[data-action]").map((e) => e.dataset.action ?? "");
    const inField = (): string[] => all(one(barOf(m, WEB), ".koe-chat-bar-frame"), "[data-action]").map((e) => e.dataset.action ?? "");
    // Before voice runs (its slot paints nothing), send stays in the field, disabled.
    expect(end()).toEqual([]);
    expect(inField()).toEqual(["send"]);
    expect((one(barOf(m, WEB), '[data-action="send"]') as HTMLButtonElement).disabled).toBe(true);
    running = true;
    await open(m, REMOTE_API);
    await open(m, WEB);
    expect(end()).toEqual(["activate-voice"]);
    expect(inField()).toEqual([]);
    type(m, WEB, "  ");
    expect(inField()).toEqual([]);
    type(m, WEB, "hola");
    expect(inField()).toEqual(["send"]);
    expect(end()).toEqual(["activate-voice"]);
    enter(m, WEB);
    await m.settle();
    expect(inField()).toEqual([]);
    expect(end()).toEqual(["activate-voice"]);
  });

  it("voice keeps the chat draft between its controls and Finish and sends it with dictation's language", async () => {
    const voice = feature("voice-test", { slots: [slot("session.barVoice", { id: "voice", order: 0, render: ({ ref, part }) => <span data-test={`voice-${part}`}>{refKey(ref)}</span> })] });
    const m = await mount({ features: [sessionsFeature, voice] });
    await open(m, WEB);
    type(m, WEB, "a medio escribir");
    let release = (): void => {};
    act(() => {
      release = barVoice(m.app.dispatcher).hold(WEB, voicePrompt);
    });
    const bar = barOf(m, WEB);
    expect(bar.dataset.shows).toBe("voice");
    expect(bar.dataset.middle).toBe("field");
    expect(inputOf(m, WEB).value).toBe("a medio escribir");
    fireEvent.keyDown(inputOf(m, WEB), { key: "Escape" });
    expect(inputOf(m, WEB).value).toBe("a medio escribir");
    expect(sends(m)).toEqual([]);
    enter(m, WEB);
    await m.settle();
    expect(sends(m)).toMatchObject([{ text: "a medio escribir", voice: { language: "es-ES" } }]);
    expect(inputOf(m, WEB).value).toBe("");
    type(m, WEB, "a medio escribir");
    expect(all(one(bar, ".koe-chat-bar-start"), "[data-test]").map((e) => e.dataset.test)).toEqual(["voice-start", "voice-skip"]);
    expect(all(one(bar, ".koe-chat-bar-end"), "[data-test]").map((e) => e.dataset.test)).toEqual(["voice-end"]);
    expect(textsOf(bar, '[data-test="voice-start"]')).toEqual([refKey(WEB)]);
    // Voice ending on its own while the user types in a terminal (a split pane) leaves the focus there.
    const terminal = document.createElement("div");
    terminal.className = "koe-terminal";
    const keys = document.createElement("textarea");
    terminal.append(keys);
    document.body.append(terminal);
    try {
      act(() => keys.focus());
      act(() => release());
      expect(barOf(m, WEB).dataset.shows).toBe("field");
      expect(inputOf(m, WEB).value).toBe("a medio escribir");
      expect(document.activeElement).toBe(keys);

      // Ended from the bar (the focus left with «Finalizar»), the field takes it back.
      act(() => {
        release = barVoice(m.app.dispatcher).hold(WEB, voicePrompt);
      });
      act(() => keys.blur());
      act(() => release());
      expect(document.activeElement).toBe(inputOf(m, WEB));
    } finally {
      terminal.remove();
    }
  });

  it("with the engine down, the field says it (its glyph and hint), stays editable, and what is sent reads «En cola»", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    expect(barOf(m, WEB).querySelector('[data-field="offline"]')).toBeNull();
    expect(inputOf(m, WEB).placeholder).toBe(es("chat_message_hint"));
    // Voice's notes float at the foot of the session's panels: above the whole block of bars, whatever it holds.
    expect(notesOf(m, WEB).parentElement!.className).toBe("koe-panels");
    act(() => m.engines.own.link.drop());
    await m.settle();
    // Nothing above the bar: the field's leading glyph says the whole sentence, and its hint the short one.
    expect(notesOf(m, WEB).children).toHaveLength(0);
    const glyph = one(barOf(m, WEB), '.koe-chat-bar-frame > [data-field="offline"]');
    expect(glyph.getAttribute("aria-label")).toBe(es("chat_composer_offline"));
    expect(glyph.title).toBe(es("chat_composer_offline"));
    expect(glyph.nextElementSibling).toBe(inputOf(m, WEB));
    expect(inputOf(m, WEB).placeholder).toBe("Sin conexión: se envía al volver");
    expect(inputOf(m, WEB).readOnly).toBe(false);
    type(m, WEB, "luego");
    enter(m, WEB);
    await m.settle();
    const [id] = entryIds(m, WEB);
    expect(textsOf(chatOf(m, WEB), `[data-entry="${id}"] .koe-chat-delivery`)).toEqual(["En cola"]);
    expect(one(chatOf(m, WEB), `[data-entry="${id}"] .koe-chat-delivery`).dataset.mark).toBe("queued");
  });

  it("away from the chat the bar keeps the field, with no status line: what is typed goes to the agent, the field takes no focus there and takes it when the chat comes", async () => {
    const other = feature("test-tabs", { tabs: [{ id: "git", icon: "doc", title: "test_git" as TextKey, projectTab: false, render: () => <p data-content="git" /> }] });
    const m = await mount({ features: [sessionsFeature, other] });
    await open(m, WEB);
    act(() => void m.app.context.navigate({ kind: "session", ref: WEB, tab: "git" }));
    await m.settle();
    expect(barOf(m, WEB).dataset.shows).toBe("field");
    expect(barOf(m, WEB).dataset.middle).toBe("field");
    expect(barOf(m, WEB).querySelector('[data-action="open-chat"]')).toBeNull();
    expect(barOf(m, WEB).querySelector('[data-field="last-line"]')).toBeNull();
    act(() => inputOf(m, WEB).blur());
    expect(document.activeElement).not.toBe(inputOf(m, WEB));

    type(m, WEB, "desde git");
    enter(m, WEB);
    await m.settle();
    expect(sends(m).map((sent) => sent.text)).toEqual(["desde git"]);
    expect(inputOf(m, WEB).value).toBe("");

    // Outside the chat the voice row keeps its middle empty.
    let release = (): void => {};
    act(() => {
      release = barVoice(m.app.dispatcher).hold(WEB, voicePrompt);
    });
    expect(barOf(m, WEB).dataset.middle).toBe("none");
    expect(barOf(m, WEB).querySelector(".koe-chat-input")).toBeNull();
    act(() => release());
    expect(barOf(m, WEB).dataset.shows).toBe("field");
    expect(document.activeElement).not.toBe(inputOf(m, WEB));

    // Back to the chat: the field takes the focus as the chat comes.
    act(() => void m.app.context.navigate({ kind: "session", ref: WEB, tab: "agent" }));
    await m.settle();
    expect(document.activeElement).toBe(inputOf(m, WEB));
  });

  it("over the agent's terminal the bar has no field, as the terminal has its own input: the stop in a turn and the wave; the draft waits and comes back", async () => {
    const voice = feature("voice-test", { slots: [slot("session.barButton", { id: "voice", order: 0, render: ({ ref }) => <Wave sessionRef={ref} /> })] });
    const m = await mount({ features: [sessionsFeature, voice] });
    await open(m, WEB);
    type(m, WEB, "a medio escribir");
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    let release = (): void => {};
    act(() => {
      release = shownAgentTerminals(m.app.dispatcher).hold(WEB);
    });
    const bar = barOf(m, WEB);
    expect(bar.dataset.shows).toBe("controls");
    expect(bar.dataset.middle).toBe("none");
    expect(bar.querySelector(".koe-chat-input")).toBeNull();
    expect(bar.querySelector('[data-action="open-chat"]')).toBeNull();
    expect(all(one(bar, ".koe-chat-bar-start"), "[data-action]").map((e) => e.dataset.action)).toEqual(["stop"]);
    expect(all(one(bar, ".koe-chat-bar-end"), "[data-action]").map((e) => e.dataset.action)).toEqual(["activate-voice"]);
    let endVoice = (): void => {};
    act(() => {
      endVoice = barVoice(m.app.dispatcher).hold(WEB, voicePrompt);
    });
    expect(bar.dataset.shows).toBe("voice");
    expect(bar.querySelector(".koe-chat-input")).toBeNull();
    act(() => endVoice());
    act(() => release());
    expect(barOf(m, WEB).dataset.shows).toBe("field");
    expect(inputOf(m, WEB).value).toBe("a medio escribir");
  });

  it("with a stop handler held (voice on in the session), the stop goes through it and not session.cancel", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    const stopped: string[] = [];
    const release = stopHandlers(m.app.dispatcher).set(WEB, () => stopped.push("voice"));
    fireEvent.click(one(barOf(m, WEB), '[data-action="stop"]'));
    await m.settle();
    expect(stopped).toEqual(["voice"]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionCancel)).toEqual([]);
    release();
    fireEvent.click(one(barOf(m, WEB), '[data-action="stop"]'));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.SessionCancel)).toHaveLength(1);
  });

  it("the Agent tab's status bar says the session's state with its dot, its mode and the tool in progress, beside git and voice; the bottom bar has none of them", async () => {
    const git = feature("git-test", { slots: [slot("session.agentStatus", { id: "git", order: 10, render: () => <span data-test="git">main</span> })] });
    const voice = feature("voice-test", {
      slots: [
        slot("session.agentStatus", { id: "voice", order: 30, render: () => <span data-test="voice">voz</span> }),
      ],
    });
    const m = await mount({ features: [sessionsFeature, git, voice] });
    await open(m, WEB);
    const bar = (): HTMLElement => one(m.container, '.koe-agent-tab > .koe-slot[data-slot="session.agentStatus"]');
    const parts = (): string[] => [...bar().children].map((child) => (child as HTMLElement).dataset.test ?? (child as HTMLElement).className);

    expect(parts()).toEqual(["koe-status-bar-session", "git", "voice"]);
    expect(textsOf(bar(), ".koe-status-bar-text")).toEqual([es("ready")]);
    expect(one(bar(), ".koe-ui-status-dot").dataset.color).toBe("green");
    expect(all(bar(), '[data-field="current-tool"]')).toEqual([]);
    // The bottom bar holds only the chat bar.
    const bottom = one(m.container, '.koe-session-content > .koe-slot[data-slot="session.statusBar"]');
    expect([...bottom.children].map((child) => child.className)).toEqual(["koe-chat-bar"]);

    await emit(m, KoeWire.upsert(web(2, { activity: "working", currentTool: "Bash" })));
    expect(textsOf(bar(), ".koe-status-bar-text")).toEqual([es("processing")]);
    expect(one(bar(), ".koe-ui-status-dot").dataset.color).toBe("blue");
    expect(textsOf(bar(), '[data-field="current-tool"]')).toEqual(["Bash"]);
    expect(one(bar(), '[data-field="current-tool"]').title).toBe(es("subagent_current_tool", "Bash"));
    expect(parts()).toEqual(["koe-status-bar-session", "koe-status-chip koe-status-bar-tool", "git", "voice"]);

    await emit(m, KoeWire.upsert(web(3, { activity: "working", turnOrigin: "background" })));
    expect(textsOf(bar(), ".koe-status-bar-text")).toEqual([es("working_in_background")]);
    expect(all(bar(), '[data-field="current-tool"]')).toEqual([]);

    await emit(m, KoeWire.upsert(web(4, { activity: "compacting" })));
    expect(textsOf(bar(), ".koe-status-bar-text")).toEqual([es("compacting_context")]);
    expect(one(bar(), ".koe-ui-status-dot").dataset.color).toBe("purple");

    // A block says «Bloqueada», its reason and when the agent can be used again.
    const retryAt = Date.UTC(2026, 11, 4, 18, 0);
    await emit(m, KoeWire.upsert(web(5, { state: "waiting_for_user", waitingFor: { kind: "blocked", signal: "protocol", reason: "usage_limit", retryAt } })));
    const at = new Intl.DateTimeFormat("es", { dateStyle: "medium", timeStyle: "short" }).format(new Date(retryAt));
    expect(textsOf(bar(), ".koe-status-bar-text")).toEqual([`Bloqueada: sin créditos o límite de uso · disponible de nuevo: ${at}`]);
    expect(one(bar(), ".koe-status-bar-session").dataset.block).toBe("usage_limit");
    expect(one(bar(), ".koe-ui-status-dot").dataset.color).toBe("orange");

    await open(m, STOPPED);
    expect(textsOf(bar(), ".koe-status-bar-text")).toEqual([es("process_state_stopped")]);
    expect(one(bar(), ".koe-ui-status-dot").dataset.color).toBe("gray");
    expect(parts()).toEqual(["koe-status-bar-session", "git", "voice"]);
  });

  it("names an MCP tool «server · tool», as the Mac's ToolHelper", () => {
    expect(toolDisplayName("mcp__koecode__list_tasks")).toBe("koecode · list_tasks");
    expect(toolDisplayName("Bash")).toBe("Bash");
  });
});

/* Android's `state/ClientDispatcherTest.kt`: every action as its KoeWire call, routed by `SessionRef`. */
import { ProtocolTimeouts } from "@koe/koewire-client";
import { FakeHost, Gate, KoeWire, type StoreRig, page, resultFields, settle, storeRig, requestIdOf } from "@koe/testing";
import { type PermissionOption, RpcMethods, type VoiceOptions } from "@koecode/koewire";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ActionResult, ClientDispatcher, HostAction, decisionOfOption, type SessionChat, type SessionRef, type UserEntry, sessionRef } from "../src/index";

const DONE = ActionResult.done(undefined);

function rig(o: { connect?: boolean } = {}): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.sessions = [KoeWire.session()];
  host.projects = [KoeWire.project()];
  host.seq = 10;
  let next = 0;
  return storeRig(host, {
    ...o,
    dispatcher: (client) =>
      new ClientDispatcher(client, { wallClock: () => 42, newMessageId: () => `00000000-0000-4000-8000-${String(++next).padStart(12, "0")}` }),
  });
}

const ref = (r: StoreRig): SessionRef => sessionRef(r.host.engineId, KoeWire.S1);
const chat = (r: StoreRig): SessionChat => r.store.state.value.chat(KoeWire.S1);
const prompt = (r: StoreRig, id: string): UserEntry => chat(r).get(id) as UserEntry;
const sends = (r: StoreRig) => r.host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));

afterEach(() => {
  vi.useRealTimers();
});

describe("ClientDispatcherTest", () => {
  it("send shows the prompt at once and marks it received when the host takes it", async () => {
    const r = await rig();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.SessionSend.name, gate);
    const id = r.dispatcher.send(ref(r), "hola") as string;
    const local = prompt(r, id);
    expect(local.delivery).toBe("sending");
    expect(local.text).toBe("hola");
    expect(local.ts).toBe(42);

    gate.open();
    await settle();
    expect(sends(r)).toEqual([{ sessionId: KoeWire.S1, messageId: id, text: "hola" }]);
    expect(prompt(r, id).delivery).toBe("received");

    // The host's copy says where it is from then on.
    r.link.current.emit(KoeWire.chat(KoeWire.userItem(id, 50, "hola", { delivery: "delivered", rev: 2 })));
    await settle();
    expect(prompt(r, id).delivery).toBe("delivered");
  });

  it("send while disconnected waits in the outbox and goes with the next session", async () => {
    const r = await rig({ connect: false });
    const id = r.dispatcher.send(ref(r), "offline") as string;
    await settle();
    expect(r.host.calls).toEqual([]);
    expect(prompt(r, id).delivery).toBe("sending");
    expect(r.link.continuity.outbox.pending()).toEqual([id]);

    const session = r.link.connect();
    // What a real protocol session does once its handshake is done.
    r.link.continuity.outbox.flush(session);
    await settle();
    expect(sends(r).map((params) => params.messageId)).toEqual([id]);
    expect(prompt(r, id).delivery).toBe("received");
  });

  it("a prompt the host refuses fails and can be retried with the same id", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.SessionSend.name, "not_found");
    const id = r.dispatcher.send(ref(r), "hola") as string;
    await settle();
    expect(prompt(r, id).delivery).toBe("failed");

    r.host.failing.clear();
    expect(r.dispatcher.retry(ref(r), id)).toBe(true);
    await settle();
    expect(sends(r).map((params) => params.messageId)).toEqual([id, id]);
    expect(prompt(r, id).delivery).toBe("received");
    expect(r.dispatcher.retry(ref(r), id)).toBe(false);
  });

  it("a dictated prompt carries its voice options, and a retry keeps them", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.SessionSend.name, "not_found");
    const voice: VoiceOptions = { language: "es-ES" };
    const id = r.dispatcher.send(ref(r), "hola", voice) as string;
    expect(prompt(r, id).voice).toBe(true);
    await settle();
    expect(prompt(r, id).delivery).toBe("failed");

    r.host.failing.clear();
    expect(r.dispatcher.retry(ref(r), id)).toBe(true);
    await settle();
    const sent = { sessionId: KoeWire.S1, messageId: id, text: "hola", voice };
    expect(sends(r)).toEqual([sent, sent]);

    // A typed prompt has none.
    const typed = r.dispatcher.send(ref(r), "escrito") as string;
    await settle();
    expect(prompt(r, typed).voice).toBe(false);
    expect(sends(r).at(-1)?.voice).toBeUndefined();
  });

  it("a prompt never delivered expires and fails", async () => {
    vi.useFakeTimers();
    const r = await rig({ connect: false });
    const id = r.dispatcher.send(ref(r), "lost") as string;
    await vi.advanceTimersByTimeAsync(ProtocolTimeouts.OUTBOX_TTL_MS + 1);
    await settle();
    expect(prompt(r, id).delivery).toBe("failed");
  });

  it("nothing is sent for a blank text or an engine that is not paired", async () => {
    const r = await rig();
    expect(r.dispatcher.send(ref(r), "  \n")).toBeNull();
    expect(r.dispatcher.send(sessionRef("other-engine", KoeWire.S1), "hola")).toBeNull();
    await settle();
    expect(r.host.calls).toEqual([]);
  });

  it("every session action is its KoeWire call with its params", async () => {
    const r = await rig();
    const d = r.dispatcher;
    expect(await d.cancel(ref(r))).toEqual(DONE);
    expect(await d.answerPermission(ref(r), requestIdOf("toolu_01"), "allow")).toEqual(DONE);
    expect(await d.answerPermission(ref(r), requestIdOf("toolu_02"), "allow_always")).toEqual(DONE);
    expect(await d.answerPermission(ref(r), "request-3", "deny")).toEqual(DONE);
    expect(await d.answerQuestion(ref(r), "request-4", 1, 2)).toEqual(DONE);
    expect(await d.close(ref(r))).toEqual(DONE);
    expect(await d.start(ref(r))).toEqual(DONE);
    expect(await d.clear(ref(r))).toEqual(DONE);
    expect(await d.dismiss(ref(r))).toEqual(DONE);
    expect(await d.delete(ref(r))).toEqual(DONE);

    const calls = r.host.calls;
    expect(calls.map((call) => call.method)).toEqual([
      "session.cancel",
      "permission.answer",
      "permission.answer",
      "permission.answer",
      "question.answer",
      "session.close",
      "session.start",
      "session.clear",
      "session.dismiss",
      "session.delete",
    ]);
    const at = (index: number) => calls[index] as (typeof calls)[number];
    expect(at(0).paramsOf(RpcMethods.SessionCancel).sessionId).toBe(KoeWire.S1);
    expect(at(1).paramsOf(RpcMethods.PermissionAnswer)).toEqual({ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_01"), decision: "allow" });
    expect(at(2).paramsOf(RpcMethods.PermissionAnswer)).toEqual({ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_02"), decision: "allow_always" });
    expect(at(3).paramsOf(RpcMethods.PermissionAnswer)).toEqual({ sessionId: KoeWire.S1, requestId: "request-3", decision: "deny" });
    expect(at(4).paramsOf(RpcMethods.QuestionAnswer)).toEqual({ sessionId: KoeWire.S1, requestId: "request-4", questionIndex: 1, optionIndex: 2 });
    expect(at(5).paramsOf(RpcMethods.SessionClose).sessionId).toBe(KoeWire.S1);
    expect(at(6).paramsOf(RpcMethods.SessionStart).sessionId).toBe(KoeWire.S1);
    expect(at(7).paramsOf(RpcMethods.SessionClear).sessionId).toBe(KoeWire.S1);
    expect(at(8).paramsOf(RpcMethods.SessionDismiss).sessionId).toBe(KoeWire.S1);
    expect(at(9).paramsOf(RpcMethods.SessionDelete).sessionId).toBe(KoeWire.S1);
  });

  it("an option of the work thread's card answers with its kind's decision and its option_id", async () => {
    const options: PermissionOption[] = [
      { optionId: "allow", kind: "allow_once", name: "Permitir una vez" },
      { optionId: "always", kind: "allow_always", name: "Permitir siempre" },
      { optionId: "reject", kind: "reject_once", name: "Rechazar" },
      { optionId: "never", kind: "reject_always" },
    ];
    const r = await rig();
    for (const option of options) expect(await r.dispatcher.answerPermissionOption(ref(r), requestIdOf("toolu_x"), option)).toEqual(DONE);
    expect(r.host.callsOf(RpcMethods.PermissionAnswer).map((call) => call.paramsOf(RpcMethods.PermissionAnswer))).toEqual([
      { sessionId: KoeWire.S1, requestId: requestIdOf("toolu_x"), decision: "allow", optionId: "allow" },
      { sessionId: KoeWire.S1, requestId: requestIdOf("toolu_x"), decision: "allow_always", optionId: "always" },
      { sessionId: KoeWire.S1, requestId: requestIdOf("toolu_x"), decision: "deny", optionId: "reject" },
      { sessionId: KoeWire.S1, requestId: requestIdOf("toolu_x"), decision: "deny", optionId: "never" },
    ]);
    // A kind this app does not know never allows.
    expect(decisionOfOption("allow_sometimes" as PermissionOption["kind"])).toBe("deny");
  });

  it("create returns the new session's ref and holds it at once", async () => {
    const r = await rig();
    const result = await r.dispatcher.create(r.host.engineId, KoeWire.P1, "nueva");
    expect(result).toEqual(ActionResult.done(sessionRef(r.host.engineId, FakeHost.NEW_SESSION)));
    expect(r.host.calls.length).toBe(1);
    const params = r.host.calls[0]?.paramsOf(RpcMethods.SessionCreate);
    expect(params?.projectId).toBe(KoeWire.P1);
    expect(params?.name).toBe("nueva");
    expect(r.store.state.value.sessions.has(FakeHost.NEW_SESSION)).toBe(true);
  });

  it("create sends what else the new session is: kind, agent, folder and permission mode", async () => {
    const r = await rig();
    await r.dispatcher.create(r.host.engineId, KoeWire.P1, { name: "api", kind: "agent", provider: "codex", cwd: "server", permissionMode: "acceptEdits" });
    expect(r.host.calls[0]?.paramsOf(RpcMethods.SessionCreate)).toEqual({
      projectId: KoeWire.P1,
      name: "api",
      kind: "agent",
      provider: "codex",
      cwd: "server",
      permissionMode: "acceptEdits",
    });
  });

  it("createProject returns the new project with the main session the engine made, and holds both at once", async () => {
    const r = await rig();
    const created = { ...KoeWire.project({ id: "p-new", name: "nuevo" }), mainSessionId: "s-main" };
    const main = { ...KoeWire.session({ id: "s-main", projectId: "p-new", name: "nuevo" }), status: "stopped" as const };
    r.host.handlers.set(RpcMethods.ProjectCreate.name, () => resultFields(RpcMethods.ProjectCreate, { project: created, session: main }));
    const result = await r.dispatcher.createProject(r.host.engineId, { name: "nuevo", rootDirectory: "/home/ana/nuevo" });
    expect(result).toEqual(ActionResult.done({ project: created, mainSession: { engineId: r.host.engineId, sessionId: "s-main" } }));
    expect(r.host.calls[0]?.paramsOf(RpcMethods.ProjectCreate)).toEqual({ name: "nuevo", rootDirectory: "/home/ana/nuevo" });
    expect(r.store.state.value.projects.get("p-new")?.mainSessionId).toBe("s-main");
    expect(r.store.state.value.sessions.get("s-main")?.status).toBe("stopped");

    // The session it asks for as the main one goes in the same call.
    await r.dispatcher.createProject(r.host.engineId, { name: "nuevo", rootDirectory: "/home/ana/nuevo", mainSession: { name: "api", agent: "codex", start: true } });
    expect(r.host.calls[1]?.paramsOf(RpcMethods.ProjectCreate)).toEqual({
      name: "nuevo",
      rootDirectory: "/home/ana/nuevo",
      mainSession: { name: "api", agent: "codex", start: true },
    });
  });

  it("chat history opens the newest page and pages back while there is more", async () => {
    const r = await rig();
    r.host.history = (_, before) => {
      if (before === undefined) return page([KoeWire.userItem("m3", 3, "c")], { hasMore: true, cursor: "b1" });
      if (before === "b1") return page([KoeWire.userItem("m2", 2, "b")], { hasMore: false, cursor: "b2" });
      throw new Error(`no page before ${before}`);
    };
    expect(await r.dispatcher.openChat(ref(r))).toEqual(DONE);
    expect(chat(r).loaded).toBe(true);
    expect(await r.dispatcher.loadOlder(ref(r))).toEqual(DONE);
    expect(chat(r).entries.map((entry) => entry.id)).toEqual(["m2", "m3"]);
    // Nothing further back: no call.
    expect(await r.dispatcher.loadOlder(ref(r))).toEqual(DONE);

    const pages = r.host.callsOf(RpcMethods.ChatHistory).map((call) => call.paramsOf(RpcMethods.ChatHistory));
    expect(pages.length).toBe(2);
    expect(pages[0]?.sessionId).toBe(KoeWire.S1);
    expect(pages[0]?.before).toBeUndefined();
    expect(pages[1]?.before).toBe("b1");
  });

  it("chat watch asks each engine for its visible sessions once and remembers it", async () => {
    const r = await rig();
    const other = sessionRef("engine-2", KoeWire.S2);
    await r.dispatcher.watch([ref(r), other]);
    await r.dispatcher.watch([ref(r), other]);
    const watches = r.host.callsOf(RpcMethods.ChatWatch).map((call) => call.paramsOf(RpcMethods.ChatWatch));
    expect(watches).toEqual([{ sessionIds: [KoeWire.S1] }]);
    expect(r.link.continuity.chatWatch).toEqual(watches[0]);
  });

  it("a session kept watched stays live whatever is on screen", async () => {
    const r = await rig();
    const voice = sessionRef(r.host.engineId, KoeWire.S2);
    await r.dispatcher.keepWatched([voice]);
    await r.dispatcher.watch([ref(r)]);
    // Off screen (another screen shown): the voice session is still watched.
    await r.dispatcher.watch([]);
    await r.dispatcher.keepWatched([]);
    const watched = r.host.callsOf(RpcMethods.ChatWatch).map((call) => call.paramsOf(RpcMethods.ChatWatch).sessionIds);
    expect(watched).toEqual([[KoeWire.S2], [KoeWire.S1, KoeWire.S2].sort(), [KoeWire.S2], []]);
  });

  // Android's rule: a chat that is not known whole is filled when watched again.
  const missedReply = (r: StoreRig): void => {
    r.host.history = (_sessionId, _before, after) => {
      if (after === undefined) return page([KoeWire.userItem("m1", 1, "¿Qué tal?")]);
      if (after === "m1") return page([KoeWire.assistantItem("m2", 2, "Todo bien.")]);
      return page([]);
    };
  };
  const ids = (r: StoreRig): string[] => chat(r).entries.map((entry) => entry.id);
  const histories = (r: StoreRig) => r.host.callsOf(RpcMethods.ChatHistory).map((call) => call.paramsOf(RpcMethods.ChatHistory).after);

  it("a chat loaded and left unwatched gets what it missed once watched again", async () => {
    const r = await rig();
    missedReply(r);
    await r.dispatcher.watch([ref(r)]);
    expect(await r.dispatcher.openChat(ref(r))).toEqual(DONE);
    // The user goes to another session: the chat is not watched, and the reply's chat.upsert goes elsewhere.
    await r.dispatcher.watch([sessionRef(r.host.engineId, KoeWire.S2)]);
    await settle();
    expect(ids(r)).toEqual(["m1"]);
    // Back on the chat: watched again, and it asks for what came after its newest item.
    await r.dispatcher.watch([ref(r)]);
    await settle();
    expect(ids(r)).toEqual(["m1", "m2"]);
    expect(histories(r)).toEqual([undefined, "m1"]);
    // A chat that stays watched is not asked for again.
    await r.dispatcher.watch([ref(r), sessionRef(r.host.engineId, KoeWire.S2)]);
    await settle();
    expect(histories(r).length).toBe(2);
  });

  it("a chat watched again while offline gets what it missed when the next session opens", async () => {
    const r = await rig();
    missedReply(r);
    await r.dispatcher.watch([ref(r)]);
    expect(await r.dispatcher.openChat(ref(r))).toEqual(DONE);
    await r.dispatcher.watch([sessionRef(r.host.engineId, KoeWire.S2)]);
    r.link.drop();
    await settle();
    // Back on the chat with no connection: remembered for the next session, which catches it up.
    await r.dispatcher.watch([ref(r)]);
    r.link.connect();
    await settle();
    expect(ids(r)).toEqual(["m1", "m2"]);
  });

  it("a catch-up that failed is tried again with the next watch", async () => {
    const r = await rig();
    missedReply(r);
    const list = [sessionRef(r.host.engineId, KoeWire.S2)];
    await r.dispatcher.watch([ref(r)]);
    expect(await r.dispatcher.openChat(ref(r))).toEqual(DONE);
    await r.dispatcher.watch(list);
    r.host.failing.set(RpcMethods.ChatHistory.name, "unavailable");
    await r.dispatcher.watch([ref(r)]);
    await settle();
    expect(ids(r)).toEqual(["m1"]);
    // The history answers again: the chat is still known to miss something, and the next watch fills it.
    r.host.failing.delete(RpcMethods.ChatHistory.name);
    await r.dispatcher.watch(list);
    await r.dispatcher.watch([ref(r)]);
    await settle();
    expect(ids(r)).toEqual(["m1", "m2"]);
  });

  it("a chat watch that failed is asked again, and then what it missed is asked for", async () => {
    const r = await rig();
    expect(await r.dispatcher.openChat(ref(r))).toEqual(DONE);
    r.host.failing.set(RpcMethods.ChatWatch.name, "unavailable");
    await r.dispatcher.watch([ref(r)]);
    r.host.failing.delete(RpcMethods.ChatWatch.name);
    await r.dispatcher.watch([ref(r)]);
    await settle();
    expect(r.host.callsOf(RpcMethods.ChatWatch).length).toBe(2);
    // Loaded before it was watched: what came in between.
    expect(r.host.callsOf(RpcMethods.ChatHistory).length).toBe(2);
  });

  it("chat watch while disconnected is kept for the next session", async () => {
    const r = await rig({ connect: false });
    await r.dispatcher.watch([ref(r)]);
    expect(r.host.calls).toEqual([]);
    expect(r.link.continuity.chatWatch).toEqual({ sessionIds: [KoeWire.S1] });
  });

  it("an unknown_method is an ordinary failure: the action is still offered and sent again", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.SessionDismiss.name, "unknown_method");
    expect(await r.dispatcher.dismiss(ref(r))).toMatchObject({ kind: "failed", error: { kind: "remote", code: "unknown_method" } });
    expect(r.store.state.value.offers(HostAction.Dismiss)).toBe(true);
    expect((await r.dispatcher.dismiss(ref(r))).kind).toBe("failed");
    expect(r.host.callsOf(RpcMethods.SessionDismiss).length).toBe(2);
  });

  it("actions on an engine that is not connected send nothing", async () => {
    const r = await rig({ connect: false });
    expect(await r.dispatcher.cancel(ref(r))).toEqual(ActionResult.notConnected);
    expect(await r.dispatcher.cancel(sessionRef("unpaired", KoeWire.S1))).toEqual(ActionResult.notConnected);
    expect(r.host.calls).toEqual([]);
  });

  it("a host's error comes back as failed", async () => {
    const r = await rig();
    r.host.failing.set(RpcMethods.SessionClose.name, "conflict");
    const result = await r.dispatcher.close(ref(r));
    expect(result.kind).toBe("failed");
    if (result.kind !== "failed") return;
    expect(result.error.kind).toBe("remote");
    expect(result.error.code).toBe("conflict");
    expect(r.store.state.value.offers(HostAction.Close)).toBe(true);
  });

  it("request calls any method of a screen by engine or by session ref, and what may not be called is not sent", async () => {
    const calls: [string, string][] = [];
    const host = new FakeHost("engine-1");
    host.sessions = [KoeWire.session()];
    host.seq = 10;
    const r = await storeRig(host, {
      dispatcher: (client) =>
        new ClientDispatcher(client, {
          canCall: (engineId, method) => {
            calls.push([engineId, method]);
            return method !== RpcMethods.SessionDelete.name;
          },
        }),
    });
    const listed = await r.dispatcher.request(r.host.engineId, RpcMethods.SessionList, {});
    expect(listed.kind === "done" && listed.value.sessions.map((session) => session.id)).toEqual([KoeWire.S1]);
    const byRef = await r.dispatcher.request(ref(r), RpcMethods.SessionCancel, { sessionId: KoeWire.S1 });
    expect(byRef.kind).toBe("done");
    // The app may not call it on this engine (`canCall`): unavailable, and nothing sent.
    expect(await r.dispatcher.request(ref(r), RpcMethods.SessionDelete, { sessionId: KoeWire.S1 })).toEqual(ActionResult.unavailable);
    expect(r.host.calls.map((call) => call.method)).toEqual(["session.list", "session.cancel"]);
    expect(calls).toEqual([
      ["engine-1", "session.list"],
      ["engine-1", "session.cancel"],
      ["engine-1", "session.delete"],
    ]);
    expect(await r.dispatcher.request("unpaired", RpcMethods.SessionList, {})).toEqual(ActionResult.notConnected);
  });
});

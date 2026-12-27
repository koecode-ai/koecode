/* Android's `state/EngineStoreTest.kt`: `EngineStore` over a fake `ProtocolSession`. */
import type { SessionEvent } from "@koe/koewire-client";
import { FakeHost, FakeLink, FakeSession, Gate, KoeWire, clientOf, page, settle } from "@koe/testing";
import { RpcMethods, type Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ClientDispatcher, EngineStore } from "../src/index";

function setUp(): { host: FakeHost; link: FakeLink; store: EngineStore } {
  const host = new FakeHost("engine-1");
  host.sessions = [KoeWire.session()];
  host.projects = [KoeWire.project()];
  host.seq = 10;
  const link = new FakeLink(host);
  return { host, link, store: new EngineStore(link) };
}

const methods = (host: FakeHost): string[] => host.calls.map((call) => call.method);
const s1 = (store: EngineStore): Session => store.state.value.sessions.get(KoeWire.S1) as Session;

describe("EngineStoreTest", () => {
  it("the first session loads both lists and then reduces its events", async () => {
    const { host, link, store } = setUp();
    await settle();
    expect(store.state.value.sessionsLoaded).toBe(false);
    expect(host.calls).toEqual([]);

    const session = link.connect();
    await settle();
    expect(methods(host)).toEqual(["session.list", "project.list"]);
    expect([...store.state.value.sessions.keys()]).toEqual([KoeWire.S1]);
    expect([...store.state.value.projects.keys()]).toEqual([KoeWire.P1]);
    expect(store.state.value.sessionsSeq).toBe(10);

    session.emit(KoeWire.patch(2, { activity: "working" }, { seq: 11 }));
    await settle();
    expect(s1(store).activity).toBe("working");
    expect(host.calls.length).toBe(2);
  });

  it("a session that came and went while another was served still gets its events applied", async () => {
    // The engine's position counts every event received, so none may be left unapplied,
    // also with two reconnections while the store drains a session.
    const { link, store } = setUp();
    const first = link.connect();
    await settle();
    const second = link.connect();
    second.emit(KoeWire.patch(2, { name: "from the second" }, { seq: 11 }));
    second.close();
    link.session.set(null);
    await settle();
    expect(s1(store).name, "the first session is still being served").toBe("koecode");

    first.close();
    await settle();
    expect(s1(store).name).toBe("from the second");
  });

  it("events wait while a list is in flight and the old ones are ignored after it", async () => {
    const { host, link, store } = setUp();
    const gate = new Gate();
    host.gates.set(RpcMethods.SessionList.name, gate);
    const session = link.connect();
    await settle();
    // Already in the list (seq 10) and newer (seq 11), both while session.list is in flight.
    session.emit(KoeWire.patch(2, { name: "old" }, { seq: 9 }));
    session.emit(KoeWire.patch(2, { name: "new" }, { seq: 11 }));
    await settle();
    expect(store.state.value.sessionsLoaded).toBe(false);

    gate.open();
    await settle();
    expect(s1(store).name).toBe("new");
    expect(s1(store).rev).toBe(2);
  });

  it("a skipped rev loads session list again", async () => {
    const { host, link, store } = setUp();
    const session = link.connect();
    await settle();
    host.sessions = [KoeWire.session({ rev: 5, name: "reloaded" })];
    host.seq = 20;

    session.emit(KoeWire.patch(4, { name: "skipped" }, { seq: 12 }));
    await settle();
    expect(host.callsOf(RpcMethods.SessionList).length).toBe(2);
    expect(host.callsOf(RpcMethods.ProjectList).length).toBe(1);
    const state = store.state.value;
    expect(state.needsSessionList).toBe(false);
    expect(s1(store).name).toBe("reloaded");
    expect(state.sessionsSeq).toBe(20);
  });

  it("a gap loads both lists and fills the loaded chats after their cursor", async () => {
    const { host, link, store } = setUp();
    host.history = (_, before, after) => {
      if (before === undefined && after === undefined) return page([KoeWire.userItem("m1", 1, "hola")], { cursor: "c1" });
      if (after === "c1") return page([KoeWire.assistantItem("a1", 2, "missed")], { hasMore: true, cursor: "c2" });
      if (after === "c2") return page([KoeWire.assistantItem("a2", 3, "missed too")], { cursor: "c3" });
      return page([]);
    };
    const session = link.connect();
    await settle();
    const dispatcher = new ClientDispatcher(clientOf(store));
    await dispatcher.openChat(store.state.value.ref(KoeWire.S1));
    expect(store.state.value.chat(KoeWire.S1).entries.map((entry) => entry.id)).toEqual(["m1"]);
    host.calls.length = 0;

    session.resynced(true);
    await settle();
    expect(methods(host)).toEqual(["session.list", "project.list", "chat.history", "chat.history"]);
    const afters = host.callsOf(RpcMethods.ChatHistory).map((call) => call.paramsOf(RpcMethods.ChatHistory).after);
    expect(afters).toEqual(["c1", "c2"]);
    const chat = store.state.value.chat(KoeWire.S1);
    expect(chat.entries.map((entry) => entry.id)).toEqual(["m1", "a1", "a2"]);
    expect(chat.forwardCursor).toBe("c3");
  });

  // Not in Android. After a restart the engine reads a cursor of the
  // run before as a first load, and its chat of earlier runs comes from the agent's record with other ids.
  it("a gap after the engine restarted replaces the loaded chats with the page it gives, keeping the local prompts", async () => {
    const { host, link, store } = setUp();
    link.continuity.resetSeq(10, "boot-1");
    host.history = (_, before, after) => {
      if (before === undefined && after === undefined) return page([KoeWire.userItem("m1", 3, "hola"), KoeWire.assistantItem("a1", 4, "hola, ¿qué tal?")], { cursor: "boot-1.p0.4" });
      if (after === "boot-1.p0.4") {
        // The newest page of the new run: the same turn under the ids of the agent's record, and a new one.
        return page([KoeWire.userItem("t1", 0, "hola"), KoeWire.assistantItem("t2", 0, "hola, ¿qué tal?"), KoeWire.userItem("m2", 3, "otra")], {
          hasMore: true,
          cursor: "boot-2.p7.3",
        });
      }
      return page([]);
    };
    const first = link.connect();
    await settle();
    const dispatcher = new ClientDispatcher(clientOf(store));
    await dispatcher.openChat(store.state.value.ref(KoeWire.S1));
    store.update((state) =>
      state.withLocalPrompt({ kind: "user", id: "local", sessionId: KoeWire.S1, rev: 0, ts: Date.now(), text: "en camino", voice: false, delivery: "sending", deviceName: undefined }),
    );
    host.calls.length = 0;

    // The engine restarted: the next session is in another run, and resyncs with a gap.
    first.close();
    link.continuity.resetSeq(2, "boot-2");
    link.connect().resynced(true);
    await settle();

    expect(methods(host)).toEqual(["session.list", "project.list", "session.list", "project.list", "chat.history"]);
    expect(host.callsOf(RpcMethods.ChatHistory).map((call) => call.paramsOf(RpcMethods.ChatHistory).after)).toEqual(["boot-1.p0.4"]);
    const chat = store.state.value.chat(KoeWire.S1);
    expect(chat.entries.map((entry) => entry.id)).toEqual(["t1", "t2", "m2", "local"]);
    expect(chat).toMatchObject({ loaded: true, hasMoreBefore: true, backCursor: "boot-2.p7.3", forwardCursor: "boot-2.p7.3" });
  });

  it("a chat chosen while the session after a restart opens is watched on it", async () => {
    const { host, link, store } = setUp();
    link.continuity.resetSeq(10, "boot-1");
    const first = link.connect();
    await settle();
    await store.watchChats({ sessionIds: [KoeWire.S1] });
    first.close();
    link.session.set(null);
    host.calls.length = 0;

    link.continuity.resetSeq(2, "boot-2");
    // The hello went out with the chat before; the user changes before the store takes the session.
    const opening = new FakeSession(host, link.continuity);
    await store.watchChats({ sessionIds: [KoeWire.S2] });
    link.open(opening);
    opening.resynced(true);
    await settle();

    expect(host.callsOf(RpcMethods.ChatWatch).map((call) => call.paramsOf(RpcMethods.ChatWatch).sessionIds)).toEqual([[KoeWire.S2]]);
    expect(store.watchUnsent).toBe(false);
  });

  it("a reset during catch-up replaces earlier pages and keeps unsent prompts", async () => {
    const { host, link, store } = setUp();
    host.history = (_, before, after) => {
      if (before === undefined && after === undefined) return page([KoeWire.userItem("old", 1, "old")], { cursor: "c1" });
      if (after === "c1") return page([KoeWire.assistantItem("partial", 2, "partial")], { hasMore: true, cursor: "c2" });
      return { ...page([KoeWire.assistantItem("new", 3, "new")], { hasMore: true, cursor: "fresh" }), reset: true };
    };
    const session = link.connect();
    await settle();
    await new ClientDispatcher(clientOf(store)).openChat(store.state.value.ref(KoeWire.S1));
    store.update((state) =>
      state.withLocalPrompt({ kind: "user", id: "local", sessionId: KoeWire.S1, rev: 0, ts: Date.now(), text: "pending", voice: false, delivery: "sending", deviceName: undefined }),
    );
    session.resynced(true);
    await settle();
    expect(host.callsOf(RpcMethods.ChatHistory)).toHaveLength(3);
    const chat = store.state.value.chat(KoeWire.S1);
    expect(chat.entries.map((entry) => entry.id)).toEqual(["new", "local"]);
    expect(chat).toMatchObject({ hasMoreBefore: true, backCursor: "fresh", forwardCursor: "fresh" });
  });

  it("a gap in the same engine run still merges what it missed into the loaded chats", async () => {
    const { host, link, store } = setUp();
    link.continuity.resetSeq(10, "boot-1");
    host.history = (_, before, after) => {
      if (before === undefined && after === undefined) return page([KoeWire.userItem("m1", 1, "hola")], { cursor: "c1" });
      if (after === "c1") return page([KoeWire.assistantItem("a1", 2, "missed")], { cursor: "c2" });
      return page([]);
    };
    const first = link.connect();
    await settle();
    await new ClientDispatcher(clientOf(store)).openChat(store.state.value.ref(KoeWire.S1));

    first.close();
    link.connect().resynced(true);
    await settle();
    expect(store.state.value.chat(KoeWire.S1).entries.map((entry) => entry.id)).toEqual(["m1", "a1"]);
  });

  it("events and resyncs come out of events once applied, for what is not state", async () => {
    const { link, store } = setUp();
    const seen: SessionEvent[] = [];
    const activityWhenSeen: unknown[] = [];
    store.events.subscribe((event) => {
      seen.push(event);
      activityWhenSeen.push(s1(store).activity);
    });
    const session = link.connect();
    await settle();

    const changed = KoeWire.event({ type: "git.changed", sessionId: KoeWire.S1, repoRoot: "/repo" }, 11);
    session.emit(KoeWire.patch(2, { activity: "working" }, { seq: 12 }));
    await settle();
    expect(s1(store).activity, "applied before it comes out").toBe("working");
    expect(activityWhenSeen).toEqual(["working"]);
    session.emit(changed);
    session.resynced(true);
    await settle();
    expect(seen.flatMap((event) => (event.kind === "event" ? [event.seq] : []))).toEqual([12, 11]);
    expect(seen[1]).toMatchObject({ kind: "event", frame: changed });
    expect(seen.at(-1)).toMatchObject({ kind: "resynced", gap: true });
  });

  it("a resync without gap loads nothing", async () => {
    const { host, link } = setUp();
    const session = link.connect();
    await settle();
    session.resynced(false);
    await settle();
    expect(host.calls.length).toBe(2);
  });

  it("a reload asked by the user loads both lists", async () => {
    const { host, link, store } = setUp();
    link.connect();
    await settle();
    store.reload();
    await settle();
    expect(host.callsOf(RpcMethods.SessionList).length).toBe(2);
    expect(host.callsOf(RpcMethods.ProjectList).length).toBe(2);
  });

  it("a failed list is asked again with the next event", async () => {
    const { host, link, store } = setUp();
    host.failing.set(RpcMethods.SessionList.name, "not_found");
    const session = link.connect();
    await settle();
    expect(store.state.value.sessionsLoaded).toBe(false);

    host.failing.clear();
    session.emit(KoeWire.chat(KoeWire.userItem("m1", 1, "hola", { delivery: "received" })));
    await settle();
    expect(store.state.value.sessionsLoaded).toBe(true);
    expect(host.callsOf(RpcMethods.SessionList).length).toBe(2);
  });

  it("the events still queued when a session drops are applied, not lost", async () => {
    // The session's continuity counted them on receipt: the next session resyncs after them.
    const { host, link, store } = setUp();
    const gate = new Gate();
    host.gates.set(RpcMethods.SessionList.name, gate);
    const session = link.connect();
    await settle();
    session.emit(KoeWire.patch(2, { name: "queued" }, { seq: 11 }));
    await settle();
    link.drop();
    await settle();
    gate.open();
    await settle();
    expect(s1(store).name).toBe("queued");
  });

  it("a host that drops keeps its sessions and reloads when it comes back", async () => {
    const { host, link, store } = setUp();
    link.connect();
    await settle();
    expect(store.status.value).toBe("connected");
    expect(store.state.value.sessionsCurrent).toBe(true);

    link.drop();
    await settle();
    expect(store.status.value).toBe("unreachable");
    expect([...store.state.value.sessions.keys()]).toEqual([KoeWire.S1]);
    expect(store.state.value.sessionsCurrent).toBe(false);

    link.state.set({ kind: "connecting" });
    await settle();
    expect(store.status.value).toBe("reconnecting");

    host.sessions = [KoeWire.session(), KoeWire.session({ id: KoeWire.S2, name: "second" })];
    host.seq = 30;
    link.connect();
    await settle();
    expect(store.status.value).toBe("connected");
    expect([...store.state.value.sessions.keys()]).toEqual([KoeWire.S1, KoeWire.S2]);
  });

  it("the first connection reads as connecting, not reconnecting", async () => {
    const { store } = setUp();
    await settle();
    expect(store.status.value).toBe("connecting");
  });

  it("a host that refuses the project list still loads its sessions, and is asked again with the next event", async () => {
    const { host, link, store } = setUp();
    host.failing.set(RpcMethods.ProjectList.name, "unknown_method");
    const session = link.connect();
    await settle();
    expect(store.state.value.sessionsLoaded).toBe(true);
    expect(store.state.value.projectsSeq).toBeNull();
    expect(host.callsOf(RpcMethods.ProjectList).length).toBe(1);

    host.failing.clear();
    session.emit(KoeWire.chat(KoeWire.item("x", 1, 1, "assistant", { assistant: { text: "hi" } })));
    await settle();
    expect(host.callsOf(RpcMethods.ProjectList).length).toBe(2);
    expect(store.state.value.projectsSeq).not.toBeNull();
  });

  // Desktop only: what runs between two events, with the session served then (a terminal's subscription).
  it("exclusive runs between two events with the session served, and served follows the sessions", async () => {
    const { link, store } = setUp();
    expect(store.served).toBeNull();
    const session = link.connect();
    await settle();
    expect(store.served).toBe(session);

    const gate = new Gate();
    const seen: string[] = [];
    const stop = store.events.subscribe((event) => seen.push(event.kind));
    const done = store.exclusive(async (on) => {
      expect(on).toBe(session);
      await gate.opened;
      seen.push("exclusive");
    });
    session.stream(KoeWire.patch(2, { activity: "working" }, { seq: 11 }));
    await settle();
    expect(seen, "the event waits for it").toEqual([]);
    gate.open();
    await done;
    await settle();
    expect(seen).toEqual(["exclusive", "stream"]);
    stop();

    link.drop();
    await settle();
    expect(store.served).toBeNull();
    expect(await store.exclusive(async (on) => on)).toBeNull();
  });
});

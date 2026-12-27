import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { FakeHost, FakeRpcError, Gate, KoeWire, paramsFields, readParams, resultFields } from "../src/index";

const M = RpcMethods;

describe("FakeHost of the state tests", () => {
  it("answers the held lists by key, an empty one otherwise", async () => {
    const host = new FakeHost("A");
    const tasks = { tasks: [{ id: "t1", title: "one", status: "pending", priority: "none", createdAt: 0 } as const], areas: ["app"] };
    host.tasks = new Map([[KoeWire.P1, tasks]]);
    const read = async <R>(method: { name: string; result: { fromValue(v: never): R } }, params: ReadonlyMap<string, never>) =>
      method.result.fromValue({ kind: "obj", value: await host.answer(method.name, params) } as never);

    expect(await read(M.TaskList, paramsFields(M.TaskList, { scope: "project", scopeId: KoeWire.P1 }) as never)).toEqual(tasks);
    expect(await read(M.TaskList, paramsFields(M.TaskList, { scope: "project", scopeId: "other" }) as never)).toEqual({ tasks: [], areas: [] });
    expect(await read(M.PlanList, paramsFields(M.PlanList, { projectId: KoeWire.P1 }) as never)).toEqual({ plans: [] });
    expect(await read(M.KnowledgeList, paramsFields(M.KnowledgeList, { scope: "global" }) as never)).toEqual({ entries: [] });
    expect(await read(M.ProcessList, paramsFields(M.ProcessList, { projectId: KoeWire.P1 }) as never)).toEqual({ processes: [] });
  });

  it("answers session.send with the message id, session.create with a new session, a terminal's buffer", async () => {
    const host = new FakeHost("A");
    host.terminalBuffers = new Map([[KoeWire.S1, new Uint8Array([1, 2])]]);

    const sent = await host.answer("session.send", paramsFields(M.SessionSend, { sessionId: KoeWire.S1, messageId: "m-1", text: "go" }));
    const created = await host.answer("session.create", paramsFields(M.SessionCreate, { projectId: KoeWire.P1 }));
    const terminal = await host.answer("terminal.subscribe", paramsFields(M.TerminalSubscribe, { sessionId: KoeWire.S1, slot: "agent", cols: 100 }));

    expect(M.SessionSend.result.fromValue({ kind: "obj", value: sent })).toEqual({ itemId: "m-1" });
    expect(M.SessionCreate.result.fromValue({ kind: "obj", value: created }).session).toMatchObject({ id: FakeHost.NEW_SESSION, name: "new", projectId: KoeWire.P1 });
    expect(host.sessions.map((s) => s.id)).toEqual([FakeHost.NEW_SESSION]);
    expect(M.TerminalSubscribe.result.fromValue({ kind: "obj", value: terminal })).toEqual({ buffer: new Uint8Array([1, 2]), cols: 100, rows: 24 });
    expect(await host.answer("anything.else", undefined)).toEqual(new Map());
  });

  it("fails the methods set to fail", async () => {
    const host = new FakeHost("A");
    host.failing.set("session.list", "unavailable");

    const failing = await host.answer("session.list", undefined).catch((e: unknown) => e);

    expect(failing).toBeInstanceOf(FakeRpcError);
    expect(failing).toMatchObject({ code: "unavailable", message: "failing session.list" });
    expect(host.calls).toHaveLength(1); // recorded all the same
  });

  it("holds a call at its gate until the test opens it", async () => {
    const host = new FakeHost("A");
    const gate = new Gate();
    host.gates.set("session.list", gate);
    let answered = false;

    const pending = host.answer("session.list", undefined).then(() => (answered = true));
    await Promise.resolve();
    await Promise.resolve();
    expect(answered).toBe(false);
    expect(host.callsOf("session.list")).toHaveLength(1); // the call is in flight
    gate.open();
    await pending;

    expect(answered).toBe(true);
  });

  it("answers a method of another package with the handler a test gives", async () => {
    const host = new FakeHost("A");
    host.handlers.set("git.status", (params) => {
      const { sessionId } = readParams(M.GitStatus, params);
      return resultFields(M.EnginePing, { ts: sessionId === KoeWire.S1 ? 1 : 0 });
    });

    const fields = await host.answer("git.status", paramsFields(M.GitStatus, { sessionId: KoeWire.S1 }));

    expect(M.EnginePing.result.fromValue({ kind: "obj", value: fields })).toEqual({ ts: 1 });
  });
});

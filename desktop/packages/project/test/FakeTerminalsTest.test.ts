/*
 * The fake engine's `terminal.*` (Android's `FakeTerminal`/`FakeTerminals` as the model), over the fake engine
 * that speaks KoeWire: what a subscriber gets, where a terminal is open and who drives it, as the engine decides them, `terminal.in` and the
 * errors.
 */
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { TestClient } from "../../testing/test/support";
import { FakeTerminal, FakeTerminals, OtherDevice, terminalDomain } from "../src/testing/index";

const S1 = "5a0e7c1d-0b9e-4f1a-9c2d-3e4f5a6b7c8d";
const P1 = "9f1e2d3c-4b5a-4c6d-8e7f-0a1b2c3d4e5f";
const M = RpcMethods;
const decoder = new TextDecoder();
let sockets = 0;

async function setUp(): Promise<{ engine: FakeEngine; terminals: FakeTerminals; client: (name: string) => Promise<TestClient> }> {
  const pipe = new FramePipe();
  const terminals = new FakeTerminals();
  const engine = new FakeEngine({ domains: [terminalDomain(terminals)] });
  const socket = { kind: "unix", path: `/tmp/koe-terminals-${++sockets}.sock` } as const;
  pipe.listen(socket, engine);
  return {
    engine,
    terminals,
    async client(name) {
      const client = new TestClient(pipe, name);
      await client.open(socket);
      await client.hello();
      return client;
    },
  };
}

const outputOf = (client: TestClient): string =>
  client.frames
    .map((f) => f.message)
    .flatMap((m) => (m.type === "terminal.out" ? [decoder.decode(m.data)] : []))
    .join("");

describe("FakeTerminalsTest", () => {
  it("a subscriber gets the screen so far in the answer, then the driver, then the live output", async () => {
    const { terminals, client } = await setUp();
    const shell = terminals.open(S1, "shell", "$ ");
    const app = await client("app");
    const answer = await app.ok(M.TerminalSubscribe, { sessionId: S1, slot: "shell", cols: 100, rows: 30, drive: true });
    expect(decoder.decode(answer.buffer)).toBe("$ ");
    expect([answer.cols, answer.rows, answer.driverClientId]).toEqual([100, 30, shell.driverClientId]);
    expect(await app.next("terminal.driver")).toMatchObject({ sessionId: S1, slot: "shell", cols: 100, rows: 30 });

    shell.write("hola");
    await app.until(() => outputOf(app) === "hola");
  });

  it("drives who asks, keeps a resize of who does not drive, and typing takes the size back", async () => {
    const { terminals, client } = await setUp();
    const shell = terminals.open(S1, "shell");
    const app = await client("app");
    const phone = await client("phone");
    await app.ok(M.TerminalSubscribe, { sessionId: S1, slot: "shell", cols: 100, rows: 30, drive: true });
    const appId = shell.driverClientId;
    await phone.ok(M.TerminalSubscribe, { sessionId: S1, slot: "shell", cols: 40, rows: 60, drive: true });
    expect(shell.driverClientId).not.toBe(appId);
    expect(shell.snapshot()).toMatchObject({ cols: 40, rows: 60 });

    // The app does not drive: its resize is kept, the PTY stays at the phone's size.
    await app.ok(M.TerminalResize, { sessionId: S1, slot: "shell", cols: 120, rows: 40 });
    expect(shell.snapshot()).toMatchObject({ cols: 40, rows: 60 });

    await app.send({ type: "terminal.in", sessionId: S1, slot: "shell", data: new TextEncoder().encode("ls\r\u0003") });
    await app.until(() => shell.driverClientId === appId);
    expect(shell.snapshot()).toMatchObject({ cols: 120, rows: 40, typed: "ls\r\u0003" });
    await app.until(() => outputOf(app) === "ls\r\n^C");
  });

  it("another device with no wire drives; when it leaves, nobody drives", async () => {
    const { terminals, client } = await setUp();
    const shell = terminals.open(S1, "agent");
    const app = await client("app");
    await app.ok(M.TerminalSubscribe, { sessionId: S1, slot: "agent", cols: 100, rows: 30, drive: true });
    const iphone = new OtherDevice();
    shell.subscribeNow(iphone, 60, 20, true);
    await app.until(() => app.frames.some((f) => f.message.type === "terminal.driver" && f.message.driverClientId === iphone.clientId));
    shell.unsubscribe(iphone);
    await app.until(() => {
      const last = app.frames.map((f) => f.message).filter((m) => m.type === "terminal.driver").at(-1);
      return last?.type === "terminal.driver" && last.driverClientId === undefined;
    });
    expect(shell.driverClientId).toBeUndefined();
  });

  it("an ended terminal closes its subscribers, and a late one gets the last screen and terminal.closed", async () => {
    const { terminals, client } = await setUp();
    const agent = terminals.open(S1, "agent", "adiós");
    const app = await client("app");
    await app.ok(M.TerminalSubscribe, { sessionId: S1, slot: "agent", cols: 80, rows: 24, drive: true });
    agent.end();
    expect(await app.next("terminal.closed")).toMatchObject({ sessionId: S1, slot: "agent", reason: "exited" });
    expect(agent.subscribers()).toEqual([]);

    const late = await client("late");
    const answer = await late.ok(M.TerminalSubscribe, { sessionId: S1, slot: "agent", cols: 80, rows: 24, drive: true });
    expect(decoder.decode(answer.buffer)).toBe("adiós");
    expect(await late.next("terminal.closed")).toMatchObject({ reason: "exited" });
  });

  it("a shell starts when subscribed and none runs; terminal.close ends it for the others, and the next subscription starts a new one", async () => {
    const { terminals, client } = await setUp();
    const app = await client("app");
    const iphone = await client("iphone");
    await app.ok(M.TerminalSubscribe, { sessionId: S1, slot: "shell", cols: 80, rows: 24, drive: true });
    const first = terminals.terminal(S1, "shell")!;
    first.write("primera$ ");
    await iphone.ok(M.TerminalSubscribe, { sessionId: S1, slot: "shell", cols: 40, rows: 20 });

    await app.ok(M.TerminalClose, { sessionId: S1, slot: "shell" });
    expect(await iphone.next("terminal.closed")).toMatchObject({ sessionId: S1, slot: "shell", reason: "exited" });
    expect(first.ended).toBe(true);
    expect(app.frames.some((f) => f.message.type === "terminal.closed")).toBe(false);

    const answer = await app.ok(M.TerminalSubscribe, { sessionId: S1, slot: "shell", cols: 80, rows: 24, drive: true });
    expect(decoder.decode(answer.buffer)).toBe("");
    const second = terminals.terminal(S1, "shell")!;
    expect(second).not.toBe(first);
    // Only the app follows the new shell, and drives it: the iPhone's subscription went with the old one.
    expect(second.subscribers()).toHaveLength(1);
    expect(second.driverClientId).toBe(second.subscribers()[0]);
    expect(first.subscribers()).toEqual([]);
  });

  it("a terminal nobody serves is not_found, driving one is not subscribed to is conflict, and a slot can be served by a finder", async () => {
    const { terminals, client } = await setUp();
    terminals.open(S1, "shell");
    const app = await client("app");
    expect(await app.call(M.TerminalSubscribe, { sessionId: S1, slot: "agent", cols: 80, rows: 24 })).toMatchObject({ kind: "error", error: { code: "not_found" } });
    expect(await app.call(M.TerminalDrive, { sessionId: S1, slot: "shell", cols: 80, rows: 24 })).toMatchObject({ kind: "error", error: { code: "conflict" } });

    const process = new FakeTerminal(P1, "process");
    terminals.serve("process", (_viewer, id) => {
      if (id !== P1) throw new FakeRpcError("not_found", `no process ${id}`);
      return process;
    });
    expect(await app.call(M.TerminalSubscribe, { sessionId: S1, slot: "process", cols: 80, rows: 24 })).toMatchObject({ kind: "error", error: { code: "not_found" } });
    const answer = await app.ok(M.TerminalSubscribe, { sessionId: P1, slot: "process", cols: 80, rows: 24, drive: true });
    expect(answer.cols).toBe(80);
    expect(process.subscribers()).toHaveLength(1);
  });
});

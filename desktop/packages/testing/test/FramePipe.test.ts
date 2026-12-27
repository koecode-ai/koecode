import { TransportDialer, type CloseReason, TransportError, type TransportEvent } from "@koe/koewire-client";
import { CuttableTransport } from "../src/real/CuttableTransport";
import { describe, expect, it } from "vitest";
import { type EngineListener, type EngineSocket, FramePipe } from "../src/index";

/** An engine that echoes each frame with a 0xEE in front, and keeps its sockets. */
class Echo implements EngineListener {
  readonly sockets: EngineSocket[] = [];
  readonly received: number[][] = [];
  closed = 0;
  refuse: CloseReason | undefined;
  greeting: number[] | undefined = [0xaa];

  accept(socket: EngineSocket): void | CloseReason {
    if (this.refuse !== undefined) {
      socket.send(new Uint8Array([0xff]));
      return this.refuse;
    }
    this.sockets.push(socket);
    socket.onFrame = (frame) => {
      this.received.push([...frame]);
      socket.send(new Uint8Array([0xee, ...frame]));
    };
    socket.onClosed = () => this.closed++;
    if (this.greeting !== undefined) socket.send(new Uint8Array(this.greeting));
  }
}

const UNIX = { kind: "unix", path: "/tmp/koe-a.sock" } as const;
const TCP = { kind: "candidate", engineId: "test", route: { kind: "direct", host: "10.0.0.1", port: 9100 }, spkiSha256: "AB".repeat(32) } as const;

function show(events: TransportEvent[]): string[] {
  return events.map((e) => (e.type === "frame" ? `frame:${[...e.data].join(",")}` : e.type === "closed" ? `closed:${e.reason.kind}` : e.type === "forward_refused" ? e.type : `opened:${e.transport}:${e.host ?? ""}`));
}

function opener(pipe: FramePipe, engineId: string) {
  const events: TransportEvent[] = [];
  return { events, open: (target: Parameters<FramePipe["open"]>[1], headers?: Record<string, string>) => pipe.open(engineId, target, { ...(headers ? { headers } : {}), onEvent: (e) => events.push(e) }) };
}

describe("FramePipe", () => {
  it("opens, carries frames both ways in order, and closes when asked", async () => {
    const pipe = new FramePipe();
    const engine = new Echo();
    pipe.listen(UNIX, engine);
    const a = opener(pipe, "own");

    const asked = a.open(UNIX, { "X-Koe-Client": "desktop" });
    expect(a.events).toEqual([]); // nothing is delivered inside the call
    await asked;
    await pipe.settle();
    expect(pipe.isOpen("own")).toBe(true);
    expect(engine.sockets[0]!.transport).toBe("unix");
    expect(engine.sockets[0]!.headers).toEqual({ "x-koe-client": "desktop" });

    await pipe.send("own", new Uint8Array([1]));
    await pipe.send("own", new Uint8Array([2]));
    expect(await pipe.close("own")).toBe(true);
    // The `closed` is there when `close` answers, after everything that came before it.
    expect(show(a.events)).toEqual(["opened:unix:", "frame:170", "frame:238,1", "frame:238,2", "closed:requested"]);
    await pipe.settle();
    expect(engine.closed).toBe(1);
    expect(await pipe.close("own")).toBe(false);
    await expect(pipe.send("own", new Uint8Array([3]))).rejects.toMatchObject({ kind: "not_open" });
  });

  it("delivers the frames sent before the engine closes, then closed with its code", async () => {
    const pipe = new FramePipe();
    const engine = new Echo();
    pipe.listen(UNIX, engine);
    const a = opener(pipe, "own");
    await a.open(UNIX);
    await pipe.settle();

    await pipe.send("own", new Uint8Array([7]));
    await pipe.settle();
    engine.sockets[0]!.send(new Uint8Array([8]));
    engine.sockets[0]!.close(1000, "slow_consumer");
    engine.sockets[0]!.send(new Uint8Array([9])); // after the close: nothing
    await pipe.settle();

    expect(show(a.events)).toEqual(["opened:unix:", "frame:170", "frame:238,7", "frame:8", "closed:engine_closed"]);
    expect(a.events.at(-1)).toEqual({ type: "closed", reason: { kind: "engine_closed", code: 1000, reason: "slow_consumer" } });
    expect(engine.closed).toBe(0); // its own doing
    expect(pipe.isOpen("own")).toBe(false);
  });

  it("says io when the engine drops or the network is cut", async () => {
    const pipe = new FramePipe();
    const engine = new Echo();
    pipe.listen(UNIX, engine);
    const a = opener(pipe, "a");
    const b = opener(pipe, "b");
    await a.open(UNIX);
    await b.open(UNIX);
    await pipe.settle();

    engine.sockets[0]!.drop();
    expect(pipe.cut("b")).toBe(true);
    expect(pipe.cut("nobody")).toBe(false);
    await pipe.settle();

    expect(show(a.events).at(-1)).toBe("closed:io");
    expect(show(b.events).at(-1)).toBe("closed:io");
    expect(engine.closed).toBe(1); // only the cut one is news to the engine
  });

  it("is unreachable when nothing listens, and after the listener is taken away", async () => {
    const pipe = new FramePipe();
    const a = opener(pipe, "own");
    await a.open(UNIX);
    await pipe.settle();
    expect(show(a.events)).toEqual(["closed:unreachable"]);

    const engine = new Echo();
    const unlisten = pipe.listen(UNIX, engine);
    const b = opener(pipe, "own");
    await b.open(UNIX);
    await pipe.settle();
    unlisten();
    const c = opener(pipe, "other");
    await c.open(UNIX);
    await pipe.settle();
    expect(show(b.events)).toEqual(["opened:unix:", "frame:170"]); // the open connection is not touched
    expect(show(c.events)).toEqual(["closed:unreachable"]);
  });

  it("gives only closed when the listener refuses, even if it had sent something", async () => {
    const pipe = new FramePipe();
    const engine = new Echo();
    engine.refuse = { kind: "rejected", status: 403, message: "not admitted" };
    pipe.listen(UNIX, engine);
    const a = opener(pipe, "own");
    await a.open(UNIX);
    await pipe.settle();
    expect(a.events).toEqual([{ type: "closed", reason: { kind: "rejected", status: 403, message: "not admitted" } }]);
  });

  it("opens the specified direct destination", async () => {
    const pipe = new FramePipe();
    const engine = new Echo();
    pipe.listen("tcp:10.0.0.1:9100", engine, { spkiSha256: "ab".repeat(32) });
    const a = opener(pipe, "b");
    await a.open(TCP);
    await pipe.settle();
    expect(show(a.events)).toEqual(["opened:tcp:10.0.0.1", "frame:170"]);
    expect(engine.sockets[0]!.transport).toBe("tcp");
    expect(await pipe.peerCertificates("b")).toEqual(pipe.certificates);
  });

  it("says spki_mismatch when the listener presents another pin", async () => {
    const pipe = new FramePipe();
    pipe.listen(TCP, new Echo(), { spkiSha256: "cd".repeat(32) });
    const a = opener(pipe, "b");
    await a.open(TCP);
    await pipe.settle();
    expect(a.events).toEqual([{ type: "closed", reason: { kind: "spki_mismatch", presented: "cd".repeat(32) } }]);
  });

  it("closes the previous connection of an engine id when it is opened again", async () => {
    const pipe = new FramePipe();
    const engine = new Echo();
    pipe.listen(UNIX, engine);
    const first = opener(pipe, "own");
    await first.open(UNIX);
    await pipe.settle();
    const second = opener(pipe, "own");
    await second.open(UNIX);
    await pipe.settle();

    expect(show(first.events)).toEqual(["opened:unix:", "frame:170", "closed:requested"]);
    expect(show(second.events)).toEqual(["opened:unix:", "frame:170"]);
    expect(engine.closed).toBe(1);
    await pipe.send("own", new Uint8Array([5]));
    await pipe.settle();
    expect(show(first.events)).toHaveLength(3);
    expect(show(second.events).at(-1)).toBe("frame:238,5");
  });

  it("keeps two engines apart", async () => {
    const pipe = new FramePipe();
    const engineA = new Echo();
    const engineB = new Echo();
    pipe.listen(UNIX, engineA);
    pipe.listen(TCP, engineB);
    const a = opener(pipe, "own");
    const b = opener(pipe, "b");
    await a.open(UNIX);
    await b.open(TCP);
    await pipe.settle();

    await pipe.send("b", new Uint8Array([2]));
    await pipe.send("own", new Uint8Array([1]));
    await pipe.settle();

    expect(engineA.received).toEqual([[1]]);
    expect(engineB.received).toEqual([[2]]);
    expect(show(a.events)).toEqual(["opened:unix:", "frame:170", "frame:238,1"]);
    expect(show(b.events)).toEqual(["opened:tcp:10.0.0.1", "frame:170", "frame:238,2"]);
    expect(pipe.sent.map((s) => s.engineId)).toEqual(["b", "own"]);
  });

  it("refuses a target that says nowhere, and certificates of what is not tcp", async () => {
    const pipe = new FramePipe();
    pipe.listen(UNIX, new Echo());
    await expect(pipe.open("x", { kind: "candidate", engineId: "test", route: { kind: "forward", port: 0 }, spkiSha256: "ab" }, { onEvent: () => {} })).rejects.toBeInstanceOf(TransportError);
    await pipe.open("own", UNIX, { onEvent: () => {} });
    await pipe.settle();
    await expect(pipe.peerCertificates("own")).rejects.toMatchObject({ kind: "not_tcp" });
    await expect(pipe.peerCertificates("nobody")).rejects.toMatchObject({ kind: "not_open" });
    expect(await pipe.clientIdentitySpki()).toBe(pipe.clientSpki);
  });
});

it("checks each candidate pin before accepting a socket, including a fixed forward", async () => {
  const pipe = new FramePipe();
  const dialer = new TransportDialer(pipe);
  const echo = new Echo();
  const pin = TCP.spkiSha256;
  pipe.listen(TCP, echo);
  pipe.listen(FramePipe.forwardAddress(3322), echo, { spkiSha256: pin });
  const direct = { kind: "direct", host: TCP.route.host, port: TCP.route.port } as const;
  const forward = { kind: "forward", port: 3322 } as const;
  for (const route of [direct, forward]) {
    const bad = dialer.dialCandidate("a", route, "cd".repeat(32));
    await expect(bad.opened).rejects.toMatchObject({ kind: "pin_rejected" });
  }
  expect(echo.sockets).toHaveLength(0);
  const a = dialer.dialCandidate("a", direct, pin);
  const b = dialer.dialCandidate("a", forward, pin);
  const channels = await Promise.all([a.opened, b.opened]);
  expect(channels.map(c => c.transport)).toEqual(["tcp", "forward"]);
  await b.adopt();
  await expect(a.adopt()).rejects.toMatchObject({ kind: "not_open" });
  a.cancel();
  await channels[1].send(new Uint8Array([33]));
  await pipe.settle();
  expect(echo.closed).toBe(1);
  expect(echo.received).toEqual([[33]]);
  expect(pipe.tunnelForwards).toEqual([{ engineId: "a", handle: b.handle, port: null }]);
  b.cancel();
});

it("cuts only the handles of the requested logical engine", async () => {
  const pipe = new FramePipe();
  const network = new CuttableTransport(pipe);
  const dialer = new TransportDialer(network);
  pipe.listen(TCP, new Echo());
  const dial = (id: string) => dialer.dialCandidate(id, { kind: "direct", host: TCP.route.host, port: TCP.route.port }, TCP.spkiSha256);
  const attempts = [dial("a"), dial("a"), dial("b")];
  await Promise.all(attempts.map(a => a.opened));
  await network.cut("a");
  expect(attempts.map(a => pipe.isOpen(a.handle))).toEqual([false, false, true]);
  await expect(dial("a").opened).rejects.toMatchObject({ kind: "unreachable" });
  network.restore("a");
  const restored = dial("a");
  await restored.opened;
  restored.cancel();
  for (const attempt of attempts) attempt.cancel();
});

/*
 * Android's `state/TerminalsStateTest.kt`: the terminals a screen follows. Their output in
 * order and none dropped, the engine's buffer before what follows it, subscribed again on each new connection and
 * when the screen falls too far behind, and closed. Same cases, same names.
 *
 * Differences: the registry lives in @koe/project over `EngineStore` (`exclusive`, `beforeEvents`, `events`), so
 * `r.store.openTerminal(…)` is `registry.open(…)` and closing the store is `registry.endAll()` (what `Terminals`
 * does when the engine leaves the registry). The desktop's own cases (the user's take, the driver from the answer)
 * are at the end.
 */
import { FakeHost, Gate, type StoreRig, THIS_DESKTOP_DEVICE, resultFields, settle, storeRig } from "@koe/testing";
import { type Frame, RpcMethods, type TerminalSubscribeParams } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type TerminalFeed, type TerminalFrame, TerminalRegistry, TerminalSlot } from "../src/index";

const process = "7d2c0b4e-3f1a-4c5d-8e9f-0a1b2c3d4e5f";
const slot = TerminalSlot.PROCESS;
const encoder = new TextEncoder();
const bytes = (text: string): Uint8Array => encoder.encode(text);

interface Rig {
  readonly r: StoreRig;
  readonly registry: TerminalRegistry;
}

async function rig(o: { maxBytes?: number; connect?: boolean } = {}): Promise<Rig> {
  const host = new FakeHost("engine-1");
  host.terminalBuffers = new Map([[process, bytes("buffer")]]);
  const r = await storeRig(host, { connect: o.connect !== false });
  const registry = new TerminalRegistry(r.store, o.maxBytes === undefined ? {} : { maxQueuedBytes: o.maxBytes });
  return { r, registry };
}

const subscribes = (r: StoreRig): TerminalSubscribeParams[] => r.host.callsOf(RpcMethods.TerminalSubscribe).map((c) => c.paramsOf(RpcMethods.TerminalSubscribe));

const out = (text: string, id = process): Frame => ({ message: { type: "terminal.out", sessionId: id, slot, data: bytes(text) } });

/** Lets every pending promise run (thousands of frames take more turns than `settle`). */
const drain = (): Promise<void> => new Promise((resolve) => setTimeout(resolve, 0));

const output = (text: string): TerminalFrame => ({ kind: "output", bytes: bytes(text) });

/** Reads `feed` in the background, as a screen does; `ended` once its frames end. */
function collect(feed: TerminalFeed): { frames: TerminalFrame[]; ended: () => boolean } {
  const frames: TerminalFrame[] = [];
  let ended = false;
  void (async () => {
    for await (const frame of feed.frames) frames.push(frame);
    ended = true;
  })();
  return { frames, ended: () => ended };
}

/** The frames as text, to compare them: output decoded, the others as they are. */
function shown(frames: readonly TerminalFrame[]): unknown[] {
  return frames.map((f) => (f.kind === "output" ? { output: new TextDecoder().decode(f.bytes) } : f.kind === "failed" ? { failed: f.error.kind } : f));
}

describe("TerminalsStateTest", () => {
  it("thousands of frames arrive in order, none dropped, after the buffer", async () => {
    const { r, registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 100, 30);
    await settle();
    const [subscribe] = subscribes(r);
    expect(subscribes(r).length).toBe(1);
    expect([subscribe?.sessionId, subscribe?.slot]).toEqual([process, slot]);
    expect([subscribe?.cols, subscribe?.rows], "the view's size, without asking to drive").toEqual([100, 30]);
    expect(subscribe?.drive).toBeUndefined();

    // Nobody reads yet: the screen is slow, and the store's events are live only.
    for (let i = 0; i < 5_000; i++) r.session.stream(out(`line ${i}\n`));
    await drain();
    const { frames } = collect(feed);
    await drain();
    expect(shown(frames)).toEqual(shown([output("buffer"), ...Array.from({ length: 5_000 }, (_, i) => output(`line ${i}\n`))]));
  });

  it("the terminal is registered before it subscribes, so output read before the answer follows the buffer", async () => {
    const { r, registry } = await rig();
    const gate = new Gate();
    r.host.gates.set(RpcMethods.TerminalSubscribe.name, gate);
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(feed);
    await settle();
    expect(subscribes(r).length, "in flight").toBe(1);
    // The engine lets the output flow once it answered: the client may hand it out before the call resumes.
    r.session.stream(out("first"));
    r.session.stream(out("second"));
    await settle();
    expect(frames, "held until the buffer is in").toEqual([]);
    gate.open();
    await settle();
    expect(shown(frames)).toEqual(shown([output("buffer"), output("first"), output("second")]));
  });

  it("a terminal opened while not connected subscribes when the session opens, and others are not followed", async () => {
    const { r, registry } = await rig({ connect: false });
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(feed);
    await settle();
    expect(subscribes(r)).toEqual([]);
    r.link.connect();
    await settle();
    r.session.stream(out("live"));
    r.session.stream(out("another's", "11111111-2222-4333-8444-555555555555"));
    await settle();
    expect(subscribes(r).length, "once: the store does not subscribe it twice on the same session").toBe(1);
    expect(shown(frames)).toEqual(shown([output("buffer"), output("live")]));
  });

  it("after a reconnection it subscribes again with its last size, preceded by Resubscribed", async () => {
    const { r, registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(feed);
    await settle();
    r.session.stream(out("before"));
    await settle();
    const old = r.session;
    r.link.drop();
    feed.resize(120, 40);
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalResize), "not driving: only remembered").toEqual([]);

    r.host.terminalBuffers = new Map([[process, bytes("replayed")]]);
    r.link.connect();
    await settle();
    old.stream(out("stale"));
    r.session.stream(out("after"));
    await settle();
    expect(subscribes(r).map((s) => [s.cols, s.rows])).toEqual([
      [80, 24],
      [120, 40],
    ]);
    expect(shown(frames)).toEqual(shown([output("buffer"), output("before"), { kind: "resubscribed" }, output("replayed"), output("after")]));
  });

  it("past its byte cap the channel is emptied and the terminal subscribed again, nothing dropped silently", async () => {
    const { r, registry } = await rig({ maxBytes: 100 });
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    await settle();
    r.host.terminalBuffers = new Map([[process, bytes("screen")]]);
    // 6 bytes of buffer, then 5 × 20 bytes nobody reads: the fifth pushes it past 100.
    for (let i = 0; i < 5; i++) r.session.stream(out(`${"x".repeat(19)}${i}`));
    await settle();
    const { frames } = collect(feed);
    await settle();
    expect(subscribes(r).length, "subscribed again").toBe(2);
    expect(shown(frames), "what waited is replaced by the engine's buffer").toEqual(shown([{ kind: "resubscribed" }, output("screen")]));

    r.session.stream(out("then"));
    await settle();
    expect(shown(frames.slice(-1)), "and it follows on").toEqual(shown([output("then")]));
  });

  it("output the screen takes does not count against the cap", async () => {
    const { r, registry } = await rig({ maxBytes: 100 });
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(feed);
    for (let i = 0; i < 50; i++) {
      r.session.stream(out(`${"y".repeat(19)}${i}`));
      await settle();
    }
    expect(subscribes(r).length).toBe(1);
    expect(frames.length).toBe(51);
  });

  it("typing goes as terminal_in on the session, and is dropped while not connected", async () => {
    const { r, registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    await settle();
    feed.type(bytes("ls\r"));
    await settle();
    expect(r.session.sent.length).toBe(1);
    const typed = r.session.sent[0]?.message;
    expect(typed?.type).toBe("terminal.in");
    if (typed?.type !== "terminal.in") return;
    expect([typed.sessionId, typed.slot]).toEqual([process, slot]);
    expect([...typed.data]).toEqual([...bytes("ls\r")]);

    r.link.drop();
    feed.type(bytes("lost"));
    await settle();
    r.link.connect();
    await settle();
    expect(r.session.sent, "a keystroke from before is not resent").toEqual([]);
  });

  it("the driver frame says who drives, and only the driver resizes", async () => {
    const { r, registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(feed);
    await settle();
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: "someone-else", cols: 100, rows: 50 } });
    await settle();
    feed.resize(90, 30);
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalResize)).toEqual([]);

    feed.drive(90, 30);
    const me = r.session.host.clientId;
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: me, openOnDevice: THIS_DESKTOP_DEVICE, cols: 90, rows: 30 } });
    await settle();
    feed.resize(91, 31);
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalDrive).map((c) => c.paramsOf(RpcMethods.TerminalDrive)).map((p) => [p.cols, p.rows])).toEqual([[90, 30]]);
    expect(r.host.callsOf(RpcMethods.TerminalResize).map((c) => c.paramsOf(RpcMethods.TerminalResize)).map((p) => [p.cols, p.rows])).toEqual([[91, 31]]);
    expect(shown(frames)).toEqual(
      shown([
        output("buffer"),
        // Who sets the size does not say where the terminal is open: nothing is away.
        { kind: "driver", clientId: "someone-else", cols: 100, rows: 50, isMe: false, openOn: { kind: "nowhere" } },
        { kind: "driver", clientId: me, cols: 90, rows: 30, isMe: true, openOn: { kind: "here" } },
      ]),
    );
  });

  it("closing unsubscribes, ends the frames and is not subscribed again", async () => {
    const { r, registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames, ended } = collect(feed);
    await settle();
    feed.close();
    await settle();
    expect(ended(), "the frames end").toBe(true);
    expect(r.host.callsOf(RpcMethods.TerminalUnsubscribe).map((c) => c.paramsOf(RpcMethods.TerminalUnsubscribe).sessionId)).toEqual([process]);
    r.session.stream(out("late"));
    r.link.drop();
    r.link.connect();
    await settle();
    expect(subscribes(r).length, "not followed any more").toBe(1);
    expect(shown(frames)).toEqual(shown([output("buffer")]));
  });

  it("the engine closing the terminal ends it, no subscription on the next session, no unsubscribe", async () => {
    const { r, registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(feed);
    await settle();
    r.session.stream({ message: { type: "terminal.closed", sessionId: process, slot, reason: "exited" } });
    await settle();
    expect(frames.at(-1)).toEqual({ kind: "closed", reason: "exited" });
    r.link.drop();
    r.link.connect();
    await settle();
    feed.close();
    await settle();
    expect(subscribes(r).length).toBe(1);
    expect(r.host.callsOf(RpcMethods.TerminalUnsubscribe)).toEqual([]);
  });

  it("a refused subscription is told to the screen", async () => {
    const { r, registry } = await rig();
    r.host.failing.set(RpcMethods.TerminalSubscribe.name, "not_found");
    const { frames } = collect(registry.open({ sessionId: process, slot }, 80, 24));
    await settle();
    expect(shown(frames)).toEqual([{ failed: "remote" }]);
  });

  it("a closed feed's late unsubscribe never lands after a new feed of the same terminal subscribed", async () => {
    const { r, registry } = await rig();
    const first = registry.open({ sessionId: process, slot }, 80, 24);
    await settle();
    // The first feed's outbox waits on a drive the engine has not answered yet.
    const drive = new Gate();
    r.host.gates.set(RpcMethods.TerminalDrive.name, drive);
    first.drive(80, 24);
    await settle();
    first.close();
    const { frames } = collect(registry.open({ sessionId: process, slot }, 80, 24));
    drive.open();
    await settle();
    const subscriptions = r.host.calls.map((c) => c.method).filter((m) => m === RpcMethods.TerminalSubscribe.name || m === RpcMethods.TerminalUnsubscribe.name);
    expect(subscriptions.at(-1), "the new feed is still subscribed").toBe(RpcMethods.TerminalSubscribe.name);
    r.session.stream(out("live"));
    await settle();
    expect(shown(frames)).toEqual(shown([output("buffer"), output("live")]));
  });

  it("keys typed while it subscribes again after an overflow reach the engine", async () => {
    const { r, registry } = await rig({ maxBytes: 100 });
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    await settle();
    const again = new Gate();
    r.host.gates.set(RpcMethods.TerminalSubscribe.name, again);
    for (let i = 0; i < 6; i++) r.session.stream(out(`${"z".repeat(19)}${i}`));
    await settle();
    expect(subscribes(r).length, "subscribing again, in flight").toBe(2);
    feed.type(new Uint8Array([3]));
    await settle();
    expect(r.session.sent.length).toBe(1);
    const typed = r.session.sent[0]?.message;
    expect(typed?.type === "terminal.in" ? [...typed.data] : undefined, "Ctrl-C is not lost").toEqual([3]);
    again.open();
    await settle();
  });

  it("a terminal whose subscription after an overflow is refused is still unsubscribed when it closes", async () => {
    const { r, registry } = await rig({ maxBytes: 100 });
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    await settle();
    r.host.failing.set(RpcMethods.TerminalSubscribe.name, "unavailable");
    for (let i = 0; i < 6; i++) r.session.stream(out(`${"z".repeat(19)}${i}`));
    await settle();
    const { frames } = collect(feed);
    await settle();
    expect(frames.at(-1)?.kind).toBe("failed");
    feed.close();
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalUnsubscribe).length, "the first subscription is still the engine's").toBe(1);
  });

  it("closing the store ends the feeds open", async () => {
    const { registry } = await rig();
    const feed = registry.open({ sessionId: process, slot }, 80, 24);
    const { ended } = collect(feed);
    await settle();
    registry.endAll();
    await settle();
    expect(ended()).toBe(true);
  });

  it("a second screen on the same terminal takes it over", async () => {
    const { r, registry } = await rig();
    const first = registry.open({ sessionId: process, slot }, 80, 24);
    const firstRead = collect(first);
    const second = registry.open({ sessionId: process, slot }, 80, 24);
    const { frames } = collect(second);
    await settle();
    expect(firstRead.ended()).toBe(true);
    first.close();
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalUnsubscribe), "the first one's close leaves the second one alone").toEqual([]);
    r.session.stream(out("live"));
    await settle();
    expect(shown(frames)).toEqual(shown([output("buffer"), output("live")]));
  });

  // --- Desktop only ------------------------------------------------------------------------

  it("a take subscribes with drive, not after a reconnection, and an answer naming it makes it the driver", async () => {
    const { r, registry } = await rig();
    r.host.handlers.set(RpcMethods.TerminalSubscribe.name, () =>
      resultFields(RpcMethods.TerminalSubscribe, { buffer: bytes("buffer"), cols: 100, rows: 30, driverClientId: r.session.host.clientId, openOnDevice: THIS_DESKTOP_DEVICE }),
    );
    const feed = registry.open({ sessionId: process, slot }, 100, 30, { take: true });
    await settle();
    expect(subscribes(r).map((s) => s.drive)).toEqual([true]);
    expect(feed.driver).toEqual({ clientId: r.session.host.clientId, cols: 100, rows: 30, isMe: true, openOn: { kind: "here" } });
    feed.resize(110, 32);
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalResize).length, "it drives without waiting for a terminal.driver").toBe(1);

    r.link.drop();
    r.link.connect();
    await settle();
    // A reconnection does not take the terminal: it was open here, so the engine gives it back.
    expect(subscribes(r).map((s) => [s.drive, s.resume, s.cols, s.rows])).toEqual([
      [true, undefined, 100, 30],
      [undefined, true, 110, 32],
    ]);
  });

  it("a take dies with its connection: taken without one, it takes nothing when one opens", async () => {
    const { r, registry } = await rig({ connect: false });
    registry.open({ sessionId: process, slot }, 100, 30, { take: true });
    await settle();
    expect(subscribes(r)).toEqual([]);
    r.link.connect();
    await settle();
    expect(subscribes(r).map((s) => s.drive)).toEqual([undefined]);
  });

  it("a view that comes back on a terminal open here resumes it, taking nothing", async () => {
    const { r, registry } = await rig();
    r.host.handlers.set(RpcMethods.TerminalSubscribe.name, () =>
      resultFields(RpcMethods.TerminalSubscribe, { buffer: bytes("buffer"), cols: 100, rows: 30, driverClientId: r.session.host.clientId }),
    );
    const first = registry.open({ sessionId: process, slot }, 100, 30, { take: true });
    await settle();
    first.close();
    await settle();
    registry.open({ sessionId: process, slot }, 100, 30);
    await settle();
    expect(subscribes(r).map((s) => [s.drive, s.resume])).toEqual([
      [true, undefined],
      [undefined, true],
    ]);
  });

  it("a view opened without a take takes nothing and says resume, as after the app started again", async () => {
    const { r, registry } = await rig();
    registry.open({ sessionId: process, slot }, 100, 30);
    await settle();
    expect(subscribes(r).map((s) => [s.drive, s.resume])).toEqual([[undefined, true]]);
  });

  it("every subscription of a view says resume and the engine decides", async () => {
    const { r, registry } = await rig();
    r.link.drop();
    r.link.connect();
    await settle();
    registry.open({ sessionId: process, slot }, 80, 24, { take: true });
    await settle();
    const me = r.session.host.clientId;
    const phone = { kind: "android", deviceName: "Pixel", appVersion: "1.0" } as const;
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: me, openOn: phone, openOnClientId: me, cols: 80, rows: 24 } });
    await settle();
    r.link.drop();
    r.link.connect();
    await settle();
    const ipad = { kind: "ipad", isTablet: true, deviceName: "iPad de Ana", appVersion: "1.0" } as const;
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: "c-ipad", openOn: ipad, openOnClientId: "c-ipad", cols: 100, rows: 50 } });
    await settle();
    r.link.drop();
    r.link.connect();
    await settle();
    // The engine gives it back while it is this device's; open on the iPad, it takes nothing.
    expect(subscribes(r).map((s) => [s.drive, s.resume])).toEqual([
      [true, undefined],
      [undefined, true],
      [undefined, true],
    ]);
  });

  it("a device the engine names without a name is another device", async () => {
    const { r, registry } = await rig();
    r.host.terminalDevice = "app:desktop_app";
    r.link.drop();
    r.link.connect();
    await settle();
    const feed = registry.open({ sessionId: process, slot }, 80, 24, { take: true });
    await settle();
    const cli = { kind: "cli", deviceName: "", appVersion: "1.0" } as const;
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: "c-cli", openOn: cli, openOnClientId: "c-cli", openOnDevice: "client:c-cli", cols: 100, rows: 50 } });
    await settle();
    expect(feed.driver?.openOn).toEqual({ kind: "elsewhere", device: undefined });
  });

  it("says where the terminal is open, by the engine's open_on_device against this device's terminal_device", async () => {
    const { r, registry } = await rig();
    r.host.terminalDevice = "app:desktop_app";
    r.link.drop();
    r.link.connect();
    await settle();
    const feed = registry.open({ sessionId: process, slot }, 80, 24, { take: true });
    await settle();
    const me = r.session.host.clientId;
    const ipad = { kind: "ipad", isTablet: true, deviceName: "iPad de Ana", appVersion: "1.0" } as const;
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: "c-ipad", openOn: ipad, openOnClientId: "c-ipad", openOnDevice: "d-ipad", cols: 90, rows: 30 } });
    await settle();
    expect(feed.driver?.openOn).toEqual({ kind: "elsewhere", device: { deviceName: "iPad de Ana", kind: "ipad", isTablet: true } });
    // Away: still open on the iPad, with no connection.
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, openOn: ipad, openOnDevice: "d-ipad", cols: 90, rows: 30 } });
    await settle();
    expect(feed.driver?.openOn).toEqual({ kind: "elsewhere", device: { deviceName: "iPad de Ana", kind: "ipad", isTablet: true } });
    // Driving without having it open is not having it open.
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: me, cols: 90, rows: 30 } });
    await settle();
    expect(feed.driver).toMatchObject({ isMe: true, openOn: { kind: "nowhere" } });
    // Open on this device, also on another of its connections: here, whatever the client ids say.
    r.session.stream({ message: { type: "terminal.driver", sessionId: process, slot, driverClientId: "c-older", openOn: ipad, openOnClientId: "c-older", openOnDevice: "app:desktop_app", cols: 80, rows: 24 } });
    await settle();
    expect(feed.driver?.openOn).toEqual({ kind: "here" });
  });
});

/*
 * Android's `voice/VoiceHandoffTest.kt`: only one device holds voice. Another device's `request` stops voice here and
 * is answered `response`, its `active: true` turns voice off, and turning voice on here waits up to 1.5 s for the
 * others to let go, less when one answers first. The test is the voice loop; time is fake.
 *
 * Then the desktop's own cases of the link over the app's engines (no Kotlin original): a frame goes to every engine
 * connected, the answer to a `request` only to the engine it came from, and what any engine relays is heard.
 */
import { EngineStore } from "@koe/state";
import { FakeHost, FakeLink, clientOf, settle } from "@koe/testing";
import type { Frame } from "@koecode/koewire";
import { beforeEach, describe, expect, it } from "vitest";
import { HANDOFF_WAIT_MS, HandoffFrames, HandoffLink, type HandoffMessage, VoiceHandoff } from "../../src/index";
import { FakeClock, FakeTimerScheduler, ManualExecutor } from "../../testFixtures/index";
import { FakeHandoffLink } from "./fixtures";

const { REQUEST, RESPONSE, ACTIVE } = HandoffFrames;

describe("VoiceHandoffTest", () => {
  let timers: FakeTimerScheduler;
  let voice: ManualExecutor;
  let link: FakeHandoffLink;
  let stops: number;
  let waitingChanges: number;
  let proceeded: number;
  let handoff: VoiceHandoff;

  beforeEach(() => {
    timers = new FakeTimerScheduler(new FakeClock(1_000));
    voice = new ManualExecutor();
    link = new FakeHandoffLink();
    stops = 0;
    waitingChanges = 0;
    proceeded = 0;
    handoff = new VoiceHandoff({
      link,
      timers,
      loop: voice,
      stopVoice: () => void stops++,
      onWaitingChanged: () => void waitingChanges++,
    });
  });

  const claim = () => handoff.claim(() => void proceeded++);

  // --- Another device wants voice -------------------------------------------------------------------

  it("a request stops voice here and is answered response", () => {
    handoff.onReceived(REQUEST);
    expect(stops).toBe(1);
    expect(link.sent).toEqual([RESPONSE]);
  });

  it("active true turns voice off, and nothing else does", () => {
    handoff.onReceived(ACTIVE);
    expect(stops).toBe(1);

    handoff.onReceived({ active: false });
    handoff.onReceived({});
    // A value this version does not know, with the safety net: the net is not read with a `handoff`.
    handoff.onReceived({ handoff: "decline" as NonNullable<HandoffMessage["handoff"]>, active: true });
    handoff.onReceived(RESPONSE); // nobody waits for it
    expect(stops).toBe(1);
    expect(link.sent).toEqual([]);
  });

  it("what the engines send reaches the voice thread", () => {
    handoff.start();
    link.receive(REQUEST);
    expect(stops).toBe(0); // posted, not run on the engines' side
    voice.drain();
    expect(stops).toBe(1);
    expect(link.sent).toEqual([RESPONSE]);
  });

  // --- Turning voice on here ------------------------------------------------------------------------

  it("turning voice on waits 1,5 s for the other devices", () => {
    claim();
    expect(link.sent).toEqual([REQUEST]);
    expect(handoff.isWaiting).toBe(true);
    expect(waitingChanges).toBe(1);

    timers.advanceBy(HANDOFF_WAIT_MS - 1);
    expect(proceeded).toBe(0);
    timers.advanceBy(1);
    expect(proceeded).toBe(1);
    expect(handoff.isWaiting).toBe(false);
    expect(waitingChanges).toBe(2);
    expect(timers.pendingKeys).toEqual(new Set());
  });

  it("a response that comes first starts voice at once, and only once", () => {
    claim();
    timers.advanceBy(300);
    handoff.onReceived(RESPONSE);
    expect(proceeded).toBe(1);
    expect(handoff.isWaiting).toBe(false);

    timers.advanceBy(HANDOFF_WAIT_MS);
    handoff.onReceived(RESPONSE);
    expect(proceeded).toBe(1);
  });

  it("with no engine connected voice starts at once", () => {
    link.connected = false;
    claim();
    expect(proceeded).toBe(1);
    expect(handoff.isWaiting).toBe(false);
    expect(timers.pendingKeys).toEqual(new Set());
  });

  it("asking again while waiting asks nothing more", () => {
    claim();
    claim();
    timers.advanceBy(HANDOFF_WAIT_MS);
    expect(link.sent).toEqual([REQUEST]);
    expect(proceeded).toBe(1);
  });

  it("turned off while waiting, voice never starts", () => {
    claim();
    expect(handoff.cancel()).toBe(true);
    timers.advanceBy(HANDOFF_WAIT_MS);
    handoff.onReceived(RESPONSE);
    expect(proceeded).toBe(0);
    expect(handoff.cancel()).toBe(false);
  });

  it("another device that asks while this one waits wins, and is answered", () => {
    claim();
    handoff.onReceived(REQUEST);
    // The claim is dropped (as the iPhone's stopVoiceMode while it waits); voice was not on to stop.
    expect(stops).toBe(0);
    expect(handoff.isWaiting).toBe(false);
    expect(link.sent).toEqual([REQUEST, RESPONSE]);
    timers.advanceBy(HANDOFF_WAIT_MS);
    expect(proceeded).toBe(0);
  });

  it("voice on here tells the others to turn theirs off", () => {
    handoff.announceActive();
    expect(link.sent).toEqual([ACTIVE]);
  });

  // --- The desktop's own: which engine hears what ----------------------------------------------------

  it("a request is answered through the engine it came from; the claim and the safety net go to every engine", () => {
    handoff.start();
    link.receive(REQUEST, "e2");
    voice.drain();
    expect(link.sent).toEqual([RESPONSE]);
    expect(link.sentTo).toEqual(["e2"]);

    claim();
    handoff.announceActive();
    expect(link.sentTo).toEqual(["e2", undefined, undefined]);
  });
});

/** Two engines of the app, as the stores over fake links: e1 and e2, both connected unless a test drops one. */
class TwoEngines {
  readonly hosts = [new FakeHost("e1"), new FakeHost("e2")] as const;
  readonly links = this.hosts.map((host) => new FakeLink(host));
  readonly client = clientOf(...this.links.map((link) => new EngineStore(link, { os: "linux" })));
  readonly log: { event: string; fields: unknown }[] = [];
  readonly handoffLink = HandoffLink.of(this.client, { log: (event, fields) => void this.log.push({ event, fields }) });

  async connect(): Promise<void> {
    for (const link of this.links) link.connect();
    await settle();
  }

  /** The `voice.handoff` frames each engine was sent. */
  sent(index: number): Frame["message"][] {
    return this.links[index]!.current.sent.map((frame) => frame.message).filter((message) => message.type === "voice.handoff");
  }
}

describe("HandoffLink over the app's engines", () => {
  it("sends to every engine connected, and says none is when none is", async () => {
    const r = new TwoEngines();
    expect(r.handoffLink.send(REQUEST)).toBe(false);

    await r.connect();
    expect(r.handoffLink.send(REQUEST)).toBe(true);
    await settle();
    expect(r.sent(0)).toEqual([{ type: "voice.handoff", handoff: "request" }]);
    expect(r.sent(1)).toEqual([{ type: "voice.handoff", handoff: "request" }]);

    // An engine that is gone is not counted; the other still gets it.
    r.links[1]!.drop();
    expect(r.handoffLink.send(ACTIVE)).toBe(true);
    await settle();
    expect(r.sent(0)).toEqual([
      { type: "voice.handoff", handoff: "request" },
      { type: "voice.handoff", active: true },
    ]);
    r.client.close();
  });

  it("sends to one engine when told which, and false when that one is not connected", async () => {
    const r = new TwoEngines();
    await r.connect();
    expect(r.handoffLink.send(RESPONSE, "e2")).toBe(true);
    await settle();
    expect(r.sent(0)).toEqual([]);
    expect(r.sent(1)).toEqual([{ type: "voice.handoff", handoff: "response" }]);

    r.links[1]!.drop();
    expect(r.handoffLink.send(RESPONSE, "e2")).toBe(false);
    expect(r.handoffLink.send(RESPONSE, "unknown")).toBe(false);
    r.client.close();
  });

  it("hears the voice.handoff of every engine with the engine it came from, and nothing else", async () => {
    const r = new TwoEngines();
    await r.connect();
    const heard: [HandoffMessage, string | undefined][] = [];
    const stop = r.handoffLink.subscribe((frame, from) => heard.push([frame, from]));

    r.links[1]!.current.stream({ message: { type: "voice.handoff", handoff: "request" } });
    r.links[0]!.current.stream({ message: { type: "voice.handoff", active: true } });
    r.links[0]!.current.stream({ message: { type: "terminal.out", sessionId: "s1", slot: "main", data: new Uint8Array([65]) } } as Frame);
    await settle();
    expect(heard).toEqual([
      [{ handoff: "request" }, "e2"],
      [{ active: true }, "e1"],
    ]);

    stop();
    r.links[1]!.current.stream({ message: { type: "voice.handoff", handoff: "request" } });
    await settle();
    expect(heard).toHaveLength(2);
    r.client.close();
  });

  it("a frame the engine could not take is only logged", async () => {
    const r = new TwoEngines();
    await r.connect();
    const session = r.links[0]!.current;
    session.send = () => Promise.reject(new Error("disconnected"));
    expect(r.handoffLink.send(REQUEST)).toBe(true);
    await settle();
    expect(r.log).toEqual([{ event: "voice_handoff_not_sent", fields: { engine_id: "e1", error: "disconnected" } }]);
    expect(r.sent(1)).toEqual([{ type: "voice.handoff", handoff: "request" }]);
    r.client.close();
  });

  it("over the app's engines, another device's request through e2 stops voice here and is answered only through e2", async () => {
    const r = new TwoEngines();
    await r.connect();
    const voice = new ManualExecutor();
    let stops = 0;
    const handoff = new VoiceHandoff({
      link: r.handoffLink,
      timers: new FakeTimerScheduler(new FakeClock(0)),
      loop: voice,
      stopVoice: () => void stops++,
    });
    const stop = handoff.start();
    r.links[1]!.current.stream({ message: { type: "voice.handoff", handoff: "request" } });
    await settle();
    voice.drain();
    await settle();
    expect(stops).toBe(1);
    expect(r.sent(0)).toEqual([]);
    expect(r.sent(1)).toEqual([{ type: "voice.handoff", handoff: "response" }]);
    stop();
    r.client.close();
  });
});

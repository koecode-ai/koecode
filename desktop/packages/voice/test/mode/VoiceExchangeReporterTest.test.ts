/*
 * The voice exchange with Koe (`session.voice_exchange`): which session it is with, and what is sent and when, with the
 * fake clock. Android's `VoiceExchangeReporterTest` and the Mac's `VoiceExchangeReporterTests`, and the reports over
 * the app's dispatcher against the fake engine.
 */
import { type ClientState, type SessionRef, sessionRef } from "@koe/state";
import { FakeHost, KoeWire, settle, storeRig } from "@koe/testing";
import { RpcMethods, type Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import {
  VOICE_EXCHANGE_RENEWAL_MS,
  VOICE_EXCHANGE_TIMER_KEY,
  VoiceExchangeReporter,
  voiceExchangeSession,
  type VoiceModeLog,
  VoiceState,
  VoiceUiState,
} from "../../src/index";
import { StateValue } from "../../src/state/StateValue";
import { FakeClock, FakeTimerScheduler } from "../../testFixtures/index";
import * as F from "./fixtures";

const koe = sessionRef("e1", "koe");
const other = sessionRef("e1", "api");
const koeB = sessionRef("e2", "koe");

const BUSY = VoiceState.entries.filter((state) => state.isBusy);
const IDLE = new Set(VoiceState.entries.filter((state) => !state.isBusy));

/** Engine `id` with its Koe and another session. */
function engine(id: string, o: { loaded?: boolean; role?: "device" | "cli" | "desktop_app" | null } = {}) {
  const sessions: Session[] = [F.session("koe", { koe: true }), F.session("api")];
  return F.engine(id, sessions, new Map(), {
    loaded: o.loaded ?? true,
    role: o.role === undefined ? "device" : o.role,
  });
}

function client(o: { loaded?: boolean } = {}): ClientState {
  return F.client(engine("e1", o));
}

type Report = readonly [SessionRef, boolean];

/** A reporter on the fake clock, keeping what it sends in `sent` as (session, active). */
function reporter(renewalMs: number = VOICE_EXCHANGE_RENEWAL_MS) {
  const timers = new FakeTimerScheduler(new FakeClock(0));
  const sent: Report[] = [];
  const reporter = new VoiceExchangeReporter({
    timers,
    renewalMs,
    send: (ref, active) => {
      sent.push([ref, active]);
      return Promise.resolve();
    },
  });
  return { timers, sent, reporter };
}

/** The ui of voice mode in `state`, following `session`. */
function ui(state: VoiceState, session: SessionRef | null): VoiceUiState {
  return { ...VoiceUiState.Initial, state, session, running: state !== VoiceState.Inactive };
}

class FakeLog implements VoiceModeLog {
  readonly lines: { event: string; fields: Record<string, unknown> }[] = [];
  log(event: string, fields: Readonly<Record<string, string | number | boolean | null>> = {}): void {
    this.lines.push({ event, fields: { ...fields } });
  }
}

describe("VoiceExchangeReporterTest", () => {
  it("the exchange is with Koe while the voice machine is busy, on a connection whose sessions are loaded", () => {
    const notKoe = F.client(F.engine("e1", [F.session("koe")], new Map(), {}));
    for (const state of BUSY) {
      expect(voiceExchangeSession(state, koe, notKoe), `not Koe: ${state}`).toBeNull();
      expect(voiceExchangeSession(state, koe, client()), state.toString()).toEqual(koe);
      expect(voiceExchangeSession(state, other, client()), state.toString()).toBeNull();
      expect(voiceExchangeSession(state, koe, client({ loaded: false })), state.toString()).toBeNull();
    }
    for (const state of [VoiceState.Inactive, VoiceState.ListeningReady, VoiceState.Error]) expect(IDLE.has(state)).toBe(true);
    for (const state of IDLE) expect(voiceExchangeSession(state, koe, client()), state.toString()).toBeNull();
    expect(voiceExchangeSession(VoiceState.Speaking, null, client())).toBeNull();
    expect(voiceExchangeSession(VoiceState.Speaking, koeB, client())).toBeNull();
  });

  it.each([
    { burst: true, mode: "in a burst", updates: [koe, koe, null, null], expected: [[koe, true], [koe, false]] },
    { burst: false, mode: "with a session change", updates: [koe, koe, other, null, null], expected: [[koe, true], [koe, false], [other, true], [other, false]] },
  ])("starts and ends once $mode", async ({ burst, updates, expected }) => {
    const { sent, reporter: r } = reporter();
    for (const next of updates) {
      r.update(next);
      if (!burst) await settle();
    }
    await settle();
    expect(sent).toEqual(expected);
  });

  it.each([VOICE_EXCHANGE_RENEWAL_MS, 20])("renews every %i ms until the exchange ends", async (interval) => {
    const { timers, sent, reporter: r } = reporter(interval);
    r.update(koe);
    timers.advanceBy(interval * 2);
    await settle();
    expect(sent).toHaveLength(3);
    expect(sent.every(([ref, active]) => ref === koe && active)).toBe(true);
    r.update(null);
    timers.advanceBy(interval * 4);
    await settle();
    expect(sent).toHaveLength(4);
    expect(sent.at(-1)).toEqual([koe, false]);
  });

  it("a report still going ends before the next one starts, and no renewal follows the end", async () => {
    // A request already sent cannot be taken back here (Kotlin cancels the coroutine): the `false` waits for its answer.
    const timers = new FakeTimerScheduler(new FakeClock(0));
    const started: Report[] = [];
    const answered: Report[] = [];
    let answer: () => void = () => {};
    const r = new VoiceExchangeReporter({
      timers,
      send: async (ref, active) => {
        started.push([ref, active]);
        if (active) await new Promise<void>((resolve) => (answer = resolve));
        answered.push([ref, active]);
      },
    });
    r.update(koe);
    await settle();
    r.update(null);
    await settle();
    expect(started).toEqual([[koe, true]]);
    answer();
    timers.advanceBy(VOICE_EXCHANGE_RENEWAL_MS * 3);
    await settle();
    expect(started).toEqual([
      [koe, true],
      [koe, false],
    ]);
    expect(answered).toEqual(started);
    expect(timers.pendingKeys.has(VOICE_EXCHANGE_TIMER_KEY)).toBe(false);
  });

  it("after a drop the exchange is sent again once the sessions are back", async () => {
    const { sent, reporter: r } = reporter();
    for (const state of [client(), client({ loaded: false }), client()]) {
      r.update(voiceExchangeSession(VoiceState.Speaking, koe, state));
      await settle();
    }
    expect(sent).toEqual([
      [koe, true],
      [koe, false],
      [koe, true],
    ]);
  });

  it("follows voice mode and the sessions", async () => {
    const { sent, reporter: r } = reporter(3_600_000);
    const voice = new StateValue(ui(VoiceState.ListeningReady, koe));
    const sessions = new StateValue(client());
    r.follow(voice, sessions);
    voice.set(ui(VoiceState.Capturing, koe));
    await settle();
    expect(sent).toHaveLength(1);
    voice.set(ui(VoiceState.Speaking, koe));
    voice.set(ui(VoiceState.ListeningReady, koe));
    await settle();
    expect(sent).toHaveLength(2);
    voice.set(ui(VoiceState.Speaking, koe));
    await settle();
    expect(sent).toHaveLength(3);
    // Voice on another session: the exchange with Koe ended.
    voice.set(ui(VoiceState.Speaking, other));
    await settle();
    expect(sent).toEqual([
      [koe, true],
      [koe, false],
      [koe, true],
      [koe, false],
    ]);
    expect(r.session).toBeNull();
  });
});

describe("VoiceExchangeReporter", () => {
  it("each engine has its Koe: moving from engine A's Koe to engine B's ends A's before B's starts", async () => {
    const { sent, reporter: r } = reporter();
    const voice = new StateValue(ui(VoiceState.Speaking, koe));
    r.follow(voice, new StateValue(F.client(engine("e1"), engine("e2"))));
    voice.set(ui(VoiceState.Initializing, koeB));
    voice.set(ui(VoiceState.Inactive, koeB));
    await settle();
    expect(sent).toEqual([
      [koe, true],
      [koe, false],
      [koeB, true],
      [koeB, false],
    ]);
  });

  it("nothing is sent for a session that is not Koe, or on an engine the app may not call it on", async () => {
    const { sent, reporter: r } = reporter();
    const voice = new StateValue(ui(VoiceState.Inactive, other));
    const sessions = new StateValue(client());
    r.follow(voice, sessions);
    for (const state of VoiceState.entries) voice.set(ui(state, other));
    // No welcome yet: the app does not know whether it may call it.
    sessions.set(F.client(engine("e1", { role: null })));
    for (const state of VoiceState.entries) voice.set(ui(state, koe));
    await settle();
    expect(sent).toEqual([]);
    expect(voiceExchangeSession(VoiceState.Speaking, koe, F.client(engine("e1", { role: "cli" })))).toEqual(koe);
    expect(voiceExchangeSession(VoiceState.Speaking, koe, F.client(engine("e1", { role: "desktop_app" })))).toEqual(koe);
  });

  it("an engine the app may no longer call it on ends the exchange", async () => {
    const { sent, reporter: r } = reporter();
    const sessions = new StateValue(client());
    r.follow(new StateValue(ui(VoiceState.WaitingForAgent, koe)), sessions);
    sessions.set(F.client(engine("e1", { role: null })));
    await settle();
    expect(sent).toEqual([
      [koe, true],
      [koe, false],
    ]);
  });

  it("close ends the exchange and stops following; it settles once the end is answered", async () => {
    const { timers, sent, reporter: r } = reporter();
    const voice = new StateValue(ui(VoiceState.Speaking, koe));
    r.follow(voice, new StateValue(client()));
    await r.close();
    expect(sent).toEqual([
      [koe, true],
      [koe, false],
    ]);
    voice.set(ui(VoiceState.Capturing, koe));
    timers.advanceBy(VOICE_EXCHANGE_RENEWAL_MS * 2);
    await settle();
    expect(sent).toHaveLength(2);
  });
});

describe("VoiceExchangeReporter.sender", () => {
  async function rig() {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1, { koe: true })];
    const store = await storeRig(host);
    const log = new FakeLog();
    const send = VoiceExchangeReporter.sender(store.dispatcher, log);
    return { host, store, log, send, ref: sessionRef("e1", KoeWire.S1) };
  }

  it("sends session.voice_exchange to the session's engine", async () => {
    const { host, log, send, ref } = await rig();
    await send(ref, true);
    await send(ref, false);
    expect(host.callsOf(RpcMethods.SessionVoiceExchange).map((call) => call.paramsOf(RpcMethods.SessionVoiceExchange))).toEqual([
      { sessionId: KoeWire.S1, active: true },
      { sessionId: KoeWire.S1, active: false },
    ]);
    expect(log.lines).toEqual([]);
  });

  it("a refused report is a line of the voice log, never retried apart: the renewal sends it again", async () => {
    const { host, log, send, ref } = await rig();
    host.failing.set(RpcMethods.SessionVoiceExchange.name, "not_found");
    const timers = new FakeTimerScheduler(new FakeClock(0));
    const r = new VoiceExchangeReporter({ timers, send });
    r.update(ref);
    await settle();
    expect(host.callsOf(RpcMethods.SessionVoiceExchange)).toHaveLength(1);
    expect(log.lines).toEqual([
      {
        event: "voice_exchange_not_sent",
        fields: { engine_id: "e1", session_id: KoeWire.S1, active: true, reason: "not_found", detail: expect.stringContaining("not_found") },
      },
    ]);
    timers.advanceBy(VOICE_EXCHANGE_RENEWAL_MS - 1);
    await settle();
    expect(host.callsOf(RpcMethods.SessionVoiceExchange)).toHaveLength(1);
    timers.advanceBy(1);
    await settle();
    expect(host.callsOf(RpcMethods.SessionVoiceExchange)).toHaveLength(2);
  });

  it("an engine down gets nothing, and the voice log says why", async () => {
    const down = await rig();
    down.store.link.drop();
    await settle();
    await down.send(down.ref, false);
    expect(down.host.callsOf(RpcMethods.SessionVoiceExchange)).toEqual([]);
    expect(down.log.lines.map((line) => line.fields.reason)).toEqual(["not_connected"]);
  });
});

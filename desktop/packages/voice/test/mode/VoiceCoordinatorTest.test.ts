/*
 * Voice mode over the sessions: the real voice machines and adapter, the fake voice engine and a fake agent. The test is
 * the voice loop: it drains it by hand, and the fake timers fire on it. The sessions are SessionRefs (engine and
 * session), so the same session id on two engines is two sessions.
 */
import { type ActionResult, type ClientState, EngineView, type PermissionDecision, type SessionChat, type SessionRef, sessionRef } from "@koe/state";
import { FakeHost, FakeRpcError, KoeWire, settle, storeRig } from "@koe/testing";
import { type PendingPermission, RpcMethods, type Session, type VoiceOptions } from "@koecode/koewire";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import {
  AudioRouteEvent,
  AudioRouteState,
  HANDOFF_WAIT_MS,
  HandoffFrames,
  HELD_FLUSH_QUIET_MS,
  SpokenAnswers,
  type SpokenPhrases,
  VoiceAgent,
  VoiceCoordinator,
  VoiceError,
  VOICE_EXCHANGE_RENEWAL_MS,
  VoiceExchangeReporter,
  VoicePhrases,
  VoiceState,
  VoiceUiState,
  voiceAudioSettings,
  followingSettings,
  type VoiceAudioSettings,
  VoiceSettingsReader,
  VoiceSettingsStore,
  AudioInterruptionCause,
} from "../../src/index";
import { StateValue } from "../../src/state/StateValue";
import { Tone, VoiceAudioFailure } from "../../src/adapter/VoiceAudioTypes";
import { ES, FakeClock, FakeTimerScheduler, FakeVoiceEngine, ManualExecutor, SPEAKER_MARGIN_MS, phrase, type Frame } from "../../testFixtures/index";
import { FakeHandoffLink } from "./fixtures";
import { VOICE_BEHAVIOR_DEFAULTS, type VoiceBehavior } from "../../src/settings/VoiceBehavior";
import * as F from "./fixtures";

const s1 = sessionRef("e1", "s1");
const s2 = sessionRef("e1", "s2");

interface Sent {
  readonly ref: SessionRef;
  readonly text: string;
  readonly voice: VoiceOptions;
}

class FakeAgent implements VoiceAgent {
  readonly sent: Sent[] = [];
  readonly calls: string[] = [];
  readonly kept: SessionRef[][] = [];

  send(ref: SessionRef, text: string, voice: VoiceOptions): string {
    this.sent.push({ ref, text, voice });
    return `m${this.sent.length}`;
  }

  /** What was left in each session's text field. */
  readonly drafts: string[] = [];
  offline = false;

  keepDictation(ref: SessionRef, text: string): void {
    this.drafts.push(`${ref.sessionId}: ${text}`);
  }

  answerPermission(ref: SessionRef, requestId: string, decision: PermissionDecision): Promise<ActionResult<void>> {
    if (this.offline) return Promise.resolve({ kind: "not_connected" } as ActionResult<void>);
    this.calls.push(`permission:${ref.sessionId}:${requestId}:${decision}`);
    return Promise.resolve({ kind: "done", value: undefined } as ActionResult<void>);
  }

  answerQuestion(ref: SessionRef, requestId: string, questionIndex: number, optionIndex: number): Promise<ActionResult<void>> {
    if (this.offline) return Promise.resolve({ kind: "not_connected" } as ActionResult<void>);
    this.calls.push(`question:${ref.sessionId}:${requestId}:${questionIndex}:${optionIndex}`);
    return Promise.resolve({ kind: "done", value: undefined } as ActionResult<void>);
  }

  cancel(ref: SessionRef): Promise<ActionResult<void>> {
    this.calls.push(`cancel:${ref.sessionId}`);
    return Promise.resolve({ kind: "done", value: undefined } as ActionResult<void>);
  }

  keepWatched(refs: Iterable<SessionRef>): Promise<void> {
    this.kept.push([...refs]);
    return Promise.resolve();
  }
}

const PHRASES: SpokenPhrases = {
  permissionPrompt: (tool) => `¿Permites ${tool}?`,
  permissionNotUnderstood: () => "No te he entendido.",
  question: (question, labels) => SpokenAnswers.questionPrompt(question, labels),
  compacting: () => "Compactando la sesión.",
  describe: (failure) => ("capture" in failure ? `${failure.code}:${failure.capture}` : failure.code),
  headphonesLost: () => "Sin auriculares: la voz se ha parado.",
};

const SETTINGS = voiceAudioSettings(ES, { permissionPhrases: SpokenAnswers.vocabulary("es") });

const ENGINE_TEXT = new VoicePhrases({ voiceLocale: () => ES, interfaceLanguage: () => "es" });

/** One engine of the world: its sessions and chats, whether it is connected and its sessions loaded. */
class World {
  readonly sessions = new Map<string, Session>();
  readonly chats = new Map<string, SessionChat>();
  connected = true;

  constructor(...ids: string[]) {
    for (const id of ids) {
      this.sessions.set(id, F.session(id));
      this.chats.set(id, F.chat([]));
    }
  }
}

class Rig {
  /** The engines, by id; e1 has s1 and s2. */
  readonly engines = new Map<string, World>([["e1", new World("s1", "s2")]]);
  ts = 1_000;

  readonly clock = new FakeClock(1_000);
  readonly timers = new FakeTimerScheduler(this.clock);
  readonly voice = new ManualExecutor();
  readonly engine = new FakeVoiceEngine(this.clock);
  readonly agent = new FakeAgent();
  /** No engine connected unless a test says so: voice starts at once, as before any handoff. */
  readonly handoffLink = new FakeHandoffLink(false);
  /** Settings › Conversation › «Comportamiento»; the Mac's defaults unless a test changes them. */
  behavior: VoiceBehavior = VOICE_BEHAVIOR_DEFAULTS;
  readonly client: StateValue<ClientState>;
  readonly coordinator: VoiceCoordinator;
  /** How many times voice started running (Android's foreground service starts). */
  runningStarts = 0;

  /** @param settings the voice settings voice reads, made for this rig; fixed ones unless said. */
  constructor(settings?: (rig: Rig) => () => VoiceAudioSettings, restored: SessionRef | null = null, phrases: SpokenPhrases = PHRASES) {
    if (restored) this.behavior = { ...VOICE_BEHAVIOR_DEFAULTS, autoActivateVoice: true };
    this.client = new StateValue(this.world());
    this.coordinator = new VoiceCoordinator({
      client: this.client,
      agent: this.agent,
      engine: this.engine,
      routes: this.engine.routes,
      loop: this.voice,
      clock: this.clock,
      timers: this.timers,
      settings: settings?.(this) ?? (() => SETTINGS),
      phrases,
      engineText: (text) => ENGINE_TEXT.engineText(text),
      handoffLink: this.handoffLink,
      behavior: () => this.behavior,
    });
    let running = false;
    this.coordinator.ui.subscribe((ui) => {
      if (ui.running && !running) this.runningStarts++;
      running = ui.running;
    });
    this.coordinator.start(restored);
    this.voice.drain();
  }

  world(): ClientState {
    const views = [...this.engines].map(([id, w]) => {
      const view = F.engine(id, [...w.sessions.values()], new Map(w.chats));
      if (w.connected) return view;
      // Down: the sessions of before stay, not current until the next session.list (EngineStore's rule).
      return new EngineView(id, id, "remote", "reconnecting", { kind: "connecting" }, view.state.copy({ sessionsCurrent: false }));
    });
    return F.client(...views);
  }

  get ui(): VoiceUiState {
    return this.coordinator.ui.value;
  }

  get synthesized(): string[] {
    return this.engine.synthesized;
  }

  /** The host changes `ref`'s session; voice hears the new state. */
  change(ref: SessionRef, block: (session: Session) => Session): void {
    const w = this.engines.get(ref.engineId)!;
    w.sessions.set(ref.sessionId, block(w.sessions.get(ref.sessionId)!));
    this.publish();
  }

  reply(ref: SessionRef, text: string, id: string = `a${++this.ts}`): void {
    const w = this.engines.get(ref.engineId)!;
    w.chats.set(ref.sessionId, w.chats.get(ref.sessionId)!.upsertAll([F.assistant(id, ref.sessionId, this.ts, text)]));
    this.publish();
  }

  publish(): void {
    this.client.set(this.world());
    this.voice.drain();
  }

  drain(): void {
    this.voice.drain();
  }

  show(ref: SessionRef | null): void {
    this.coordinator.show(ref);
    this.voice.drain();
  }

  /** Plays every sentence queued to its end, the ones queued meanwhile too. */
  endSpeech(): void {
    while (this.engine.ttsOutput.plays.some((p) => !p.ended)) {
      this.engine.ttsOutput.endAll();
      this.voice.drain();
    }
  }

  /**
   * What was synthesized from message `from` on, as one text. The fake engine records each message whole, where
   * Android's records it sentence by sentence (its lines apart): the spaces are made one, as Kotlin's join.
   */
  spokenSince(from: number): string {
    return this.synthesized.slice(from).join(" ").replace(/\s+/g, " ");
  }

  /** The engine's `voice.end` for `ref`: what this computer answers, once the voice loop ran it. */
  endByAgent(ref: SessionRef): Promise<boolean> {
    const ended = this.coordinator.endByAgent(ref);
    this.voice.drain();
    return ended;
  }

  /** How many closing tones were asked of the engine. */
  get closingTones(): number {
    return this.engine.sent("tone").filter((each) => each.tone === Tone.ListeningClosed).length;
  }

  /** Ends every tone played so far. */
  endTones(): void {
    this.engine.toneOutput.endAll();
    this.voice.drain();
  }

  get capturing(): boolean {
    return this.coordinator.routeController.state.value === AudioRouteState.Capturing;
  }

  /** Voice on in `ref`, services loaded, ready tone played: listening with the capture running. */
  listenIn(ref: SessionRef): void {
    this.show(ref);
    this.coordinator.activate(ref);
    this.voice.drain();
    expect(this.ui.state).toBe(VoiceState.Initializing);
    this.endTones();
    this.voice.drain();
    expect(this.capturing).toBe(true);
    expect(this.ui.state).toBe(VoiceState.ListeningReady);
  }

  /** The user says `text`: speech then silence on the capture, and the recognizer's answer. */
  say(text: string): void {
    this.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
    this.engine.feed(phrase());
    this.voice.drain();
    this.answerPhrase(text);
  }

  /** The recognizer's answer to the last phrase said. */
  answerPhrase(text: string): void {
    this.engine.recognizer.sessions.at(-1)!.answer(text);
    this.voice.drain();
  }

  /** Dictates `text` in `ref`: the turn goes to the agent. */
  dictate(ref: SessionRef, text: string): void {
    this.listenIn(ref);
    this.say(text);
    expect(this.ui.state).toBe(VoiceState.WaitingForAgent);
    this.endTones();
    this.change(ref, working);
  }

  /** The chat sent the answer of `ref`'s card for `requestId`, and tells voice. */
  tap(ref: SessionRef, granted: boolean, requestId = "request-toolu_1", taken = Promise.resolve(true)): void {
    this.coordinator.permissionTapped(ref, requestId, granted, taken);
    this.voice.drain();
  }

  /** Another device answered Bash and the agent asks for something else: the engine's new state, not heard yet. */
  askNext(): void {
    const w = this.engines.get("e1")!;
    w.sessions.set("s1", asking(w.sessions.get("s1")!, F.permission({ tool: "Write", toolUseId: "toolu_2", allowAlways: true })));
    this.client.set(this.world());
  }

  /** A call takes the audio. */
  callBegins(): void {
    this.coordinator.routeController.send(AudioRouteEvent.InterruptionBegan(AudioInterruptionCause.Call));
    this.voice.drain();
  }

  /** The call ends, and the capture starts again. */
  callEnds(): void {
    this.coordinator.routeController.send(AudioRouteEvent.InterruptionEnded(true, true));
    this.voice.drain();
    this.timers.advanceBy(500);
    this.voice.drain();
    expect(this.capturing).toBe(true);
  }

  /** The user speaks and falls silent: the recognizer has the phrase and has not answered yet. */
  speak(): void {
    this.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
    this.engine.feed(phrase());
    this.voice.drain();
  }

  /** Voice waits for the answer to a Bash permission of s1, its prompt read. */
  askPermission(): void {
    this.dictate(s1, "borra build");
    this.change(s1, (s) => asking(s, F.permission({ tool: "Bash", toolUseId: "toolu_1", allowAlways: true })));
    expect(this.synthesized).toEqual(["¿Permites Bash?"]);
    this.hearPrompt();
  }

  /** The prompt read ends and its ready tone too: voice listens for the answer. */
  hearPrompt(): void {
    this.endSpeech();
    this.endTones();
    expect(this.ui.state).toBe(VoiceState.AwaitingPermission);
  }
}

function working(s: Session): Session {
  const { pendingPermission: _, ...rest } = s;
  return { ...rest, activity: "working" };
}

function idle(s: Session): Session {
  const { pendingPermission: _, ...rest } = s;
  return { ...rest, activity: "idle" };
}

function asking(s: Session, pending: PendingPermission): Session {
  return { ...s, activity: "waiting_permission", pendingPermission: pending };
}

/** {@link twoParts} once its first part was answered, wherever that was. */
const secondPart = () => {
  const question = twoParts();
  return { ...question, question: { ...question.question!, currentIndex: 1, answers: [0] } };
};

const BASH = F.permission({ tool: "Bash", toolUseId: "toolu_1", allowAlways: true });

const twoParts = () =>
  F.question({ toolUseId: "toolu_q", items: [F.item("¿Qué base de datos?", "Postgres", "SQLite"), F.item("¿Con migraciones?", "Sí", "No")] });

describe("VoiceCoordinator", () => {
  let r: Rig;

  beforeEach(() => {
    r = new Rig();
  });

  afterEach(() => {
    r.coordinator.shutdown();
  });

  it("the phrase goes to the session on screen with the voice's language, and its chat is kept live", () => {
    r.dictate(s1, "lee el README");
    expect(r.agent.sent).toEqual([{ ref: s1, text: "lee el README", voice: { language: "es-ES" } }]);
    expect(r.ui.session).toEqual(s1);
    expect(r.agent.kept.at(-1)).toEqual([s1]);

    r.coordinator.deactivate();
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.agent.kept.at(-1)).toEqual([]);
  });

  it("with no chat on screen mid-turn the turn goes on, and its chat stays live", () => {
    r.dictate(s1, "ejecuta los tests");
    // Settings open: no chat nor terminal is on screen.
    r.show(null);
    expect(r.ui.session).toEqual(s1);
    expect(r.ui.running).toBe(true);
    expect(r.agent.kept.at(-1)).toEqual([s1]);

    // The agent answers and ends its turn meanwhile: the reply is read, and voice listens again.
    r.reply(s1, "Todos los tests pasan.");
    r.change(s1, idle);
    expect(r.synthesized).toEqual(["Todos los tests pasan."]);
    r.endSpeech();
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.agent.kept.at(-1)).toEqual([s1]);

    // Back on the chat: the same session, nothing read twice.
    r.show(s1);
    r.timers.advanceBy(1_000);
    r.drain();
    expect(r.synthesized).toEqual(["Todos los tests pasan."]);
  });

  it("only the session voice follows runs effects, and voice is carried to the session shown", () => {
    r.listenIn(s1);
    const s1Recognizer = r.engine.recognizer.prepared.length;

    // The user moves to s2: s1 is suspended and voice starts in s2.
    r.show(s2);
    expect(r.ui.session).toEqual(s2);
    expect(r.ui.state).toBe(VoiceState.Initializing);
    expect(r.engine.recognizer.prepared.length).toBeGreaterThan(s1Recognizer);
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.agent.kept.at(-1)).toEqual([s2]);

    // Replies in both: only s2's is read (after the 2 s of quiet listening); s1's machine holds its own.
    r.reply(s1, "Respuesta de la primera sesión.");
    r.reply(s2, "Respuesta de la segunda sesión.");
    r.timers.advanceBy(HELD_FLUSH_QUIET_MS);
    r.drain();
    expect(r.synthesized).toEqual(["Respuesta de la segunda sesión."]);
    r.engine.ttsOutput.endAll();
    r.drain();
    r.endTones();

    // Back to s1: resumed (not started again), and the reply it got meanwhile is read once, on return.
    r.show(s1);
    expect(r.ui.session).toEqual(s1);
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    r.timers.advanceBy(500);
    r.drain();
    expect(r.synthesized.at(-1)).toBe("Respuesta de la primera sesión.");
    r.endSpeech();
    r.endTones();

    // Leaving and coming back again reads nothing: it was heard.
    const spoken = r.synthesized.length;
    r.show(s2);
    r.show(s1);
    r.endTones();
    r.timers.advanceBy(HELD_FLUSH_QUIET_MS);
    r.drain();
    expect(r.synthesized).toHaveLength(spoken);
  });

  it("replies held while the user has the floor are read after 2 s of quiet listening", () => {
    r.listenIn(s1);
    r.reply(s1, "Te lo guardo.");
    r.timers.advanceBy(HELD_FLUSH_QUIET_MS - 1);
    r.drain();
    expect(r.synthesized).toEqual([]);
    r.timers.advanceBy(1);
    r.drain();
    expect(r.synthesized).toEqual(["Te lo guardo."]);
  });

  it("the answer to a permission that another device answered meanwhile goes nowhere, and voice follows the agent", () => {
    for (const [after, state] of [
      [working, VoiceState.WaitingForAgent],
      [idle, VoiceState.ListeningReady],
    ] as const) {
      r = new Rig();
      r.askPermission();
      r.speak();
      r.change(s1, after);
      r.answerPhrase("sí");
      expect(r.agent.sent.map((each) => each.text)).toEqual(["borra build"]);
      expect([r.agent.calls, r.agent.drafts]).toEqual([[], []]);
      expect(r.ui.state).toBe(state);
      // The next thing said is the user's message.
      r.change(s1, idle);
      r.reply(s1, "Hecho.");
      r.endSpeech();
      r.endTones();
      r.say("y los tests");
      expect(r.agent.sent.at(-1)?.text).toBe("y los tests");
    }
  });

  it("the answer half said on leaving a session goes nowhere when another device answered its permission", () => {
    r.askPermission();
    r.speak();
    r.show(s2);
    r.change(s1, working);
    r.answerPhrase("sí");
    expect(r.agent.sent.map((each) => each.text)).toEqual(["borra build"]);
    expect([r.agent.calls, r.agent.drafts]).toEqual([[], []]);
  });

  it("muting the mic mid-dictation reads the permission it held back", () => {
    r.listenIn(s1);
    r.speak();
    r.change(s1, (s) => asking(s, BASH));
    r.coordinator.toggleMicMute();
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Transcribing);
    r.answerPhrase("old");
    expect(r.agent.drafts).toEqual(["s1: old"]);
    expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    r.hearPrompt();
    r.coordinator.toggleMicMute();
    r.drain();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
    expect(r.agent.sent).toEqual([]);
  });

  it("a permission that arrives mid-dictation is not read during a call but after it, and a «yes» from before answers nothing", () => {
    for (const saidWhole of [true, false]) {
      r = new Rig();
      r.listenIn(s1);
      if (saidWhole) r.speak();
      else {
        r.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
        r.engine.feed(Array<Frame>(20).fill("speech"));
        r.drain();
        expect(r.ui.state).toBe(VoiceState.Capturing);
      }
      r.change(s1, (s) => asking(s, BASH));
      r.callBegins();
      if (saidWhole) r.answerPhrase("sí");
      r.endTones();
      expect(r.synthesized).toEqual([]);

      r.callEnds();
      expect(r.synthesized).toEqual(["¿Permites Bash?"]);
      expect(r.agent.calls).toEqual([]);
      expect(r.agent.sent).toEqual([]);
      expect(r.agent.drafts).toEqual(saidWhole ? ["s1: sí"] : []);
      r.hearPrompt();
      r.say("sí");
      expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
    }
  });

  it("a prompt a call cut halfway is read again after it", () => {
    r.listenIn(s1);
    r.change(s1, (s) => asking(s, BASH));
    r.engine.ttsOutput.start(0);
    r.drain();
    r.callBegins();
    r.endTones();
    expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    r.callEnds();
    expect(r.synthesized).toEqual(["¿Permites Bash?", "¿Permites Bash?"]);
    r.hearPrompt();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("a prompt that did not sound whole is not answered by what is said next, which has it read again", () => {
    for (const started of [true, false]) {
      r = new Rig();
      r.listenIn(s1);
      if (!started) r.engine.failOn = "¿Permites Bash?";
      r.change(s1, (s) => asking(s, BASH));
      if (started) {
        r.engine.ttsOutput.start(0);
        r.engine.ttsOutput.end(0, false);
        r.drain();
      }
      r.engine.failOn = null;
      r.hearPrompt();
      const read = r.synthesized.length;
      r.say("sí");
      expect(r.agent.calls).toEqual([]);
      expect(r.synthesized.length).toBe(read + 1);
      r.hearPrompt();
      r.say("sí");
      expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
    }
  });

  it("a call is of every session: one shown during it reads its permission after it, and so does the one left", () => {
    r.listenIn(s1);
    r.change(s1, (s) => asking(s, BASH));
    r.engine.ttsOutput.start(0);
    r.callBegins();
    r.change(s2, (s) => asking(s, F.permission({ tool: "Write", toolUseId: "toolu_2", allowAlways: true })));
    r.show(s2);
    r.endTones();
    expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    r.callEnds();
    r.endTones();
    expect(r.synthesized).toEqual(["¿Permites Bash?", "¿Permites Write?"]);
    r.hearPrompt();
    r.show(s1);
    expect(r.synthesized).toEqual(["¿Permites Bash?", "¿Permites Write?", "¿Permites Bash?"]);
  });

  it("a permission is read and answered by voice", async () => {
    r.askPermission();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("«always» answers allow-always when the prompt offers it", () => {
    r.askPermission();
    r.say("siempre");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow_always"]);
  });

  it("a permission card tapped while voice listens for the answer moves it on, and voice sends nothing", () => {
    r.askPermission();
    r.tap(s1, true);
    expect(r.agent.calls).toEqual([]);
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
  });

  it("a permission denied on its card gives the user the floor, also if tapped twice", () => {
    r.askPermission();
    r.tap(s1, false);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    // The card still shows until the engine clears it.
    r.tap(s1, true);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.agent.calls).toEqual([]);
  });

  it("a card tapped while the user says the answer leaves one answer, the card's", () => {
    r.askPermission();
    r.speak();
    r.tap(s1, false);
    r.engine.recognizer.sessions.at(-1)!.answer("sí");
    r.drain();
    expect(r.agent.calls).toEqual([]);
  });

  it("a card tapped as another prompt replaces it leaves voice asking the new one", () => {
    r.askPermission();
    r.askNext();
    r.tap(s1, true);
    expect(r.agent.calls).toEqual([]);
    expect(r.ui.state).toBe(VoiceState.Speaking);
    expect(r.synthesized.at(-1)).toBe("¿Permites Write?");
    r.hearPrompt();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_2:allow"]);
  });

  it("an answer never goes to the prompt that replaced the one heard", () => {
    r.askPermission();
    r.speak();
    // Its words arrive, and the new prompt right behind them.
    r.engine.recognizer.sessions.at(-1)!.answer("sí");
    r.askNext();
    r.drain();
    expect(r.agent.calls.filter((call) => call.includes("request-toolu_2"))).toEqual([]);
    expect(r.synthesized.at(-1)).toBe("¿Permites Write?");
  });

  it("an answer under way when the prompt changes is dropped and the new prompt read", () => {
    r.askPermission();
    r.speak();
    r.askNext();
    r.drain();
    r.engine.recognizer.sessions.at(-1)!.answer("sí");
    r.drain();
    expect(r.agent.calls).toEqual([]);
    expect(r.synthesized.at(-1)).toBe("¿Permites Write?");
    r.hearPrompt();
    r.say("no");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_2:deny"]);
  });

  it("the same prompt asked again once it was gone is answered anew", () => {
    r.askPermission();
    r.say("sí");
    // The host clears it and, starting over, asks the very same prompt (same request_id) again.
    r.change(s1, working);
    r.change(s1, (s) => asking(s, F.permission({ tool: "Bash", toolUseId: "toolu_1", allowAlways: true })));
    r.hearPrompt();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow", "permission:s1:request-toolu_1:allow"]);
  });

  it("a permission card tapped while the prompt is read cuts it", () => {
    r.dictate(s1, "borra build");
    r.change(s1, (s) => asking(s, F.permission({ tool: "Bash", toolUseId: "toolu_1", allowAlways: true })));
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    r.tap(s1, false);
    expect(r.agent.calls).toEqual([]);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.engine.ttsOutput.stops).toBeGreaterThan(0);
  });

  it("a card voice does not hold leaves voice as it was", () => {
    // Voice listens in s1; s2's card is tapped (another session).
    r.listenIn(s1);
    r.change(s2, (s) => asking(s, F.permission({ tool: "Bash", toolUseId: "toolu_2", allowAlways: false })));
    r.tap(s2, true, "request-toolu_2");
    expect(r.agent.calls).toEqual([]);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
  });

  it("a question's options tapped read the next part, and the last one moves voice on", () => {
    r.dictate(s1, "configura la base de datos");
    const question = twoParts();
    r.change(s1, (s) => asking(s, question));
    r.hearPrompt();

    // The chat sent the first part's answer; voice reads the second part.
    const read = r.synthesized.length;
    r.coordinator.questionTapped(s1, "request-toolu_q", 0, Promise.resolve(true));
    r.drain();
    r.hearPrompt();
    expect(r.spokenSince(read)).toBe("¿Con migraciones? 1. Sí. 2. No.");

    // The last part: the question is done and voice waits for the agent, sending nothing itself.
    r.change(s1, (s) => asking(s, { ...question, question: { ...question.question!, currentIndex: 1, answers: [1] } }));
    r.coordinator.questionTapped(s1, "request-toolu_q", 1, Promise.resolve(true));
    r.drain();
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
    expect(r.agent.calls).toEqual([]);
  });

  it("an unclear answer during a call repeats the permission once after recovery", () => {
    r.askPermission();
    r.speak();
    r.callBegins();
    r.answerPhrase("a lo mejor");
    expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    r.callEnds();
    r.hearPrompt();
    expect(r.synthesized).toEqual(["¿Permites Bash?", "¿Permites Bash?"]);
  });

  it.each(["muted", "failed"])("a %s repeat listens immediately for another answer", (reason) => {
    r.askPermission();
    if (reason === "muted") {
      r.coordinator.toggleSpeakerMute();
      r.drain();
    } else {
      r.engine.failOn = "No te he entendido.";
    }
    r.say("a lo mejor");
    if (reason === "muted") expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("an answer not understood asks again and sends nothing", () => {
    r.askPermission();
    r.say("a lo mejor");
    expect(r.agent.calls).toEqual([]);
    expect(r.synthesized).toEqual(["¿Permites Bash?", "No te he entendido."]);
  });

  it("a prompt answered elsewhere is not answered again", () => {
    r.askPermission();
    // Allowed on another device: the session works again before the user speaks.
    r.change(s1, working);
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
    r.tap(s1, true);
    expect(r.agent.calls).toEqual([]);
  });

  it("a question of two parts is answered by number, reading the next part itself", () => {
    r.dictate(s1, "configura la base de datos");
    const question = twoParts();
    r.change(s1, (s) => asking(s, question));
    r.hearPrompt();
    expect(r.spokenSince(0)).toBe("¿Qué base de datos? 1. Postgres. 2. SQLite.");

    const read = r.synthesized.length;
    r.say("la dos");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:0:1"]);
    r.hearPrompt();
    expect(r.spokenSince(read)).toBe("¿Con migraciones? 1. Sí. 2. No.");

    // The host moves to the second part; the user picks the first option: the question is answered.
    r.change(s1, (s) => asking(s, { ...question, question: { ...question.question!, currentIndex: 1, answers: [1] } }));
    r.say("uno");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:0:1", "question:s1:request-toolu_q:1:0"]);
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
  });

  /** Voice read the first part of {@link twoParts} and listens for its answer; what was synthesized before it. */
  function askTwoParts(): number {
    r.dictate(s1, "configura la base de datos");
    r.change(s1, (s) => asking(s, twoParts()));
    r.hearPrompt();
    return r.synthesized.length;
  }

  function tapPart(index: number, taken = true): void {
    r.coordinator.questionTapped(s1, "request-toolu_q", index, Promise.resolve(taken));
    r.drain();
  }

  function answer(text: string): void {
    r.engine.recognizer.sessions.at(-1)!.answer(text);
    r.drain();
  }

  it("entering a pending question tracks the part heard before another device answers", () => {
    r.change(s2, (s) => asking(s, twoParts()));
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.hearPrompt();
    const read = r.synthesized.length;
    r.speak();
    r.change(s2, (s) => asking(s, secondPart()));
    answer("uno");
    expect(r.agent.calls).toEqual([]);
    r.hearPrompt();
    expect(r.spokenSince(read)).toBe("¿Con migraciones? 1. Sí. 2. No.");
  });

  it("what the user is saying for a part never answers the next one", () => {
    const read = askTwoParts();
    r.speak();
    // Meanwhile the first part is tapped, and the engine moves on.
    tapPart(0);
    r.change(s1, (s) => asking(s, secondPart()));
    answer("uno");
    expect(r.agent.calls).toEqual([]);
    expect(r.agent.drafts).toEqual([]);
    r.hearPrompt();
    expect(r.spokenSince(read)).toBe("¿Con migraciones? 1. Sí. 2. No.");
    r.say("la dos");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:1:1"]);
  });

  it("what the user is saying for a part just tapped does not answer it again", () => {
    const read = askTwoParts();
    r.speak();
    // The engine has not said yet that it moved on.
    tapPart(0);
    answer("la dos");
    expect(r.agent.calls).toEqual([]);
    r.hearPrompt();
    expect(r.spokenSince(read)).toBe("¿Con migraciones? 1. Sí. 2. No.");
  });

  it("a tap on the card of another question does not answer the one voice asks", () => {
    const read = askTwoParts();
    r.coordinator.questionTapped(s1, "request-toolu_old", 0, Promise.resolve(true));
    r.drain();
    expect(r.synthesized).toHaveLength(read);
    r.say("la dos");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:0:1"]);
  });

  it("the last part tapped while the user says its answer leaves one answer, the card's", () => {
    askTwoParts();
    r.change(s1, (s) => asking(s, secondPart()));
    r.hearPrompt();
    r.speak();
    tapPart(1);
    answer("uno");
    expect(r.agent.calls).toEqual([]);
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
  });

  it("an answer goes to the part read, also before the engine says it moved on", () => {
    askTwoParts();
    r.say("la dos");
    r.hearPrompt();
    r.say("uno");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:0:1", "question:s1:request-toolu_q:1:0"]);
  });

  it("a part whose answer did not go is asked again", async () => {
    askTwoParts();
    r.agent.offline = true;
    r.say("la dos");
    await settle();
    r.drain();
    r.hearPrompt();
    expect(r.synthesized.at(-1)).toContain("¿Qué base de datos?");
    r.agent.offline = false;
    r.say("uno");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:0:0"]);
  });

  /** The engine's «no» to an answer reaches voice. */
  async function notTaken(): Promise<void> {
    await settle();
    r.drain();
  }

  it("a permission whose answer did not go is asked again, granted or denied, and the next answer goes", async () => {
    for (const said of ["sí", "no"]) {
      r = new Rig();
      r.askPermission();
      r.agent.offline = true;
      r.say(said);
      await notTaken();
      expect(r.synthesized).toEqual(["¿Permites Bash?", "¿Permites Bash?"]);
      r.hearPrompt();
      r.agent.offline = false;
      r.say("sí");
      expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
    }
  });

  it("the last part of a question whose answer did not go is asked again", async () => {
    askTwoParts();
    r.change(s1, (s) => asking(s, secondPart()));
    r.hearPrompt();
    r.agent.offline = true;
    r.say("uno");
    await notTaken();
    r.hearPrompt();
    expect(r.synthesized.at(-1)).toContain("¿Con migraciones?");
    r.agent.offline = false;
    r.say("uno");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:1:0"]);
  });

  it("two parts answered in a row that did not go are asked again from the first one", async () => {
    askTwoParts();
    r.agent.offline = true;
    r.say("la dos");
    r.hearPrompt();
    r.say("uno");
    await notTaken();
    r.hearPrompt();
    expect(r.synthesized.at(-1)).toContain("¿Qué base de datos?");
    r.agent.offline = false;
    r.say("uno");
    expect(r.agent.calls).toEqual(["question:s1:request-toolu_q:0:0"]);
  });

  it("an answer tapped that the engine did not take is asked again by voice", async () => {
    r.askPermission();
    r.tap(s1, true, "request-toolu_1", Promise.resolve(false));
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
    await notTaken();
    expect(r.synthesized).toEqual(["¿Permites Bash?", "¿Permites Bash?"]);
    r.hearPrompt();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);

    r = new Rig();
    askTwoParts();
    tapPart(0, false);
    await notTaken();
    r.hearPrompt();
    expect(r.synthesized.at(-1)).toContain("¿Qué base de datos?");
  });

  it("an answer not taken because the prompt was answered elsewhere is not asked again", async () => {
    r.askPermission();
    r.tap(s1, true, "request-toolu_1", Promise.resolve(false));
    r.change(s1, working);
    await notTaken();
    expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
  });

  it("a tap not taken while the user says the answer leaves what they say as the answer", async () => {
    r.askPermission();
    r.speak();
    r.tap(s1, true, "request-toolu_1", Promise.resolve(false));
    await notTaken();
    answer("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("a part answered on another device has voice ask the next one", () => {
    const read = askTwoParts();
    r.change(s1, (s) => asking(s, secondPart()));
    r.hearPrompt();
    expect(r.spokenSince(read)).toBe("¿Con migraciones? 1. Sí. 2. No.");
  });

  it("a dictation under way when a permission arrives stays in the field, and the permission is asked", () => {
    r.listenIn(s1);
    r.speak();
    r.change(s1, (s) => asking(s, BASH));
    answer("sí, y borra build");
    expect(r.agent.calls).toEqual([]);
    expect(r.agent.sent).toEqual([]);
    expect(r.agent.drafts).toEqual(["s1: sí, y borra build"]);
    expect(r.synthesized.at(-1)).toBe("¿Permites Bash?");
    // A prompt from another device reaches the agent with the permission open: it is asked all the same.
    const w = r.engines.get("e1")!;
    w.chats.set("s1", w.chats.get("s1")!.upsertAll([F.user("m9", "s1", 2_000, "delivered", { voice: true })]));
    r.publish();
    r.hearPrompt();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("a dictation is not sent while Koe has the session's question, and voice listens again", () => {
    r.listenIn(s1);
    r.speak();
    r.change(s1, (s) => asking(s, { ...twoParts(), route: "koe" }));
    const sentTones = () => r.engine.sent("tone").filter((each) => each.tone === Tone.Sent).length;
    const before = sentTones();
    r.answerPhrase("y luego los tests");
    expect(r.agent.sent).toEqual([]);
    expect(r.agent.calls).toEqual([]);
    expect(r.agent.drafts).toEqual(["s1: y luego los tests"]);
    expect(r.synthesized).toEqual([]);
    expect(sentTones()).toBe(before);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    // Still asked: the next one is kept too.
    r.endTones();
    r.say("y el lint");
    expect(r.agent.sent).toEqual([]);
    expect(r.agent.drafts).toEqual(["s1: y luego los tests", "s1: y el lint"]);
    // Koe answered it: what is dictated goes again.
    r.endTones();
    r.change(s1, idle);
    r.say("y sube la rama");
    expect(r.agent.sent.map((each) => each.text)).toEqual(["y sube la rama"]);
  });

  it("what was being said on leaving a session is kept there while Koe has its question", () => {
    r.listenIn(s1);
    r.speak();
    r.change(s1, (s) => asking(s, { ...twoParts(), route: "koe" }));
    r.show(s2);
    r.answerPhrase("y luego los tests");
    expect(r.agent.sent).toEqual([]);
    expect(r.agent.drafts).toEqual(["s1: y luego los tests"]);
  });

  it("a dictation is kept too while the answer to a permission is on its way", () => {
    r.askPermission();
    r.say("no");
    r.endTones();
    r.say("y luego los tests");
    expect(r.agent.sent.map((each) => each.text)).toEqual(["borra build"]);
    expect(r.agent.drafts).toEqual(["s1: y luego los tests"]);
  });

  it("cancelling a dictation denies no permission the user has not heard", () => {
    r.listenIn(s1);
    r.speak();
    r.change(s1, (s) => asking(s, BASH));
    r.coordinator.cancel();
    r.drain();
    expect(r.agent.calls).toEqual([]);
    expect(r.synthesized.at(-1)).toBe("¿Permites Bash?");
    r.hearPrompt();
    r.say("no");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:deny"]);
    expect(r.agent.drafts).toEqual([]);
  });

  /** Voice on in s1, carried to s2, while s1 asks for a permission; then back to s1. */
  function returnToAPermission(): void {
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.change(s1, (s) => asking(s, BASH));
    expect(r.synthesized).toEqual([]);
    r.show(s1);
  }

  it("back in a session that waits for a permission it is read, and the first answer counts", () => {
    returnToAPermission();
    expect(r.synthesized).toEqual(["¿Permites Bash?"]);
    r.hearPrompt();
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("with the speaker muted the first answer counts too in a session that waits for a permission", () => {
    r.coordinator.toggleSpeakerMute();
    r.drain();
    returnToAPermission();
    expect(r.ui.state).toBe(VoiceState.AwaitingPermission);
    r.say("sí");
    expect(r.agent.calls).toEqual(["permission:s1:request-toolu_1:allow"]);
  });

  it("voice carried for the first time to a session that waits for a permission reads it, or takes it as seen when muted", () => {
    for (const muted of [false, true]) {
      r = new Rig();
      if (muted) r.coordinator.toggleSpeakerMute();
      r.change(s2, (s) => asking(s, BASH));
      r.listenIn(s1);
      r.show(s2);
      r.endTones();
      expect(r.synthesized).toEqual(muted ? [] : ["¿Permites Bash?"]);
      if (!muted) r.hearPrompt();
      expect(r.ui.state).toBe(VoiceState.AwaitingPermission);
      r.say("sí");
      expect(r.agent.calls).toEqual(["permission:s2:request-toolu_1:allow"]);
    }
  });

  it("while A is read, reply B and the turn's end queue behind it and A is never cut", () => {
    r.dictate(s1, "¿qué hay en el README?");
    r.reply(s1, "El README explica cómo compilar.");
    expect(r.synthesized).toEqual(["El README explica cómo compilar."]);
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);

    // B arrives while A sounds, and the turn ends.
    const w = r.engines.get("e1")!;
    w.chats.set("s1", w.chats.get("s1")!.upsertAll([F.assistant("b", "s1", ++r.ts, "También tiene tests.")]));
    r.change(s1, idle);
    expect(r.ui.state).toBe(VoiceState.Speaking);
    expect(r.engine.ttsOutput.stops).toBe(0);
    expect(r.engine.cancels).toBe(0);

    // A ends whole; B is read after it; only then the mic comes back.
    r.engine.ttsOutput.end(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    r.engine.ttsOutput.endAll();
    r.drain();
    expect(r.synthesized).toEqual(["El README explica cómo compilar.", "También tiene tests."]);
    expect(r.engine.ttsOutput.stops).toBe(0);
    expect(r.engine.ttsOutput.plays.every((p) => p.ended)).toBe(true);
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
  });

  // The order a real engine gives under load: B arrives after A went to the
  // voice engine but before A starts to sound, while its first sentence is still being synthesized. B still waits.
  it("a reply that arrives while A is still being synthesized, before it sounds, queues behind A and never cuts it", () => {
    r.dictate(s1, "¿qué hay en el README?");
    r.reply(s1, "El README explica cómo compilar.");
    expect(r.synthesized).toEqual(["El README explica cómo compilar."]);
    // A has not started to sound (no ttsStarted yet) when B arrives and the turn ends.
    const w = r.engines.get("e1")!;
    w.chats.set("s1", w.chats.get("s1")!.upsertAll([F.assistant("b", "s1", ++r.ts, "También tiene tests.")]));
    r.change(s1, idle);
    expect(r.engine.ttsOutput.stops).toBe(0);
    expect(r.engine.cancels).toBe(0);

    // A starts, sounds whole and ends; B only then; the mic comes back after both.
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    r.engine.ttsOutput.end(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    r.engine.ttsOutput.endAll();
    r.drain();
    expect(r.synthesized).toEqual(["El README explica cómo compilar.", "También tiene tests."]);
    expect(r.engine.ttsOutput.stops).toBe(0);
    expect(r.engine.ttsOutput.plays.every((p) => p.ended)).toBe(true);
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
  });

  it("cancel stops the agent of the session voice follows", () => {
    r.dictate(s1, "haz algo largo");
    r.coordinator.cancel();
    r.drain();
    expect(r.agent.calls).toEqual(["cancel:s1"]);
  });

  it("the agent of the session voice follows turns it off after the closing tone", async () => {
    r.listenIn(s1);
    expect(await r.endByAgent(s1)).toBe(true);
    expect(r.closingTones).toBe(1);
    // Still on while the tone sounds.
    expect(r.ui.running).toBe(true);
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.running).toBe(false);

    // Off now: nothing to close, and no tone.
    expect(await r.endByAgent(s1)).toBe(false);
    expect(r.closingTones).toBe(1);
  });

  it("the agent of another session than the one voice follows closes nothing", async () => {
    r.listenIn(s1);
    expect(await r.endByAgent(s2)).toBe(false);
    expect(r.closingTones).toBe(0);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);

    // Voice carried to the second session: the first one's agent no longer closes it.
    r.show(s2);
    r.endTones();
    expect(await r.endByAgent(s1)).toBe(false);
    expect(r.ui.running).toBe(true);
    expect(await r.endByAgent(s2)).toBe(true);
  });

  it("with the speaker muted the agent turns voice off, and the tone is asked muted", async () => {
    r.listenIn(s1);
    r.coordinator.toggleSpeakerMute();
    r.drain();
    expect(await r.endByAgent(s1)).toBe(true);
    // The crate silences it: the command says the speaker is muted, and its end comes at once.
    expect(r.engine.sent("tone").at(-1)).toMatchObject({ tone: Tone.ListeningClosed, speakerMuted: true });
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.Inactive);
  });

  it("muting discards speech in progress", () => {
    r.listenIn(s1);
    r.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
    r.engine.feed(phrase(20, 0));
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Capturing);
    r.coordinator.toggleMicMute();
    r.coordinator.toggleMicMute();
    r.drain();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    r.say("new");
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
    expect(r.agent.sent.map((message) => message.text)).toEqual(["new"]);
  });

  it("muting keeps a pending transcription as a draft", () => {
    r.listenIn(s1);
    r.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
    r.engine.feed(phrase());
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Transcribing);
    r.coordinator.toggleMicMute();
    r.coordinator.toggleMicMute();
    r.drain();
    r.engine.recognizer.sessions.at(-1)!.answer("old");
    r.drain();
    expect(r.agent.drafts).toEqual(["s1: old"]);
    r.endTones();;
    r.drain();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    r.say("new");
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
    expect(r.agent.sent.map((message) => message.text)).toEqual(["new"]);
  });

  it("mutes are global and reach the state", () => {
    r.listenIn(s1);
    r.coordinator.toggleMicMute();
    r.coordinator.toggleSpeakerMute();
    r.drain();
    expect(r.ui.micMuted).toBe(true);
    expect(r.ui.speakerMuted).toBe(true);
    r.show(s2);
    expect(r.ui.micMuted).toBe(true);
  });

  it("a session that closes takes voice with it", () => {
    r.listenIn(s1);
    r.change(s1, (s) => ({ ...s, status: "stopped" }));
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.session).toBeNull();
    expect(r.agent.kept.at(-1)).toEqual([]);
    expect(r.capturing).toBe(false);
  });

  it("voice starts once the other device lets go of it, and tells the others it is on", () => {
    r.handoffLink.connected = true;
    r.show(s1);
    r.coordinator.activate(s1);
    r.drain();
    expect(r.handoffLink.sent).toEqual([HandoffFrames.REQUEST]);
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.claiming).toBe(true);
    expect(VoiceUiState.isInitializing(r.ui)).toBe(true);

    r.handoffLink.receive(HandoffFrames.RESPONSE);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Initializing);
    expect(r.ui.claiming).toBe(false);
    expect(r.handoffLink.sent).toEqual([HandoffFrames.REQUEST, HandoffFrames.ACTIVE]);
  });

  it("with nobody answering, voice starts after 1,5 s, and turned off before, it never does", () => {
    r.handoffLink.connected = true;
    r.show(s1);
    r.coordinator.activate(s1);
    r.drain();
    r.timers.advanceBy(HANDOFF_WAIT_MS);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Initializing);

    r.coordinator.deactivate();
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    r.coordinator.activate(s1);
    r.coordinator.deactivate();
    r.drain();
    r.timers.advanceBy(HANDOFF_WAIT_MS);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.claiming).toBe(false);
  });

  it("another device that takes voice stops it here, in every session, and is answered", () => {
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.handoffLink.connected = true;

    r.handoffLink.receive(HandoffFrames.REQUEST);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.handoffLink.sent).toEqual([HandoffFrames.RESPONSE]);
    expect(r.agent.kept.at(-1)).toEqual([]);
    // s1, suspended when voice moved on, is off too: back there, voice stays off.
    r.show(s1);
    expect(r.ui.state).toBe(VoiceState.Inactive);
  });

  it("another device's safety net turns voice off", () => {
    r.listenIn(s1);
    r.handoffLink.receive(HandoffFrames.ACTIVE);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.capturing).toBe(false);
  });

  // The three service cases: Android starts a foreground service to keep the mic; the desktop app keeps it while it
  // runs, so what is checked is the same `running` that service follows.

  it("voice runs from when it goes on, while it is carried, and stops at the end", () => {
    expect(r.ui.running).toBe(false);
    r.listenIn(s1);
    expect(r.ui.running).toBe(true);
    expect(r.runningStarts).toBe(1);

    r.show(s2);
    r.endTones();
    expect(r.ui.running).toBe(true);
    expect(r.runningStarts).toBe(1);

    r.coordinator.deactivate();
    r.drain();
    expect(r.ui.running).toBe(false);
    expect(r.runningStarts).toBe(1);
  });

  it("voice runs as it is asked for, and a claim given up stops it", () => {
    r.handoffLink.connected = true;
    r.show(s1);
    r.coordinator.activate(s1);
    r.drain();
    expect(r.ui.claiming).toBe(true);
    expect(r.ui.running).toBe(true);
    expect(r.runningStarts).toBe(1);

    r.coordinator.deactivate();
    r.drain();
    expect(r.ui.running).toBe(false);
  });

  it("another device that takes voice stops it running", () => {
    r.listenIn(s1);
    r.handoffLink.receive(HandoffFrames.ACTIVE);
    r.drain();
    expect(r.ui.running).toBe(false);
  });
});

/*
 * The desktop's own cases (no Kotlin original): several engines at once, an engine that goes down or is removed, the
 * held replies' cap, the auto-read's exceptions and the app closing.
 */
describe("VoiceCoordinator with several engines", () => {
  let r: Rig;
  const e2s1 = sessionRef("e2", "s1");

  beforeEach(() => {
    r = new Rig();
    r.engines.set("e2", new World("s1"));
    r.publish();
  });

  afterEach(() => {
    r.coordinator.shutdown();
  });

  it("going to another session while the other devices are asked drops the claim: voice does not start, there nor here", () => {
    r.handoffLink.connected = true;
    r.show(s1);
    r.coordinator.activate(s1);
    r.drain();
    expect(r.ui.claiming).toBe(true);

    r.show(e2s1);
    expect(r.ui.claiming).toBe(false);
    r.handoffLink.receive(HandoffFrames.RESPONSE);
    r.drain();
    r.timers.advanceBy(HANDOFF_WAIT_MS);
    r.drain();
    expect(r.ui.session).toEqual(e2s1);
    expect(r.ui.state).toBe(VoiceState.Inactive);
    r.show(s1);
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.handoffLink.sent).toEqual([HandoffFrames.REQUEST]);
  });

  it("another device's request through one engine is answered through that engine, also with voice off", () => {
    r.handoffLink.connected = true;
    r.show(s1);
    r.handoffLink.receive(HandoffFrames.REQUEST, "e2");
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.handoffLink.sent).toEqual([HandoffFrames.RESPONSE]);
    expect(r.handoffLink.sentTo).toEqual(["e2"]);
  });

  it("the same session id on two engines is two sessions, each with its machine and its replies", () => {
    r.dictate(s1, "en el primero");
    // e2's s1 answers: not e1's reply, nothing is read.
    r.reply(e2s1, "Respuesta del segundo motor.");
    expect(r.synthesized).toEqual([]);
    r.reply(s1, "Respuesta del primer motor.");
    expect(r.synthesized).toEqual(["Respuesta del primer motor."]);
    r.endSpeech();
    r.change(s1, idle);
    r.endTones();

    // Voice carried to e2's s1: a machine of its own, started there; the phrase goes to that engine.
    r.show(e2s1);
    expect(r.ui.session).toEqual(e2s1);
    expect(r.ui.state).toBe(VoiceState.Initializing);
    r.endTones();
    r.timers.advanceBy(500);
    r.drain();
    // Its last reply, never heard, is read once on arrival.
    expect(r.synthesized.at(-1)).toBe("Respuesta del segundo motor.");
    r.endSpeech();
    r.endTones();
    r.say("en el segundo");
    expect(r.agent.sent.map((s) => [s.ref, s.text])).toEqual([
      [s1, "en el primero"],
      [e2s1, "en el segundo"],
    ]);
    expect(r.agent.kept.at(-1)).toEqual([e2s1]);
  });

  it("an engine removed with voice in one of its sessions takes voice with it; another engine's does not", () => {
    r.listenIn(s1);
    // Another engine removed: voice in e1 goes on.
    r.engines.delete("e2");
    r.publish();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.ui.session).toEqual(s1);

    r.engines.delete("e1");
    r.publish();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.session).toBeNull();
    expect(r.ui.running).toBe(false);
    expect(r.capturing).toBe(false);
  });

  it("a session removed with voice in it takes voice with it", () => {
    r.listenIn(s1);
    r.engines.get("e1")!.sessions.delete("s1");
    r.publish();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.session).toBeNull();
    expect(r.agent.kept.at(-1)).toEqual([]);
  });

  it("an engine down keeps voice listening and the phrase still goes; on its return a new reply is read once, never the old ones", () => {
    r.reply(s1, "Una respuesta de antes de la voz.");
    r.listenIn(s1);
    r.engines.get("e1")!.connected = false;
    r.publish();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.ui.session).toEqual(s1);
    expect(r.capturing).toBe(true);

    // The phrase goes to the dispatcher, whose send queue keeps it until the engine is back.
    r.say("¿sigues ahí?");
    expect(r.agent.sent.map((s) => s.text)).toEqual(["¿sigues ahí?"]);
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);

    // Back: the resync brings the turn and its reply, read once.
    r.engines.get("e1")!.connected = true;
    r.change(s1, working);
    r.reply(s1, "Sí, aquí estoy.");
    r.reply(s1, "Sí, aquí estoy.", `a${r.ts}`);
    expect(r.synthesized).toEqual(["Sí, aquí estoy."]);
    r.endSpeech();
    r.change(s1, idle);
    r.endTones();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.synthesized).toEqual(["Sí, aquí estoy."]);
  });

  it("an engine down is said in the bar while voice listens in its session, and no more once it is back", () => {
    r.listenIn(s1);
    expect(r.ui.engineDown).toBe(false);
    r.engines.get("e1")!.connected = false;
    r.publish();
    expect(r.ui.engineDown).toBe(true);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.ui.error).toBeNull();

    r.engines.get("e1")!.connected = true;
    r.publish();
    expect(r.ui.engineDown).toBe(false);
  });

  it("another engine down is not said in the bar of a session whose engine is connected", () => {
    r.listenIn(e2s1);
    r.engines.get("e1")!.connected = false;
    r.publish();
    expect(r.ui.engineDown).toBe(false);
    // Following a session of the engine down says it at once.
    r.show(s1);
    expect(r.ui.session).toEqual(s1);
    expect(r.ui.engineDown).toBe(true);
  });

  it("an engine down does not touch voice in another engine's session", () => {
    r.listenIn(e2s1);
    r.engines.get("e1")!.connected = false;
    r.publish();
    r.engines.delete("e1");
    r.publish();
    expect(r.ui.session).toEqual(e2s1);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
  });

  it("at most the last 30 replies are held while the user has the floor, and read after 2 s of quiet", () => {
    r.listenIn(s1);
    for (let i = 1; i <= 32; i++) r.reply(s1, `Respuesta ${i}.`);
    expect(r.synthesized).toEqual([]);
    r.timers.advanceBy(HELD_FLUSH_QUIET_MS);
    r.drain();
    r.endSpeech();
    const read = r.spokenSince(0);
    expect(read).not.toContain("Respuesta 1.");
    expect(read).not.toContain("Respuesta 2.");
    for (let i = 3; i <= 32; i++) expect(read).toContain(`Respuesta ${i}.`);
  });

  it("back in a session, its unheard reply is not read with the speaker muted", () => {
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.reply(s1, "No me leas.");
    r.coordinator.toggleSpeakerMute();
    r.drain();
    r.show(s1);
    r.endTones();
    r.timers.advanceBy(1_000);
    r.drain();
    expect(r.synthesized).toEqual([]);
  });

  it("back in a session, its unheard reply waits while the user dictates", () => {
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.reply(s1, "Luego.");
    r.show(s1);
    r.endTones();
    // The user starts speaking before the auto-read is due.
    r.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
    r.engine.feed(phrase(20, 0));
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Capturing);
    r.timers.advanceBy(500);
    r.drain();
    expect(r.synthesized).toEqual([]);
  });

  it("the app closing stops voice and lets the services go", () => {
    r.listenIn(s1);
    r.coordinator.shutdown();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.running).toBe(false);
    expect(r.engine.sent("shutdown")).toHaveLength(1);
    expect(r.agent.kept.at(-1)).toEqual([]);
    // Nothing after it is heard.
    r.reply(s1, "Tarde.");
    r.timers.advanceBy(HELD_FLUSH_QUIET_MS);
    r.drain();
    expect(r.synthesized).toEqual([]);
  });
});

/* The coordinator over the app's dispatcher and the fake engine: what the chat watch and the send queue really do. */
describe("VoiceCoordinator over the dispatcher", () => {
  it("the session with voice stays in chat.watch with no chat on screen, and lets it go when voice ends", async () => {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1)];
    const store = await storeRig(host);
    const ref = sessionRef("e1", KoeWire.S1);
    const clock = new FakeClock(1_000);
    const timers = new FakeTimerScheduler(clock);
    const voice = new ManualExecutor();
    const engine = new FakeVoiceEngine(clock);
    const coordinator = new VoiceCoordinator({
      client: store.client.state,
      agent: VoiceAgent.of(store.dispatcher),
      engine,
      routes: engine.routes,
      loop: voice,
      clock,
      timers,
      settings: () => SETTINGS,
      phrases: PHRASES,
      engineText: (text) => ENGINE_TEXT.engineText(text),
    });
    coordinator.start();
    const watched = () => host.callsOf(RpcMethods.ChatWatch).map((call) => call.paramsOf(RpcMethods.ChatWatch).sessionIds ?? []);
    try {
      // Nothing on screen (the window shows Settings): the dispatcher watches no chat.
      await store.dispatcher.watch([]);
      coordinator.show(ref);
      coordinator.activate(ref);
      voice.drain();
      engine.toneOutput.endAll();
      voice.drain();
      await settle();
      expect(coordinator.ui.value.state).toBe(VoiceState.ListeningReady);
      expect(watched().at(-1)).toEqual([KoeWire.S1]);

      // A reply that arrives with no chat on screen reaches voice (held while it listens, read after 2 s).
      store.session.emit(KoeWire.chat(KoeWire.assistantItem("a1", Date.now() + 1_000, "Te oigo.", { sessionId: KoeWire.S1 })));
      await settle();
      voice.drain();
      timers.advanceBy(HELD_FLUSH_QUIET_MS);
      voice.drain();
      expect(engine.synthesized).toEqual(["Te oigo."]);

      coordinator.deactivate();
      voice.drain();
      await settle();
      expect(watched().at(-1)).toEqual([]);
    } finally {
      coordinator.shutdown();
    }
  });

  it.each(["accepted", "rejected"])("a queued dictation is %s after reconnect and only a refusal speaks", async (outcome) => {
    const host = new FakeHost("e1");
    host.sessions = [F.session(KoeWire.S1)];
    const store = await storeRig(host);
    const ref = sessionRef("e1", KoeWire.S1);
    const clock = new FakeClock(1_000);
    const timers = new FakeTimerScheduler(clock);
    const voice = new ManualExecutor();
    const engine = new FakeVoiceEngine(clock);
    const coordinator = new VoiceCoordinator({
      client: store.client.state,
      agent: VoiceAgent.of(store.dispatcher),
      engine,
      routes: engine.routes,
      loop: voice,
      clock,
      timers,
      settings: () => SETTINGS,
      phrases: PHRASES,
      engineText: (text) => ENGINE_TEXT.engineText(text),
    });
    coordinator.start();
    try {
      coordinator.show(ref);
      coordinator.activate(ref);
      voice.drain();
      engine.toneOutput.endAll();
      voice.drain();
      await settle();

      store.link.drop();
      await settle();
      voice.drain();
      expect(coordinator.ui.value.state).toBe(VoiceState.ListeningReady);

      timers.advanceBy(SPEAKER_MARGIN_MS + 50);
      engine.feed(phrase());
      voice.drain();
      engine.recognizer.sessions.at(-1)!.answer("¿sigues ahí?");
      voice.drain();
      await settle();
      expect(host.callsOf(RpcMethods.SessionSend)).toEqual([]);
      expect(store.link.continuity.outbox.pending()).toHaveLength(1);

      voice.drain();
      timers.advanceBy(HELD_FLUSH_QUIET_MS);
      voice.drain();
      expect(engine.synthesized).toEqual([]);
      if (outcome === "rejected") {
        host.handlers.set(RpcMethods.SessionSend.name, () => {
          throw new FakeRpcError("conflict", "input", { detail: { code: "session_input_in_use", text: "input" } });
        });
      }
      // Back: the connection sends what its outbox kept (HostConnection does it on reopening; the fake link, by hand).
      const session = store.link.connect();
      store.link.continuity.outbox.flush(session);
      await settle();
      voice.drain();
      const sends = host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));
      expect(sends.map((send) => [send.text, send.voice])).toEqual([["¿sigues ahí?", { language: "es-ES" }]]);
      engine.toneOutput.endAll();
      voice.drain();
      timers.advanceBy(HELD_FLUSH_QUIET_MS);
      voice.drain();
      expect(engine.synthesized).toEqual(outcome === "rejected" ? ["No se ha enviado."] : []);
    } finally {
      coordinator.shutdown();
    }
  });
});

/*
 * The voice exchange with Koe over voice mode: the reporter follows the coordinator and the sessions, as in the app.
 * s1 is e1's Koe; s2 is another session.
 */
describe("VoiceCoordinator with the voice exchange with Koe", () => {
  let r: Rig;
  let reporter: VoiceExchangeReporter;
  /** What Koe's engine was told, as (session, active). */
  let sent: [string, string, boolean][];

  beforeEach(() => {
    r = new Rig();
    const e1 = r.engines.get("e1")!;
    e1.sessions.set("s1", F.session("s1", { koe: true }));
    r.publish();
    sent = [];
    reporter = new VoiceExchangeReporter({
      timers: r.timers,
      send: (ref, active) => {
        sent.push([ref.engineId, ref.sessionId, active]);
        return Promise.resolve();
      },
    });
    reporter.follow(r.coordinator.ui, r.client);
  });

  afterEach(() => {
    void reporter.close();
    r.coordinator.shutdown();
  });

  it("Koe's engine hears the exchange while voice is busy there, again every minute, and its end", async () => {
    r.listenIn(s1);
    await settle();
    // Starting up is busy; listening is not.
    expect(sent).toEqual([
      ["e1", "s1", true],
      ["e1", "s1", false],
    ]);

    // Capturing, transcribing and waiting for the agent are one exchange: moving between them sends nothing.
    r.say("¿cómo va el plan?");
    r.endTones();
    r.change(s1, working);
    await settle();
    expect(sent.slice(2)).toEqual([["e1", "s1", true]]);
    r.timers.advanceBy(VOICE_EXCHANGE_RENEWAL_MS);
    await settle();
    expect(sent.slice(2)).toEqual([
      ["e1", "s1", true],
      ["e1", "s1", true],
    ]);

    // The reply is read to its end, and voice listens again: the exchange ends.
    r.reply(s1, "El plan va por la tarea tres.");
    r.change(s1, idle);
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    r.endSpeech();
    r.endTones();
    await settle();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(sent.slice(2)).toEqual([
      ["e1", "s1", true],
      ["e1", "s1", true],
      ["e1", "s1", false],
    ]);
  });

  it("a session that is not Koe gets no call in a whole conversation", async () => {
    r.dictate(s2, "lee el README");
    r.timers.advanceBy(VOICE_EXCHANGE_RENEWAL_MS);
    r.reply(s2, "El README explica cómo compilar.");
    r.change(s2, idle);
    r.endSpeech();
    r.endTones();
    r.coordinator.deactivate();
    r.drain();
    await settle();
    expect(sent).toEqual([]);
  });

  it("voice going to another session, or off, ends the exchange with Koe", async () => {
    r.dictate(s1, "¿qué sesiones hay?");
    await settle();
    expect(sent.at(-1)).toEqual(["e1", "s1", true]);
    r.show(s2);
    await settle();
    expect(r.ui.session).toEqual(s2);
    expect(sent.at(-1)).toEqual(["e1", "s1", false]);

    r.show(s1);
    r.say("¿y ahora?");
    await settle();
    expect(sent.at(-1)).toEqual(["e1", "s1", true]);
    r.coordinator.deactivate();
    r.drain();
    await settle();
    expect(sent.at(-1)).toEqual(["e1", "s1", false]);
    expect(sent.filter(([, , active]) => active)).toHaveLength(sent.filter(([, , active]) => !active).length);
  });

  it("a background turn of Koe while its reply is read queues its answer, and the reading goes on", async () => {
    r.dictate(s1, "¿qué tal?");
    await settle();
    // Starting up, then the phrase: the exchange of the turn is the last `true`.
    expect(sent).toEqual([
      ["e1", "s1", true],
      ["e1", "s1", false],
      ["e1", "s1", true],
    ]);
    sent.length = 0;
    r.reply(s1, "Primera respuesta");
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    // The turn ends while it is read; the engine then types a notice into Koe: a background turn, with its answer.
    r.change(s1, idle);
    r.change(s1, (s) => ({ ...working(s), turnOrigin: "background" }));
    r.reply(s1, "Segunda respuesta");
    expect(r.ui.state).toBe(VoiceState.Speaking);
    expect(r.engine.ttsOutput.stops).toBe(0);
    expect(r.engine.sent("stopTts")).toEqual([]);
    await settle();
    // Still the same exchange: the reading keeps it.
    expect(sent).toEqual([]);

    r.change(s1, idle);
    r.endSpeech();
    expect(r.spokenSince(0)).toBe("Primera respuesta Segunda respuesta");
    expect(r.engine.ttsOutput.stops).toBe(0);
    expect(r.engine.sent("stopTts")).toEqual([]);
    r.endTones();
    await settle();
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(sent).toEqual([["e1", "s1", false]]);
  });

  it("the user's own prompt, from another device, still stops the reading", () => {
    r.dictate(s1, "¿qué tal?");
    r.reply(s1, "Primera respuesta");
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    const w = r.engines.get("e1")!;
    w.chats.set("s1", w.chats.get("s1")!.upsertAll([F.user("u9", "s1", ++r.ts, "delivered")]));
    r.publish();
    expect(r.ui.state).toBe(VoiceState.WaitingForAgent);
    expect(r.engine.sent("stopTts")).not.toEqual([]);
  });
});

describe("VoiceCoordinator with the settings of Settings › Conversation", () => {
  let r: Rig;
  let store: VoiceSettingsStore;

  beforeEach(() => {
    store = new VoiceSettingsStore(new F.MemoryStore());
    store.setVoiceLanguage(ES);
    store.setVoiceId("kokoro-em_alex");
    const reader = new VoiceSettingsReader(store.preferences, () => "en-US");
    r = new Rig((rig) => followingSettings(reader, rig.client, () => rig.coordinator.ui.value.session));
    const e1 = r.engines.get("e1")!;
    e1.sessions.set("s1", F.session("s1", { koe: true }));
    r.publish();
  });

  afterEach(() => {
    r.coordinator.shutdown();
  });

  it("a change of the speed, the voice, the silence or a volume applies from the next sentence, listening or tone, with no restart", () => {
    r.listenIn(s2);
    expect(r.engine.sent("load").map((load) => load.locale)).toEqual([ES]);
    expect(r.engine.sent("pipeline").at(-1)?.userSilenceSec).toBe(1.5);

    store.setSilence(2.5);
    store.setToneVolume("feedback", 0.3);
    store.setVoiceSpeed(1.4);
    store.setVoiceId("kokoro-ef_dora");
    r.say("lee el README");
    expect(r.engine.sent("pipeline").at(-1)?.userSilenceSec).toBe(2.5);
    expect(r.engine.sent("tone").at(-1)?.settings.feedbackVolume).toBe(0.3);
    r.endTones();
    r.change(s2, working);
    r.reply(s2, "El README explica cómo compilar.");
    r.change(s2, idle);
    expect(r.engine.sent("speak").at(-1)).toMatchObject({ locale: ES, voice: "kokoro-ef_dora", speed: 1.4 });
    // Voice went on all along: its services were loaded once.
    expect(r.engine.sent("load")).toHaveLength(1);
    expect(r.engine.sent("shutdown")).toEqual([]);
  });

  it("Koe speaks with Koe's voice and every other session with the general one", () => {
    store.setKoeVoiceId("kokoro-ef_dora");
    r.dictate(s1, "¿qué tal el plan?");
    r.reply(s1, "Va por la tarea tres.");
    r.change(s1, idle);
    expect(r.engine.sent("speak").at(-1)).toMatchObject({ text: "Va por la tarea tres.", voice: "kokoro-ef_dora" });
    r.endSpeech();
    r.endTones();

    r.show(s2);
    r.say("lee el README");
    r.endTones();
    r.change(s2, working);
    r.reply(s2, "El README explica cómo compilar.");
    r.change(s2, idle);
    expect(r.engine.sent("speak").at(-1)).toMatchObject({ text: "El README explica cómo compilar.", voice: "kokoro-em_alex" });
  });
});

/*
 * The desktop's own cases (no Kotlin original): what the bar says when the microphone or the headphones fail.
 */
describe("VoiceCoordinator when the microphone or the headphones fail", () => {
  let r: Rig;

  beforeEach(() => {
    r = new Rig(undefined, null, ENGINE_TEXT);
    r.publish();
  });

  afterEach(() => {
    r.coordinator.shutdown();
  });

  /** Turns voice on in `ref` and lets every step run, the capture's start included. */
  function activateIn(ref: SessionRef): void {
    r.show(ref);
    r.coordinator.activate(ref);
    for (let i = 0; i < 5; i++) {
      r.drain();
      r.endTones();
      r.timers.advanceBy(100);
    }
    r.drain();
  }

  it("the headphones going with «Parar al quitar los auriculares» on stop voice, and the bar says why", () => {
    r.listenIn(s1);
    r.coordinator.adapter.postRouteEvent(AudioRouteEvent.RouteDeviceLost(new Set(["buds"]), new Set()));
    r.drain();
    r.timers.advanceBy(2_500);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.running).toBe(false);
    expect(r.ui.error).toEqual(VoiceError.message(ENGINE_TEXT.headphonesLost()));
  });

  it("the headphones going with the setting off keep voice on the input left, and the bar says nothing", () => {
    r = new Rig(() => () => voiceAudioSettings(ES, { stopVoiceOnHeadphonesLost: false }));
    r.publish();
    r.listenIn(s1);
    r.coordinator.adapter.postRouteEvent(AudioRouteEvent.RouteDeviceLost(new Set(["buds"]), new Set()));
    r.drain();
    r.timers.advanceBy(2_500);
    r.drain();
    expect(r.ui.state).not.toBe(VoiceState.Inactive);
    expect(r.ui.error).toBeNull();
  });

  it("a microphone the system denies is said with its privacy settings on offer", () => {
    r.engine.failNextStart = { micHeld: false, code: "permission_denied" };
    activateIn(s1);
    expect(r.ui.state).toBe(VoiceState.Error);
    expect(r.ui.error).toEqual(VoiceError.message(ENGINE_TEXT.describe(VoiceAudioFailure.CaptureRefused("permission_denied")), "microphonePrivacy"));
  });

  it("no microphone at all (Linux without an input) is said without the privacy settings", () => {
    r.engine.failNextStart = { micHeld: false, code: "no_device" };
    activateIn(s1);
    expect(r.ui.state).toBe(VoiceState.Error);
    expect(r.ui.error).toEqual(VoiceError.message(ENGINE_TEXT.describe(VoiceAudioFailure.CaptureRefused("no_device"))));
  });

  it.runIf(process.platform === "linux")("losing the last input stops voice with the microphone message", () => {
    r.listenIn(s1);
    r.engine.failNextStart = { micHeld: false, code: "no_device" };
    r.coordinator.routeController.send(AudioRouteEvent.InputDeviceChanged);
    r.drain();
    r.timers.advanceBy(1_000);
    r.drain();
    r.timers.advanceBy(500);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Error);
    expect(r.ui.error).toEqual(VoiceError.message(ENGINE_TEXT.describe(VoiceAudioFailure.CaptureRefused("no_device"))));
  });

  // --- Settings › Conversation › «Comportamiento» ------------------------------------

  it("«Leer el último mensaje al volver» off: back in a session, its new reply is not read", () => {
    r.behavior = { ...VOICE_BEHAVIOR_DEFAULTS, autoReadLastMessage: false };
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.reply(s1, "Respuesta de la primera sesión.");
    r.drain();
    const spoken = r.synthesized.length;
    r.show(s1);
    r.endTones();
    r.timers.advanceBy(500);
    r.drain();
    expect(r.synthesized).toHaveLength(spoken);
  });

  it("«Traspaso de voz» off: voice starts without asking, says nothing, and another device does not stop it", () => {
    r.behavior = { ...VOICE_BEHAVIOR_DEFAULTS, voiceHandoff: false };
    r.handoffLink.connected = true;
    r.listenIn(s1);
    expect(r.ui.state).not.toBe(VoiceState.Inactive);
    expect(r.handoffLink.sent).toEqual([]);

    r.handoffLink.receive(HandoffFrames.ACTIVE);
    r.drain();
    expect(r.ui.state).not.toBe(VoiceState.Inactive);
    // A request is still answered, so the other device does not wait; voice stays on here.
    r.handoffLink.receive(HandoffFrames.REQUEST);
    r.drain();
    expect(r.ui.state).not.toBe(VoiceState.Inactive);
    expect(r.handoffLink.sent).toEqual([HandoffFrames.RESPONSE]);
  });

  it("turning on start at launch during use does not start voice", () => {
    r.behavior = { ...VOICE_BEHAVIOR_DEFAULTS, autoActivateVoice: true };
    r.show(s1);
    r.drain();
    expect(r.ui.running).toBe(false);
  });

  it("leaving before the restored session is ready cancels launch", () => {
    r.coordinator.shutdown();
    r = new Rig(undefined, s1);
    r.change(s1, session => ({ ...session, status: "starting" }));
    r.show(s1);
    r.show(s2);
    r.change(s1, session => ({ ...session, status: "running" }));
    r.show(s1);
    r.drain();
    expect(r.runningStarts).toBe(0);
  });

  it("starts once on the ready foreground session, then respects manual stop", () => {
    r.coordinator.shutdown();
    r = new Rig(undefined, s1);
    r.change(s1, session => ({ ...session, status: "starting" }));
    r.show(s1);
    r.drain();
    expect(r.ui.running).toBe(false);
    r.change(s1, session => ({ ...session, status: "running" }));
    r.drain();
    expect(r.runningStarts).toBe(1);
    r.endTones();
    r.coordinator.deactivate();
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
    r.show(s2);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Inactive);
  });
});

/** The session being read closes, or the user comes back to one with a new reply. */
describe("VoiceCoordinator: reading across sessions", () => {
  let r: Rig;

  beforeEach(() => {
    r = new Rig();
  });

  afterEach(() => {
    r.coordinator.shutdown();
  });

  const sounding = () => r.engine.ttsOutput.plays.filter((p) => !p.ended).length;
  const times = (text: string) => r.synthesized.filter((each) => each === text).length;

  /** Voice on in s1 and carried to s2, whose reply sounds with another queued. */
  function readInS2(): void {
    r.listenIn(s1);
    r.show(s2);
    r.endTones();
    r.say("hola");
    r.endTones();
    r.change(s2, working);
    r.reply(s2, "Primera de la segunda.");
    r.reply(s2, "Otra de la segunda.");
    r.engine.ttsOutput.start(r.engine.ttsOutput.plays.findIndex((p) => !p.ended));
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
  }

  /** Everything waiting is read to its end, and the quiet time of held replies passes. */
  function hearEverything(): void {
    for (let i = 0; i < 3; i++) {
      r.endSpeech();
      r.endTones();
      r.timers.advanceBy(3_000);
      r.drain();
    }
    r.endSpeech();
  }

  it("closing the only session with voice while its reply is read cuts the reading and ends voice", () => {
    r.dictate(s1, "hola");
    r.reply(s1, "Respuesta.");
    r.engine.ttsOutput.start(0);
    r.drain();
    expect(r.ui.state).toBe(VoiceState.Speaking);
    r.change(s1, (s) => ({ ...s, status: "stopped" }));
    expect(sounding()).toBe(0);
    expect(r.ui.state).toBe(VoiceState.Inactive);
    expect(r.ui.running).toBe(false);
  });

  it("closing the session being read cuts the reading and what waited behind it", () => {
    readInS2();
    r.change(s2, (s) => ({ ...s, status: "stopped" }));
    const spoken = r.synthesized.length;
    expect(sounding()).toBe(0);
    hearEverything();
    expect(r.synthesized).toHaveLength(spoken);
  });

  it("after the session being read closes voice is off, or listens in the session gone to", () => {
    readInS2();
    r.change(s2, (s) => ({ ...s, status: "stopped" }));
    r.show(s1);
    r.endTones();
    r.timers.advanceBy(3_000);
    r.drain();
    r.endTones();
    expect(r.ui.error).toBeNull();
    if (r.ui.state === VoiceState.Inactive) {
      expect(r.ui.running).toBe(false);
    } else {
      expect(r.ui.state).toBe(VoiceState.ListeningReady);
      expect(r.capturing).toBe(true);
    }
  });

  it("the same going to the other session before the engine says the close", () => {
    readInS2();
    r.show(s1);
    r.endTones();
    r.change(s2, (s) => ({ ...s, status: "stopped" }));
    expect(sounding()).toBe(0);
    expect(r.ui.state).toBe(VoiceState.ListeningReady);
    expect(r.capturing).toBe(true);
  });

  it("the reply that waited while another session was read is read once", () => {
    readInS2();
    r.reply(s1, "La que esperaba.");
    r.show(s1);
    r.endTones();
    hearEverything();
    expect(times("La que esperaba.")).toBe(1);
  });

  it("a reply that comes just after coming back is read once", () => {
    readInS2();
    // On its way when the user left s1: it came once they were in s2.
    r.reply(s1, "Antes de volver.");
    r.show(s1);
    r.endTones();
    r.timers.advanceBy(200);
    r.drain();
    r.reply(s1, "Nada más volver.");
    hearEverything();
    expect(times("Nada más volver.")).toBe(1);
  });

  it("a reply that comes just after coming back to a turn in course is read once", () => {
    readInS2();
    r.change(s1, working);
    r.reply(s1, "Antes de volver.");
    r.show(s1);
    r.timers.advanceBy(200);
    r.drain();
    r.reply(s1, "Nada más volver.");
    r.timers.advanceBy(300);
    r.drain();
    r.change(s1, idle);
    hearEverything();
    expect(times("Nada más volver.")).toBe(1);
  });

  it("two replies with different ids and the same text are both read", () => {
    readInS2();
    r.reply(s1, "Vale.");
    r.show(s1);
    r.endTones();
    r.timers.advanceBy(600);
    r.drain();
    hearEverything();
    expect(times("Vale.")).toBe(1);
    r.reply(s1, "Vale.");
    hearEverything();
    expect(times("Vale.")).toBe(2);
  });
});

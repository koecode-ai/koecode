// Voice mode against a real engine: the app's VoiceCoordinator over the app's KoeWire client, state and dispatcher, connected
// to a `koecode serve` of the real-engines harness (its own --data-dir and socket, the fake `claude` as the agent), with the real
// voice engine of koe-voice (koe-voice-bridge: Silero, Parakeet and the TTS) taking a WAV instead of the microphone.
// No microphone nor speaker is needed. Without Parakeet downloaded the whole file is skipped.

import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { CORE_PROTOCOL, EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, ProtocolRegistry, TransportDialer } from "@koe/koewire-client";
import { ClientDispatcher, type ClientState, ClientStore, hostOs, type SessionRef, sessionRef } from "@koe/state";
import { BridgeTransport, bridgeBinary } from "@koe/testing/bridge";
import { type RealEngine, type RealEngines, startEngines } from "@koe/testing/real";
import type { VoiceOptions } from "@koecode/koewire";
import { afterAll, beforeAll, describe, expect, it, onTestFailed } from "vitest";
import { LoopTimerScheduler, systemClock } from "../src/adapter/LoopTimers";
import { voiceAudioSettings } from "../src/adapter/VoiceAudioTypes";
import type { EngineCommand } from "../src/adapter/VoiceEngineProtocol";
import { MicrotaskVoiceLoop } from "../src/adapter/VoiceLoop";
import { SpokenAnswers } from "../src/answer/SpokenAnswers";
import { VoiceState } from "../src/fsm/VoiceState";
import { VoiceAgent } from "../src/mode/VoiceAgent";
import { VoiceCoordinator } from "../src/mode/VoiceCoordinator";
import { VoicePhrases } from "../src/mode/VoicePhrases";
import { composeDictation, readWav, trimmedToSpeech, WAV_RATE, writeWav } from "../testFixtures/adapter/ComposedWav";
import { ANDROID_VOICE_WAVS, hasModel, StdioVoiceEngine, voiceBridgeBinary } from "../testFixtures/adapter/StdioVoiceEngine";

const PARAKEET_DIR = "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8";
const withModels = hasModel(PARAKEET_DIR);

/** The fake agent's first reply in every session: what voice reads after the dictated prompt. */
const FIRST_REPLY = "Hecho. Ya está todo listo.";
/**
 * The second turn of a session: a long reply, and a few seconds later (usually while it sounds, though a slow TTS may
 * still be synthesizing its first sentence) another one. Several sentences, so that it lasts well over the pause.
 */
const LONG_REPLY =
  "He revisado los cambios del proyecto. Los tests pasan todos y el código compila sin avisos. " +
  "También he actualizado la documentación con los pasos nuevos. Queda pendiente subir la rama principal cuando quieras.";
const LATER_REPLY = "Una cosa más: la rama está lista.";
const LATER_REPLY_AFTER_MS = 3_000;
/** The prompt another client types for that second turn. */
const OTHER_CLIENT_PROMPT = "dame el resumen";

/** A turn of the fake `claude` (engine/internal/testutil/fakeclaude/script). */
const stop = { hook: "Stop", fields: { stop_hook_active: false } };
const FAKE_AGENT_SCRIPT = {
  turns: [
    [{ print: "\r\n● ok\r\n" }, { say: FIRST_REPLY }, stop],
    [{ print: "\r\n● ok\r\n" }, { say: LONG_REPLY }, { sleep_ms: LATER_REPLY_AFTER_MS }, { say: LATER_REPLY }, stop],
  ],
};

/** The voice context the engine gives the agent for a prompt dictated in Spanish (agenttext.VoiceModeContext). */
const SPANISH_VOICE_CONTEXT = "respond in spoken Spanish";

const SETTINGS = voiceAudioSettings("es-ES", { permissionPhrases: SpokenAnswers.vocabulary("es") });

interface WireSession {
  readonly id: string;
}

/** `chat.history` as the engine writes it (snake_case). */
interface WireHistory {
  readonly items: readonly { readonly id: string; readonly kind: string; readonly user?: { readonly text: string; readonly voice: boolean } }[];
  readonly has_more: boolean;
}

const protocol = new ProtocolRegistry([CORE_PROTOCOL]);
const describeClient = () => protocol.describe({ deviceName: "Vitest (real engine, voice)", appVersion: "0.0.0" });

let work = "";
let fakeAgentLog = "";
let voiceBinary = "";
let engines: RealEngines | undefined;
let A: RealEngine;
let bridge: BridgeTransport | undefined;
let connections: EngineConnections | undefined;
let client: ClientStore | undefined;
let dispatcher: ClientDispatcher;
const log: string[] = [];

beforeAll(async () => {
  if (!withModels) return;
  voiceBinary = voiceBridgeBinary();
  const binary = bridgeBinary();
  work = mkdtempSync(join(tmpdir(), "koe-voice-real-"));
  const script = join(work, "agent.json");
  writeFileSync(script, JSON.stringify(FAKE_AGENT_SCRIPT));
  fakeAgentLog = join(work, "agent.log");
  engines = await startEngines(1, { env: { ...process.env, FAKECLAUDE_SCRIPT: script, FAKECLAUDE_LOG: fakeAgentLog } });
  [A] = engines.engines as [RealEngine];
  const folder = join(engines.root, "projects", "voz");
  mkdirSync(folder, { recursive: true });
  await A.clientJson("project", "create", "voz", folder);

  bridge = BridgeTransport.start({ binary, deviceName: "Vitest (real engine, voice)" });
  const logger = (event: string, fields?: Record<string, unknown>) => void log.push(`${new Date().toISOString()} ${event} ${JSON.stringify(fields ?? {})}`);
  const registry = await EngineRegistry.load(new InMemoryEngineStore(), logger);
  registry.setOwnSocket(A.socket);
  connections = EngineConnections.create({ registry, dialer: new TransportDialer(bridge), client: describeClient, deviceRpc: protocol.deviceRpc.answer, logger });
  client = ClientStore.following(connections, registry, { logger, os: hostOs() });
  dispatcher = new ClientDispatcher(client, { logger });
  connections.start();
}, 15 * 60_000);

afterAll(async () => {
  connections?.stop();
  client?.close();
  await bridge?.stop();
  await engines?.cleanup();
  if (work !== "") rmSync(work, { recursive: true, force: true });
}, 60_000);

/**
 * Voice mode as the app starts it (`startVoiceMode`), over the test's client and the bridge playing `engine`'s WAV,
 * for the session `ref`.
 */
class VoiceRun {
  readonly ref: SessionRef;
  readonly engine: StdioVoiceEngine;
  readonly coordinator: VoiceCoordinator;
  /** The `session.send`s voice asked for, with their `voice`. */
  readonly sends: { readonly ref: SessionRef; readonly text: string; readonly voice: VoiceOptions }[] = [];
  /** The states of the active machine, as the bar sees them, without repeats. */
  readonly states: VoiceState[] = [];
  /** By reply text: how many events the voice engine had sent when the app's state first held that reply. */
  readonly arrivals = new Map<string, number>();
  /** By reply text: when the app's state first held it (`Date.now()`). */
  readonly arrivalTimes = new Map<string, number>();
  private readonly timers: LoopTimerScheduler;
  private readonly stopArrivals: () => void;

  constructor(ref: SessionRef, engine: StdioVoiceEngine) {
    this.ref = ref;
    this.engine = engine;
    const loop = new MicrotaskVoiceLoop((error) => {
      log.push(`voice loop failed: ${String(error)}`);
    });
    this.timers = new LoopTimerScheduler(loop);
    const phrases = new VoicePhrases({ voiceLocale: () => SETTINGS.locale, interfaceLanguage: () => "es" });
    const agent = VoiceAgent.of(dispatcher);
    this.coordinator = new VoiceCoordinator({
      client: client!.state,
      agent: {
        ...agent,
        send: (ref, text, voice) => {
          this.sends.push({ ref, text, voice });
          return agent.send(ref, text, voice);
        },
      },
      engine,
      loop,
      clock: systemClock,
      timers: this.timers,
      settings: () => SETTINGS,
      phrases,
      engineText: (text) => phrases.engineText(text),
    });
    this.coordinator.ui.subscribe((ui) => {
      if (this.states.at(-1) !== ui.state) this.states.push(ui.state);
    });
    this.stopArrivals = client!.state.subscribe((state) => {
      for (const entry of state.chat(ref).entries) {
        if (entry.kind === "assistant" && !this.arrivals.has(entry.text)) {
          this.arrivals.set(entry.text, engine.events.length);
          this.arrivalTimes.set(entry.text, Date.now());
        }
      }
    });
    this.coordinator.start();
  }

  get state(): VoiceState {
    return this.coordinator.ui.value.state;
  }

  /** The `speak` commands, in order. */
  get spoken(): Extract<EngineCommand, { cmd: "speak" }>[] {
    return this.engine.commands.filter((c): c is Extract<EngineCommand, { cmd: "speak" }> => c.cmd === "speak");
  }

  /** The index in the engine's events of `message`'s TTS start or end. */
  eventAt(kind: "ttsStarted" | "ttsFinished", message: number): number {
    return this.engine.events.findIndex((e) => e.event === kind && e.message === message);
  }

  async waitFor(what: string, condition: () => boolean, ms: number): Promise<void> {
    const deadline = Date.now() + ms;
    while (!condition()) {
      if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}: states ${this.states.map((s) => s.name).join(" → ")}`);
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
  }

  async close(): Promise<void> {
    this.coordinator.deactivate();
    await this.waitFor("voice off", () => this.state === VoiceState.Inactive, 10_000).catch(() => {});
    this.coordinator.shutdown();
    this.stopArrivals();
    this.timers.cancelAll();
    await this.engine.close();
  }

  showOnFailure(): void {
    onTestFailed(() => {
      console.log(`states: ${this.states.map((s) => s.name).join(" → ")}`);
      console.log(`sends: ${JSON.stringify(this.sends)}`);
      console.log(`bridge stderr:\n${this.engine.stderr.join("\n")}`);
      console.log(`engine events:\n${this.engine.events.filter((e) => e.event !== "level" && e.event !== "partial").map((e) => JSON.stringify(e).slice(0, 300)).join("\n")}`);
      console.log(`client log:\n${log.join("\n")}`);
      try {
        const lines = readFileSync(fakeAgentLog, "utf8").split("\n");
        console.log(`fake agent log:\n${lines.filter((line) => !line.includes("system-prompt-b64")).join("\n")}`);
      } catch {
        // No agent ran.
      }
    });
  }
}

/** A new session of the project, created by another client, once the app's state has it. */
async function newSession(name: string): Promise<SessionRef> {
  const session = await A.clientJson<WireSession>("session", "create", "voz", "--name", name);
  const ref = sessionRef(OWN_ENGINE_ID, session.id);
  await within(30_000, `session ${name} in the app`, (s) => s.engine(OWN_ENGINE_ID)?.status === "connected" && s.session(ref) !== undefined);
  return ref;
}

/** The user prompts of `ref` as another client reads them with `chat.history`. */
async function userItems(ref: SessionRef): Promise<{ readonly text: string; readonly voice: boolean }[]> {
  const page = await A.rpc<WireHistory>("chat.history", { session_id: ref.sessionId, limit: 200 });
  expect(page.has_more).toBe(false);
  return page.items.flatMap((item) => (item.kind === "user" && item.user !== undefined ? [item.user] : []));
}

/** How many prompts the fake agent got with the voice context of a Spanish dictation. */
function spanishVoicePrompts(): number {
  return readFileSync(fakeAgentLog, "utf8")
    .split("\n")
    .filter((line) => line.includes("hook UserPromptSubmit") && line.includes(SPANISH_VOICE_CONTEXT)).length;
}

/** Whether `part` is `whole` with some of its items left out, the rest in the same order. */
function isSubsequence(part: readonly string[], whole: readonly string[]): boolean {
  let at = 0;
  for (const item of whole) if (at < part.length && part[at] === item) at++;
  return at === part.length;
}

/** Lower case, no punctuation nor accents. */
function words(text: string): string[] {
  return text
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s]/gu, " ")
    .split(/\s+/)
    .filter((w) => w !== "");
}

describe.skipIf(!withModels)("voice mode against a real engine", () => {
  it(
    "a dictated prompt goes once with its language, its reply sounds to its end, voice listens again, and a later reply waits for the one that sounds",
    async () => {
      const ref = await newSession("voz-1");
      const run = new VoiceRun(ref, new StdioVoiceEngine(join(ANDROID_VOICE_WAVS, "p02_davefx.wav"), undefined, voiceBinary, { once: true }));
      run.showOnFailure();
      try {
        // The wave button under the session's chat.
        run.coordinator.show(ref);
        run.coordinator.activate(ref);

        // p02 is heard and goes as one dictated prompt; the fake agent answers and voice reads it to its real end.
        await run.waitFor("the first reply read", () => run.spoken.some((s) => s.text === FIRST_REPLY), 120_000);
        const first = run.spoken.find((s) => s.text === FIRST_REPLY)!;
        await run.waitFor("the first reply's end", () => run.eventAt("ttsFinished", first.message) >= 0, 30_000);
        await run.waitFor("listening again", () => run.state === VoiceState.ListeningReady, 15_000);

        expect(run.states.slice(0, 7)).toEqual([
          VoiceState.Inactive,
          VoiceState.Initializing,
          VoiceState.ListeningReady,
          VoiceState.Capturing,
          VoiceState.Transcribing,
          VoiceState.WaitingForAgent,
          VoiceState.Speaking,
        ]);
        expect(run.states.at(-1)).toBe(VoiceState.ListeningReady);
        expect(run.sends).toHaveLength(1);
        expect(run.sends[0]!.ref).toEqual(ref);
        expect(run.sends[0]!.voice).toEqual({ language: "es-ES" });
        // Parakeet spells «haz commit de» many ways with Piper's davefx voice («a committee», «hazmite»): the phrase is
        // the one said if it ends in «los cambios» and is about as long.
        const heard = words(run.sends[0]!.text);
        const expected = words("haz commit de los cambios");
        expect(heard.slice(-2)).toEqual(expected.slice(-2));
        expect(Math.abs(heard.length - expected.length)).toBeLessThanOrEqual(2);
        const ended = run.engine.events[run.eventAt("ttsFinished", first.message)]!;
        expect(ended).toMatchObject({ event: "ttsFinished", outcome: "Completed" });
        expect(run.eventAt("ttsStarted", first.message)).toBeLessThan(run.eventAt("ttsFinished", first.message));

        // The engine got it once, as a dictated prompt in Spanish: another client reads it with `voice: true`, and the
        // agent was told the user spoke Spanish.
        expect(await userItems(ref)).toEqual([expect.objectContaining({ text: run.sends[0]!.text, voice: true })]);
        expect(spanishVoicePrompts()).toBe(1);
        measured(`dictated «${run.sends[0]!.text}» with ${JSON.stringify(run.sends[0]!.voice)}; states ${run.states.map((st) => st.name).join(" → ")}`);

        // Another client asks for a second turn: a long reply, and another one while the first still sounds.
        await A.client("send", ref.sessionId, OTHER_CLIENT_PROMPT);
        await run.waitFor("the later reply read", () => run.spoken.some((s) => s.text === LATER_REPLY), 60_000);
        const long = run.spoken.find((s) => s.text === LONG_REPLY)!;
        const later = run.spoken.find((s) => s.text === LATER_REPLY)!;
        await run.waitFor("the later reply's end", () => run.eventAt("ttsFinished", later.message) >= 0, 60_000);
        await run.waitFor("listening again", () => run.state === VoiceState.ListeningReady, 15_000);

        // How long each step took, in ms from the long reply's arrival in the app.
        const t0 = run.arrivalTimes.get(LONG_REPLY)!;
        const at = (kind: "ttsStarted" | "ttsFinished", message: number) => run.engine.eventTimes[run.eventAt(kind, message)]! - t0;
        measured(
          `timeline from the long reply's arrival: its speak +${run.engine.commandTimes[run.engine.commands.indexOf(long)]! - t0} ms, ` +
            `its ttsStarted +${at("ttsStarted", long.message)} ms, the later reply's arrival +${run.arrivalTimes.get(LATER_REPLY)! - t0} ms, ` +
            `the long one's ttsFinished +${at("ttsFinished", long.message)} ms`,
        );

        // The long reply sounded to its end, nothing stopped it, and the later one sounded after it.
        const longStart = run.eventAt("ttsStarted", long.message);
        const longEnd = run.eventAt("ttsFinished", long.message);
        expect(longStart).toBeGreaterThanOrEqual(0);
        expect(run.engine.events[longEnd]).toMatchObject({ outcome: "Completed" });
        expect(run.eventAt("ttsStarted", later.message)).toBeGreaterThan(longEnd);
        expect(run.engine.events[run.eventAt("ttsFinished", later.message)]).toMatchObject({ outcome: "Completed" });
        const cut = run.engine.commands.slice(run.engine.commands.indexOf(long), run.engine.commands.indexOf(later));
        expect(cut.filter((c) => c.cmd === "stopTts")).toEqual([]);
        // The later reply reached the app before the long one ended, so it really had to wait for it. Whether that was
        // while the long one sounded or while its first sentence was still being synthesized depends on how fast the
        // TTS is on this machine (about 0.6 s alone, over 3 s with the check's other real tests beside it),
        // so it is reported, not asserted; the unit tests of VoiceCoordinatorTest pin both orders.
        const arrived = run.arrivals.get(LATER_REPLY)!;
        expect(arrived).toBeLessThanOrEqual(longEnd);
        measured(
          `long reply: TTS start at event ${longStart}, end at ${longEnd} (Completed); later reply in the app at event ${arrived} ` +
            `(${arrived > longStart ? "while the long one sounded" : "before the long one started to sound"}), its TTS start at ${run.eventAt("ttsStarted", later.message)}`,
        );

        // Still one dictated prompt: the other client's is typed.
        expect(run.sends).toHaveLength(1);
        expect(await userItems(ref)).toEqual([
          expect.objectContaining({ voice: true }),
          expect.objectContaining({ text: OTHER_CLIENT_PROMPT, voice: false }),
        ]);
        expect(spanishVoicePrompts()).toBe(1);
      } finally {
        await run.close();
      }
    },
    240_000,
  );

  it(
    "a dictation of two minutes with pauses of two seconds goes as one prompt, and its transcription does not fail on the time limit",
    async () => {
      const ref = await newSession("voz-2");
      // Android's phrases in turn: the opening ones with the short gaps of someone talking on, until 12 s of speech
      // (past the 10 s after which a dictation waits 3 s of silence); then a pause of 2 s to think after each phrase,
      // up to two minutes. The capture ends with 4 s of silence, over the 3 s that close a long dictation.
      const phrases = [
        { text: "haz commit de los cambios", samples: trimmedToSpeech(readWav(join(ANDROID_VOICE_WAVS, "p02_davefx.wav"))) },
        { text: "compila el proyecto y dime si hay errores", samples: trimmedToSpeech(readWav(join(ANDROID_VOICE_WAVS, "p13_davefx.wav"))) },
      ];
      const dictation = composeDictation(phrases, { openingSpeechSec: 12, openingPauseSec: 0.5, pauseSec: 2, totalSec: 120 });
      const wav = join(work, "dictation-2min.wav");
      writeWav(wav, dictation.samples);
      const seconds = dictation.samples.length / WAV_RATE;
      expect(seconds).toBeGreaterThanOrEqual(120);

      const promptsBefore = spanishVoicePrompts();
      const run = new VoiceRun(ref, new StdioVoiceEngine(wav, undefined, voiceBinary, { once: true, trailMs: 4_000 }));
      run.showOnFailure();
      try {
        run.coordinator.show(ref);
        run.coordinator.activate(ref);
        await run.waitFor("the reply to the dictation read", () => run.spoken.some((s) => s.text === FIRST_REPLY), seconds * 1_000 + 120_000);
        const reply = run.spoken.find((s) => s.text === FIRST_REPLY)!;
        await run.waitFor("the reply's end", () => run.eventAt("ttsFinished", reply.message) >= 0, 30_000);
        await run.waitFor("listening again", () => run.state === VoiceState.ListeningReady, 15_000);

        // One utterance, transcribed whole (no failure, no time limit), sent once with its language.
        expect(run.engine.events.filter((e) => e.event === "utterance")).toHaveLength(1);
        expect(run.engine.events.filter((e) => e.event === "result" && e.error !== null)).toEqual([]);
        expect(run.coordinator.ui.value.error).toBeNull();
        expect(run.states.filter((st) => st === VoiceState.Transcribing)).toHaveLength(1);
        expect(run.sends).toHaveLength(1);
        expect(run.sends[0]!.voice).toEqual({ language: "es-ES" });

        // Its text is the phrases in order, none repeated: «cambios» ends each p02 and «proyecto» is in each p13
        // (Parakeet spells «commit» several ways, so it is not counted). A lost or repeated piece of the chained decode
        // (25 s, several phrases) breaks the order or the count; Parakeet itself may drop one short phrase of the 30-odd
        // with Piper's davefx voice (one «haz commit de los cambios» between two p13), and no more.
        const heard = words(run.sends[0]!.text);
        const said = dictation.phrases.flatMap((p) => words(p.text));
        const marks = (list: readonly string[]) => list.filter((w) => w === "cambios" || w === "proyecto");
        expect(isSubsequence(marks(heard), marks(said)), `in «${run.sends[0]!.text}»`).toBe(true);
        expect(marks(said).length - marks(heard).length, `in «${run.sends[0]!.text}»`).toBeLessThanOrEqual(1);
        // Parakeet often makes one word of «haz commit de» («hazmite»): two words less in each p02.
        expect(heard.length).toBeGreaterThanOrEqual(said.length * 0.8);
        expect(heard.length).toBeLessThanOrEqual(said.length * 1.1);

        // The engine got one dictated prompt: another client reads it with `voice: true`.
        expect(await userItems(ref)).toEqual([expect.objectContaining({ text: run.sends[0]!.text, voice: true })]);
        expect(spanishVoicePrompts()).toBe(promptsBefore + 1);
        measured(
          `dictation of ${seconds.toFixed(1)} s (${dictation.speechSec.toFixed(1)} s of speech, ${dictation.phrases.length} phrases): ` +
            `one session.send of ${heard.length} words (${said.length} said); states ${run.states.map((st) => st.name).join(" → ")}`,
        );
      } finally {
        await run.close();
      }
    },
    420_000,
  );
});

/** A fact of the run, on the console as its evidence. */
function measured(line: string): void {
  log.push(line);
  console.info(`[real] ${line}`);
}

/** Waits until the app's state meets `condition`. */
async function within(ms: number, what: string, condition: (s: ClientState) => boolean): Promise<ClientState> {
  const deadline = Date.now() + ms;
  for (;;) {
    const state = client!.state.value;
    if (condition(state)) return state;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}


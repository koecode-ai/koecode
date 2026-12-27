import { PCM_SAMPLE_RATE } from "../../src/audio/PcmClip";
import type { AudioRoutePlatform } from "../../src/adapter/AudioRoutePlatform";
import { type RecognizerAvailability, toneSounds, type Tone } from "../../src/adapter/VoiceAudioTypes";
import {
  type EngineCommand,
  type EngineEvent,
  samplesFromBase64,
  samplesToBase64,
  type VoiceEngineConnection,
} from "../../src/adapter/VoiceEngineProtocol";
import type { AudioInputSelection } from "../../src/route/AudioRouteEffect";
import type { FakeClock } from "../time/FakeTimers";

/** A frame of the scripted capture: speech, audible quiet, or dead silence (`FakeVoiceAudio`'s frames). */
export type Frame = "speech" | "quiet" | "zeros";

/** The frames of one spoken phrase: `speech` frames, then enough quiet for the grace period to end. */
export function phrase(speech: number = 20, quiet: number = 60): Frame[] {
  return [...Array<Frame>(speech).fill("speech"), ...Array<Frame>(quiet).fill("quiet")];
}

/** The routes of the tests (`FakeRoutes` of `AudioFakes.kt`, without its source: the engine's). */
export class FakeRoutes implements AudioRoutePlatform {
  readonly preferred: AudioInputSelection[] = [];
  deactivations = 0;
  bluetoothIds: ReadonlySet<string> = new Set();
  onBluetooth = false;
  micPermission = true;
  /** Whether the route is taken for capture: a capture start takes it, {@link deactivateSession} gives it back. */
  holdsRoute = false;

  deactivateSession(): void {
    this.holdsRoute = false;
    this.deactivations++;
  }

  setPreferredInput(selection: AudioInputSelection): void {
    this.preferred.push(selection);
  }

  bluetoothInputIds(): ReadonlySet<string> {
    return this.bluetoothIds;
  }

  routeHasBluetooth(): boolean {
    return this.onBluetooth;
  }

  hasMicPermission(): boolean {
    return this.micPermission;
  }
}

/** The VAD the fake engine loads (`FakeDetector`). */
export class FakeDetector {
  closed = false;
}

/** One session of the {@link FakeRecognizer} (`FakeSession`). */
export class FakeSession {
  readonly locale: string;
  readonly phrases: readonly string[];
  private readonly chunks: Int16Array[] = [];
  finished = false;
  cancelled = false;
  private readonly answerTo: (text: string) => void;

  constructor(locale: string, phrases: readonly string[], answerTo: (text: string) => void) {
    this.locale = locale;
    this.phrases = phrases;
    this.answerTo = answerTo;
  }

  write(samples: Int16Array): void {
    this.chunks.push(samples);
  }

  get samples(): number {
    return this.chunks.reduce((n, c) => n + c.length, 0);
  }

  written(): number[] {
    return this.chunks.flatMap((c) => [...c]);
  }

  /** The recognizer answers (as from its own thread: the event is posted). */
  answer(text: string): void {
    this.answerTo(text);
  }
}

/** The recognizer inside the fake engine (`FakeRecognizer`): Parakeet, with the availability the test gives. */
export class FakeRecognizer {
  availability: RecognizerAvailability;
  readonly prepared: string[] = [];
  releases = 0;
  readonly sessions: FakeSession[] = [];
  /** Every session answers it as soon as it is finished. */
  answerOnFinish: string | null = null;
  /** While true, a load waits in `prepare` until {@link FakeVoiceEngine.finishPrepare}. */
  holdPrepare = false;

  constructor(availability: RecognizerAvailability) {
    this.availability = availability;
  }
}

/** A clip played on one of the fake outputs (`FakeOutput.Play`). */
export interface Play {
  readonly kind: string;
  readonly message?: number;
  readonly token?: number;
  ended: boolean;
  started: boolean;
  /** Played with barge-in armed: it leaves the gate open (the echo canceller takes it out). */
  readonly heardThrough?: boolean;
}

/** One of the engine's outputs: records the clips; the test starts and ends each (`FakeOutput`). */
export class FakeOutput {
  readonly plays: Play[] = [];
  stops = 0;
  pauses = 0;
  resumes = 0;
  private readonly engine: FakeVoiceEngine;

  constructor(engine: FakeVoiceEngine) {
    this.engine = engine;
  }

  get kinds(): string[] {
    return this.plays.map((p) => p.kind);
  }

  start(index: number): void {
    this.engine.started(this.plays[index]!);
  }

  end(index: number, completed: boolean = true): void {
    const play = this.plays[index]!;
    if (play.ended) return;
    if (completed && !play.started) this.engine.started(play);
    play.ended = true;
    this.engine.ended(play, completed);
  }

  /** Starts and ends every clip not ended yet. */
  endAll(): void {
    this.plays.forEach((_, i) => this.end(i));
  }
}

/** A capture run of the fake engine (Kotlin's `ScriptedSource`). */
export class ScriptedSource {
  readonly run: number;
  readonly allowBluetooth: boolean;
  ended = false;
  /** How many times a teardown asked it to unblock. */
  stops = 0;

  constructor(run: number, allowBluetooth: boolean) {
    this.run = run;
    this.allowBluetooth = allowBluetooth;
  }
}

/** The output's latency the fake outputs report, and the gate's speaker margin (the crate's `PlaybackGate`). */
export const FAKE_OUTPUT_LATENCY_MS = 20;
export const SPEAKER_MARGIN_MS = 150;

const SAMPLES_PER_FRAME = 512;
/** The frames of speech that make a barge-in: the pipeline's `BARGE_IN_SPEECH_MS`, 300 ms. */
export const BARGE_IN_FRAMES = Math.floor((300 * 16_000) / 1_000 / SAMPLES_PER_FRAME) + 1;

/**
 * The Rust half of the voice, faked at its protocol (`FakeVoiceAudio`'s services, as `koe-voice`'s `VoiceEngine` runs
 * them): it records every command, loads a {@link FakeDetector} and the {@link FakeRecognizer}, runs the capture runs
 * the test feeds frame by frame ({@link feed}) through a simple VAD (a speech frame starts an utterance, enough quiet
 * frames confirm it) over a gate deaf while the outputs play and for the latency plus the margin after, and plays the
 * TTS and the tones on two {@link FakeOutput}s the test ends by hand. Its events are emitted at once to the adapter,
 * which posts them to its voice loop. Its rules are the engine's; the engine's own tests check the real ones.
 */
export class FakeVoiceEngine implements VoiceEngineConnection {
  readonly commands: EngineCommand[] = [];
  readonly clock: FakeClock;
  readonly routes = new FakeRoutes();
  readonly detectors: FakeDetector[] = [];
  readonly recognizer: FakeRecognizer;
  readonly synthesized: string[] = [];
  cancels = 0;
  readonly ttsOutput: FakeOutput;
  readonly toneOutput: FakeOutput;
  readonly sources: ScriptedSource[] = [];
  /** A synthesis of this text fails (`FakeTtsEngine.failOn`). */
  failOn: string | null = null;
  /** The next capture fails to start (`FakeRoutes.failNextStart`): `micHeld` when another app holds the mic. */
  failNextStart: { readonly micHeld: boolean; readonly code?: string } | null = null;
  /** While true, a capture start waits until {@link releaseBegin} (a start caught mid-way). */
  holdBegin = false;
  /** The echo canceller learned the room (`EchoCanceller::is_warm`): barge-in can be armed. */
  echoReady = true;
  /**
   * How an event reaches the adapter: at once by default; `VoiceThreadTest` delivers each from a timer, as from the
   * engine's own threads.
   */
  deliver: (send: () => void) => void = (send) => send();

  private onEvent: ((event: EngineEvent) => void) | null = null;
  private generation = 0;
  private detector: FakeDetector | null = null;
  private loadedRecognizer = false;
  private pendingLoad: { generation: number; tag: number; fresh: FakeDetector | null; locale: string } | null = null;
  private currentRun = 0;
  private heldBegin: ScriptedSource | null = null;
  private pipeline = { listening: false, locale: "", phrases: [] as readonly string[], bargeIn: false };
  private utteranceIds = 0;
  private utterance: {
    id: number;
    session: FakeSession | null;
    samples: number[];
    quiet: number;
    /** Opened while watching, not told yet: its frames of speech so far. */
    held: number | null;
    /** Told as a barge-in: heard to its end with the VAD paused. */
    bargedIn: boolean;
  } | null = null;
  /** A message of the TTS is under way (from its start to an idle end). */
  private ttsSpeaking = false;
  /** `pauseTts` holds the TTS. */
  private ttsPaused = false;
  private gateResumeAtMs = 0;
  private readonly ttsQueue: number[] = [];

  constructor(clock: FakeClock, availability: RecognizerAvailability = { kind: "Ready" }) {
    this.clock = clock;
    this.recognizer = new FakeRecognizer(availability);
    this.ttsOutput = new FakeOutput(this);
    this.toneOutput = new FakeOutput(this);
  }

  subscribe(onEvent: (event: EngineEvent) => void): void {
    this.onEvent = onEvent;
  }

  /** The commands of a kind. */
  sent<K extends EngineCommand["cmd"]>(cmd: K): Extract<EngineCommand, { cmd: K }>[] {
    return this.commands.filter((c): c is Extract<EngineCommand, { cmd: K }> => c.cmd === cmd);
  }

  /** The source of the current capture run. */
  get source(): ScriptedSource {
    return this.sources[this.sources.length - 1]!;
  }

  get listening(): boolean {
    return this.pipeline.listening;
  }

  private emit(event: EngineEvent): void {
    const onEvent = this.onEvent;
    if (onEvent !== null) this.deliver(() => onEvent(event));
  }

  send(command: EngineCommand): void {
    this.commands.push(command);
    switch (command.cmd) {
      case "load":
        return this.load(command.generation, command.locale);
      case "stop":
        return this.stop(command.unload);
      case "pipeline":
        if (!command.listening && (this.pipeline.listening || (this.pipeline.bargeIn && !command.bargeIn))) this.discard();
        this.pipeline = { listening: command.listening, locale: command.locale, phrases: command.phrases, bargeIn: command.bargeIn };
        return;
      case "dropUtterance":
        return this.discard();
      case "captureStart":
        return this.captureStart(command.run, command.allowBluetooth);
      case "captureTeardown":
        return this.captureTeardown(command.run);
      case "transcribe":
        return this.transcribe(command.id, samplesFromBase64(command.samples), command.locale, command.phrases);
      case "speak":
        return this.speak(command.message, command.text);
      case "stopTts":
        return this.stopTts();
      case "pauseTts":
        this.ttsPaused = true;
        this.ttsOutput.pauses++;
        return;
      case "resumeTts":
        this.ttsPaused = false;
        this.ttsOutput.resumes++;
        return;
      case "tone":
        return this.tone(command.token, command.tone as Tone, command.settings, command.speakerMuted);
      case "deactivateSession":
        return this.routes.deactivateSession();
      case "setPreferredInput":
        this.routes.setPreferredInput(command.selection as AudioInputSelection);
        return;
      case "routes":
      case "shutdown":
        return;
    }
  }

  // Models

  private load(tag: number, locale: string): void {
    const generation = ++this.generation;
    let fresh: FakeDetector | null = null;
    if (this.detector === null) {
      fresh = new FakeDetector();
      this.detectors.push(fresh);
    }
    this.pendingLoad = { generation, tag, fresh, locale };
    if (!this.recognizer.holdPrepare) this.finishPrepare();
  }

  /** The recognizer's `prepare` returns: the load ends. */
  finishPrepare(): void {
    const load = this.pendingLoad;
    if (load === null) return;
    this.pendingLoad = null;
    const ready = this.recognizer.availability.kind === "Ready";
    if (ready) this.recognizer.prepared.push(load.locale);
    if (load.generation !== this.generation) {
      // Overtaken by a stop: what this load took is freed.
      if (load.fresh !== null) load.fresh.closed = true;
      if (ready) this.recognizer.releases++;
      return;
    }
    if (load.fresh !== null) this.detector = load.fresh;
    if (ready) this.loadedRecognizer = true;
    this.emit({
      event: "loaded",
      generation: load.tag,
      selection: ready
        ? { recognizer: "parakeet", resolution: { kind: "Use", recognizer: "parakeet", isFallback: false } }
        : { recognizer: null, resolution: { kind: "NoRecognizer", availability: { parakeet: this.recognizer.availability } } },
      failure: ready ? null : { code: "no_recognizer", detail: "" },
    });
  }

  private stop(unload: boolean): void {
    this.generation++;
    this.stopTts(false);
    this.pipeline = { ...this.pipeline, listening: false };
    if (!unload) return;
    if (this.detector !== null) this.detector.closed = true;
    this.detector = null;
    if (this.loadedRecognizer) this.recognizer.releases++;
    this.loadedRecognizer = false;
  }

  // Capture

  private captureStart(run: number, allowBluetooth: boolean): void {
    this.currentRun = run;
    if (this.detector === null) {
      this.emit({ event: "captureFailed", run, started: false, code: "no_vad", micHeld: false, serverLost: false });
      return;
    }
    const source = new ScriptedSource(run, allowBluetooth);
    if (this.holdBegin) {
      this.heldBegin = source;
      return;
    }
    this.begin(source);
  }

  /** The held capture start goes on (`holdBegin`'s latch counted down). */
  releaseBegin(): void {
    this.holdBegin = false;
    const source = this.heldBegin;
    this.heldBegin = null;
    if (source !== null) this.begin(source);
  }

  private begin(source: ScriptedSource): void {
    this.routes.holdsRoute = true;
    this.sources.push(source);
    if (this.currentRun !== source.run) {
      source.ended = true;
      this.emit({ event: "captureAbandoned", run: source.run });
      return;
    }
    const failure = this.failNextStart;
    this.failNextStart = null;
    if (failure !== null) {
      source.ended = true;
      this.emit({ event: "captureFailed", run: source.run, started: false, code: failure.code ?? (failure.micHeld ? "busy" : "failed"), micHeld: failure.micHeld, serverLost: false });
      return;
    }
    this.utterance = null;
    this.emit({ event: "captureStarted", run: source.run, routeHasBluetooth: this.routes.onBluetooth });
  }

  private captureTeardown(run: number): void {
    if (this.currentRun === run) this.currentRun = 0;
    const source = this.sources.find((s) => s.run === run && !s.ended);
    if (source !== undefined) {
      source.stops++;
      source.ended = true;
      this.discard();
    }
    if (this.heldBegin === null) this.emit({ event: "teardownCompleted", run });
  }

  /** The current run's next read fails: `serverLost` for a dead audio server. */
  fail(serverLost: boolean = false): void {
    const source = this.source;
    source.ended = true;
    this.discard();
    this.emit({ event: "captureFailed", run: source.run, started: true, code: serverLost ? "server_lost" : "failed", micHeld: false, serverLost });
  }

  /** Whether our own audio sounds or still drains (the crate's `PlaybackGate`). */
  get gatePaused(): boolean {
    const playing = [...this.ttsOutput.plays, ...this.toneOutput.plays].some((p) => !p.ended && p.heardThrough !== true);
    return playing || this.clock.nowMs() < this.gateResumeAtMs;
  }

  /** Delivers `frames` to the current run, as its capture thread would: the level, then the VAD and the segmenter. */
  feed(frames: readonly Frame[]): void {
    const source = this.source;
    if (source.ended || source.run !== this.currentRun) return;
    for (const frame of frames) {
      this.emit({ event: "level", level: frame === "zeros" ? 0 : 0.5, audible: frame !== "zeros" });
      this.process(frame);
    }
  }

  /** Barge-in armed: allowed, the VAD paused and the echo canceller ready (the engine's `barge_in_armed`). */
  private get bargeInArmed(): boolean {
    return this.pipeline.bargeIn && !this.pipeline.listening && this.echoReady;
  }

  /** Watching for the user talking over the TTS (the pipeline's `Hearing::Watching`). */
  private get watching(): boolean {
    return this.bargeInArmed && this.ttsSpeaking && !this.ttsPaused;
  }

  private process(frame: Frame): void {
    const heard = this.pipeline.listening || this.utterance?.bargedIn === true || this.watching;
    if (!heard || this.gatePaused) {
      this.discard();
      return;
    }
    const samples = Array<number>(SAMPLES_PER_FRAME).fill(frame === "speech" ? 1_000 : frame === "quiet" ? 3 : 0);
    if (this.utterance === null) {
      if (frame !== "speech") return;
      const id = ++this.utteranceIds;
      const session = this.loadedRecognizer ? this.openSession(id, this.pipeline.locale, this.pipeline.phrases) : null;
      const held = !this.pipeline.listening;
      this.utterance = { id, session, samples: [], quiet: 0, held: held ? 0 : null, bargedIn: false };
      if (!held) this.emit({ event: "speechStarted", run: this.currentRun, id });
    }
    const utterance = this.utterance;
    if (utterance.held !== null) {
      // Held: told once it is the user (BARGE_IN_FRAMES of speech in a row), else dropped untold as echo.
      if (frame !== "speech") {
        this.utterance = null;
        if (utterance.session !== null) utterance.session.cancelled = true;
        return;
      }
      utterance.held++;
      if (utterance.held >= BARGE_IN_FRAMES) {
        utterance.held = null;
        utterance.bargedIn = true;
        this.emit({ event: "bargedIn", run: this.currentRun, id: utterance.id });
      }
    }
    utterance.samples.push(...samples);
    utterance.session?.write(Int16Array.from(samples));
    utterance.quiet = frame === "speech" ? 0 : utterance.quiet + 1;
    if (utterance.quiet < 15) return;
    this.utterance = null;
    if (utterance.session !== null) {
      utterance.session.finished = true;
      if (this.recognizer.answerOnFinish !== null) utterance.session.answer(this.recognizer.answerOnFinish);
    }
    this.emit({
      event: "utterance",
      run: this.currentRun,
      id: utterance.id,
      streamed: utterance.session !== null,
      samples: samplesToBase64(Int16Array.from(utterance.samples)),
    });
  }

  private discard(): void {
    const utterance = this.utterance;
    this.utterance = null;
    if (utterance === null) return;
    if (utterance.session !== null) utterance.session.cancelled = true;
    this.emit({ event: "discarded", run: this.currentRun, id: utterance.id, reason: "stopped" });
  }

  private openSession(id: number, locale: string, phrases: readonly string[]): FakeSession {
    const session = new FakeSession(locale, phrases, (text) => this.emit({ event: "result", id, text, error: null }));
    this.recognizer.sessions.push(session);
    return session;
  }

  private transcribe(id: number, samples: Int16Array, locale: string, phrases: readonly string[]): void {
    const session = this.openSession(id, locale, phrases);
    session.write(samples);
    session.finished = true;
    if (samples.length === 0 && PCM_SAMPLE_RATE > 0) session.answer("");
  }

  // Speech and tones

  private speak(message: number, text: string): void {
    this.synthesized.push(text);
    if (text === this.failOn) {
      this.emit({ event: "ttsFinished", message, outcome: "Failed", error: `boom: ${text}`, idle: this.ttsQueue.length === 0 });
      return;
    }
    this.ttsQueue.push(message);
    this.ttsOutput.plays.push({ kind: "tts", message, ended: false, started: false, heardThrough: this.bargeInArmed });
  }

  private stopTts(emitCancel: boolean = true): void {
    if (emitCancel) this.cancels++;
    this.ttsOutput.stops++;
    this.ttsPaused = false;
    this.ttsSpeaking = false;
    const dropped = [...this.ttsQueue];
    this.ttsQueue.length = 0;
    for (const play of this.ttsOutput.plays) {
      if (!play.ended) {
        play.ended = true;
        this.drained();
      }
    }
    dropped.forEach((message, i) =>
      this.emit({ event: "ttsFinished", message, outcome: "Stopped", error: null, idle: i === dropped.length - 1 }),
    );
  }

  private tone(token: number, tone: Tone, settings: Parameters<typeof toneSounds>[1], speakerMuted: boolean): void {
    if (!toneSounds(tone, settings, speakerMuted)) {
      this.emit({ event: "toneEnded", token });
      return;
    }
    this.toneOutput.plays.push({ kind: `tone.${tone}`, token, ended: false, started: false });
  }

  /** A clip started sounding. */
  started(play: Play): void {
    if (play.started) return;
    play.started = true;
    if (play.message === undefined) return;
    this.ttsSpeaking = true;
    this.emit({ event: "ttsStarted", message: play.message });
  }

  /** A clip ended (completed, or stopped by the output). */
  ended(play: Play, completed: boolean): void {
    if (play.heardThrough !== true) this.drained();
    if (play.token !== undefined) {
      this.emit({ event: "toneEnded", token: play.token });
      return;
    }
    if (play.message === undefined) return;
    const index = this.ttsQueue.indexOf(play.message);
    if (index < 0) return;
    this.ttsQueue.splice(index, 1);
    if (this.ttsQueue.length === 0) this.ttsSpeaking = false;
    this.emit({
      event: "ttsFinished",
      message: play.message,
      outcome: completed ? "Completed" : "Interrupted",
      error: null,
      idle: this.ttsQueue.length === 0,
    });
  }

  private drained(): void {
    this.gateResumeAtMs = Math.max(this.gateResumeAtMs, this.clock.nowMs() + FAKE_OUTPUT_LATENCY_MS + SPEAKER_MARGIN_MS);
  }
}

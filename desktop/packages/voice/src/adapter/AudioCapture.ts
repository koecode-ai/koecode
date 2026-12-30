import { hostOs } from "@koe/state";
import type { AudioRouteController } from "../route/AudioRouteController";
import { AudioRouteEvent, AudioStartOrigin } from "../route/AudioRouteEvent";
import { AudioRouteState } from "../route/AudioRouteState";
import type { MonotonicClock } from "../time/MonotonicClock";
import type { TimerScheduler } from "../time/TimerScheduler";
import type { AudioRoutePlatform } from "./AudioRoutePlatform";
import type { VoiceAudioListener } from "./VoiceAudioTypes";
import type { EngineEvent, VoiceEngineConnection } from "./VoiceEngineProtocol";

/** Swift's watchdog period and its stale threshold. */
export const WATCHDOG_INTERVAL_MS = 5_000;
export const TAP_STALE_MS = 5_000;
/** Absolute silence before the watchdog suspects the permission or a muted mic. */
export const SILENT_MS = 10_000;
/** The watchdog's key on the shared TimerScheduler. */
export const WATCHDOG_KEY = "voiceAudio.watchdog";

/**
 * The adapter's capture (Swift's `SharedAudioCapture`): one capture run at a time in the engine, each with its own
 * number; the microphone's level for the meter; and the watchdog (Swift's `checkWatchdog`). The route machine drives
 * it ({@link start}, {@link teardown}). What a run reports reaches {@link onRunEvent} on the voice loop and goes to the
 * route machine, unless the run was torn down meanwhile. The frames themselves stay in the engine: it tells
 * the level about every 100 ms, and whether any sample was not zero.
 *
 * Android's `adapter/AudioCapture.kt`.
 */
export class AudioCapture {
  private readonly routeController: AudioRouteController;
  private readonly routes: AudioRoutePlatform;
  private readonly engine: VoiceEngineConnection;
  private readonly clock: MonotonicClock;
  private readonly timers: TimerScheduler;
  private readonly listener: VoiceAudioListener;
  private readonly onStartRefused: (code: string, micHeld: boolean) => void;

  /** The current run; a run's events count while it is the current one. 0: none. */
  private generation = 0;
  private lastFrameAtMs = 0;
  private lastAudibleAtMs = 0;
  private silenceSignaled = false;

  constructor(
    routeController: AudioRouteController,
    routes: AudioRoutePlatform,
    engine: VoiceEngineConnection,
    clock: MonotonicClock,
    timers: TimerScheduler,
    listener: VoiceAudioListener,
    onStartRefused: (code: string, micHeld: boolean) => void = () => {},
  ) {
    this.routeController = routeController;
    this.routes = routes;
    this.engine = engine;
    this.clock = clock;
    this.timers = timers;
    this.listener = listener;
    this.onStartRefused = onStartRefused;
  }

  /** Whether `run` is the current run. */
  isCurrent(run: number): boolean {
    return run === this.generation;
  }

  /** A new run (the engine fails it at once when the VAD did not load). */
  start(allowBluetooth: boolean): void {
    const run = ++this.generation;
    this.engine.send({ cmd: "captureStart", run, allowBluetooth });
  }

  /** Ends the run in progress; `TeardownCompleted` comes once the engine's capture thread is free of it. */
  teardown(): void {
    const run = this.generation;
    this.generation++;
    this.stopWatchdog();
    this.engine.send({ cmd: "captureTeardown", run });
  }

  /** An event of a capture run, on the voice loop. */
  onRunEvent(event: EngineEvent): void {
    switch (event.event) {
      case "captureStarted":
        if (!this.isCurrent(event.run)) return;
        this.lastFrameAtMs = this.clock.nowMs();
        this.lastAudibleAtMs = this.lastFrameAtMs;
        this.startWatchdog();
        this.routeController.send(AudioRouteEvent.StartSucceeded(event.routeHasBluetooth));
        return;
      case "captureFailed": {
        if (!this.isCurrent(event.run)) return;
        const routeEvent = !event.started
          ? AudioRouteEvent.StartFailed(event.micHeld)
          : event.serverLost
            ? AudioRouteEvent.MediaServicesReset
            : AudioRouteEvent.InputDeviceDied;
        const byUser = this.routeController.context.value.startOrigin === AudioStartOrigin.User;
        // On Linux the last input can become a speaker monitor. Retrying would replace the microphone
        // message with a generic recovery failure, or reopen capture after the microphone comes back.
        if (!byUser && !event.started && event.code === "no_device" && hostOs() === "linux") {
          this.routeController.send(AudioRouteEvent.StopRequested);
          this.onStartRefused(event.code, false);
          return;
        }
        this.routeController.send(routeEvent);
        // A start by the user the route machine gave up on without retrying (no microphone on Linux, one another app
        // holds): the machine only marks it, so the reason the engine gave is told.
        if (!event.started && byUser && this.routeController.state.value.kind === "Failed") this.onStartRefused(event.code, event.micHeld);
        return;
      }
      case "captureAbandoned":
        // Torn down while it took the route: a stop's DeactivateSession may have run before. Given back unless a new
        // run holds it.
        if (!this.routeController.state.value.isActive) this.routes.deactivateSession();
        return;
      case "teardownCompleted":
        this.routeController.send(AudioRouteEvent.TeardownCompleted);
        return;
      case "level":
        this.noteLevel(event.level, event.audible);
        return;
      default:
        return;
    }
  }

  /** The watchdog's clocks, and the level for the meter. An audible report means the mic hears something. */
  private noteLevel(level: number, audible: boolean): void {
    const now = this.clock.nowMs();
    this.lastFrameAtMs = now;
    this.listener.onInputLevel?.(level);
    if (!audible) return;
    this.lastAudibleAtMs = now;
    if (this.silenceSignaled) {
      this.silenceSignaled = false;
      this.listener.onHearingSilenceChanged?.(false);
    }
  }

  // The watchdog (Swift's `checkWatchdog`)

  private startWatchdog(): void {
    this.clearSilenceSignal();
    this.armWatchdog();
  }

  stopWatchdog(): void {
    this.timers.cancel(WATCHDOG_KEY);
    this.clearSilenceSignal();
  }

  private armWatchdog(): void {
    this.timers.schedule(WATCHDOG_KEY, WATCHDOG_INTERVAL_MS, () => this.checkWatchdog());
  }

  private clearSilenceSignal(): void {
    if (!this.silenceSignaled) return;
    this.silenceSignaled = false;
    this.listener.onHearingSilenceChanged?.(false);
  }

  /**
   * Only with capture stable: no level report for more than {@link TAP_STALE_MS} is a dead recorder (restart). Zeros
   * for more than {@link SILENT_MS} are a revoked permission (terminal) or, with the permission, a mic muted at the
   * source, which is only signalled: restarting does not fix it.
   */
  private checkWatchdog(): void {
    this.armWatchdog();
    if (this.routeController.state.value !== AudioRouteState.Capturing) return;
    const now = this.clock.nowMs();
    if (now - this.lastFrameAtMs > TAP_STALE_MS) {
      this.routeController.send(AudioRouteEvent.WatchdogTapStale);
      return;
    }
    if (now - this.lastAudibleAtMs <= SILENT_MS) return;
    if (!this.routes.hasMicPermission()) {
      this.routeController.send(AudioRouteEvent.MicPermissionRevoked);
      return;
    }
    if (!this.silenceSignaled) {
      this.silenceSignaled = true;
      this.listener.onHearingSilenceChanged?.(true);
    }
  }
}

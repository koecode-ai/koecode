import type { MonotonicClock } from "../time/MonotonicClock";
import type { TimerScheduler } from "../time/TimerScheduler";
import { PROCESSING_SILENCE_MS } from "./VoiceAudioTypes";

/** How often the processing pulses check the silence. */
export const PROCESSING_CHECK_MS = 2_000;

/** The pulses' key on the shared TimerScheduler. */
export const PROCESSING_FEEDBACK_KEY = "voiceAudio.processingFeedback";

/**
 * The processing pulses while the agent works (Swift's processing feedback timer): every {@link PROCESSING_CHECK_MS},
 * a `pulse` if nothing sounded for {@link PROCESSING_SILENCE_MS}. Speech, tones and the start of processing count as
 * sound ({@link noteSound}). Voice loop.
 *
 * Android's `adapter/ProcessingPulses.kt`.
 */
export class ProcessingPulses {
  private readonly clock: MonotonicClock;
  private readonly timers: TimerScheduler;
  private readonly canSound: () => boolean;
  private readonly speaking: () => boolean;
  private readonly pulse: () => void;
  private lastSoundAtMs = 0;
  private on = false;

  /**
   * @param canSound whether a pulse may sound now (voice enabled, speaker not muted).
   * @param speaking whether speech is queued or sounding (it counts as sound).
   */
  constructor(clock: MonotonicClock, timers: TimerScheduler, canSound: () => boolean, speaking: () => boolean, pulse: () => void) {
    this.clock = clock;
    this.timers = timers;
    this.canSound = canSound;
    this.speaking = speaking;
    this.pulse = pulse;
  }

  /** Something sounded now. */
  noteSound(): void {
    this.lastSoundAtMs = this.clock.nowMs();
  }

  start(): void {
    this.stop();
    this.noteSound();
    this.on = true;
    this.arm();
  }

  stop(): void {
    this.on = false;
    this.timers.cancel(PROCESSING_FEEDBACK_KEY);
  }

  private arm(): void {
    this.timers.schedule(PROCESSING_FEEDBACK_KEY, PROCESSING_CHECK_MS, () => this.check());
  }

  private check(): void {
    if (!this.on) return;
    this.arm();
    if (!this.canSound()) return;
    const now = this.clock.nowMs();
    if (this.speaking()) {
      this.lastSoundAtMs = now;
      return;
    }
    if (now - this.lastSoundAtMs >= PROCESSING_SILENCE_MS) {
      this.pulse();
      this.lastSoundAtMs = now;
    }
  }
}

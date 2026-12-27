import type { MonotonicClock } from "../time/MonotonicClock";
import type { TimerScheduler } from "../time/TimerScheduler";
import type { VoiceLoop } from "./VoiceLoop";

/** The clock of the app: the page's monotonic milliseconds. */
export const systemClock: MonotonicClock = { nowMs: () => performance.now() };

/**
 * The timers of the app: real timeouts whose `fire` runs as a task of the voice loop, so the controllers only ever
 * run there (Android's `HandlerTimerScheduler` on the voice thread).
 */
export class LoopTimerScheduler implements TimerScheduler {
  private readonly loop: VoiceLoop;
  private readonly pending = new Map<string, ReturnType<typeof setTimeout>>();

  constructor(loop: VoiceLoop) {
    this.loop = loop;
  }

  schedule(key: string, delayMs: number, fire: () => void): void {
    this.cancel(key);
    const handle = setTimeout(() => {
      this.loop.post(() => {
        if (this.pending.get(key) !== handle) return;
        this.pending.delete(key);
        fire();
      });
    }, Math.max(0, delayMs));
    this.pending.set(key, handle);
  }

  cancel(key: string): void {
    const handle = this.pending.get(key);
    if (handle === undefined) return;
    clearTimeout(handle);
    this.pending.delete(key);
  }

  cancelAll(): void {
    for (const handle of this.pending.values()) clearTimeout(handle);
    this.pending.clear();
  }
}

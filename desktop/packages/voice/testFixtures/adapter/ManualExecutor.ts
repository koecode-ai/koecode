import type { VoiceLoop } from "../../src/adapter/VoiceLoop";

/**
 * A voice loop the test drains by hand: posting queues, {@link drain} runs what was posted until nothing is left
 * (`ManualExecutor` of `TestDoubles.kt`).
 */
export class ManualExecutor implements VoiceLoop {
  private readonly tasks: Array<() => void> = [];

  /** How many tasks wait. */
  get pending(): number {
    return this.tasks.length;
  }

  post(task: () => void): void {
    this.tasks.push(task);
  }

  /** Runs the oldest task. */
  runNext(): void {
    this.tasks.shift()?.();
  }

  /** Runs tasks until none is left, also those posted meanwhile. */
  drain(): void {
    while (this.tasks.length > 0) this.runNext();
  }
}

/**
 * The single voice loop (Android's `koe-voice` thread): the controllers, the timers and the adapter live on it,
 * and every callback of the engine is posted to it before it becomes an event. One task at a time, in order; a task
 * posted from a task runs after it. A callback is never sent to a controller from inside one of its own transitions.
 */
export interface VoiceLoop {
  post(task: () => void): void;
}

/** The voice loop of the app: a FIFO drained on the microtask queue, so posting never runs a task in place. */
export class MicrotaskVoiceLoop implements VoiceLoop {
  private readonly tasks: Array<() => void> = [];
  private scheduled = false;
  private running = false;
  private readonly onError: (error: unknown) => void;

  constructor(onError: (error: unknown) => void = (error) => queueMicrotask(() => { throw error; })) {
    this.onError = onError;
  }

  /** Whether a task of this loop is running now (the tests check every transition happens inside one). */
  get isRunning(): boolean {
    return this.running;
  }

  post(task: () => void): void {
    this.tasks.push(task);
    if (this.scheduled) return;
    this.scheduled = true;
    queueMicrotask(() => this.drain());
  }

  private drain(): void {
    this.scheduled = false;
    for (let task = this.tasks.shift(); task; task = this.tasks.shift()) {
      this.running = true;
      try {
        task();
      } catch (error) {
        this.onError(error);
      } finally {
        this.running = false;
      }
    }
  }
}

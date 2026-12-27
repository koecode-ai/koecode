import { type ReadonlyState, StateValue } from "@koe/koewire-client";

/** A file with text the user typed and has not saved. */
export interface UnsavedFile {
  /** Its session's name; undefined when nothing says it. */
  readonly session: string | undefined;
  /** Its path on its engine. */
  readonly path: string;
}

/**
 * The unsaved files of every session, on screen or not: their text is only in the app's memory, so what closes the app
 * asks first ({@link mayClose}). One question at a time, which the window draws (`UnsavedDialog`); with nothing to draw
 * it ({@link canAsk}) the app closes without asking, so that it can always be closed.
 */
export class UnsavedFiles {
  /** What is unsaved now, told by the feature that keeps the texts. */
  readonly files = new StateValue<readonly UnsavedFile[]>([]);
  private readonly asking = new StateValue<readonly UnsavedFile[] | null>(null);
  /** What can draw the question now. */
  private askers = 0;
  private asked: { readonly answer: Promise<boolean>; readonly settle: (close: boolean) => void } | undefined;

  /** The files the question on screen is about, or null. */
  get question(): ReadonlyState<readonly UnsavedFile[] | null> {
    return this.asking;
  }

  /** Something that draws {@link question} is on screen, until the function returned is called. */
  canAsk(): () => void {
    this.askers++;
    let here = true;
    return () => {
      if (!here) return;
      here = false;
      this.askers--;
      // Nobody is left to answer it: the app stays open, and the next close does not wait.
      if (this.askers === 0) this.answer(false);
    };
  }

  /** Whether the app may close: at once with nothing unsaved or nothing to ask with, else what the user answers. */
  mayClose(): Promise<boolean> {
    if (this.asked !== undefined) return this.asked.answer;
    if (this.files.value.length === 0 || this.askers === 0) return Promise.resolve(true);
    let settle: (close: boolean) => void = () => {};
    const answer = new Promise<boolean>((resolve) => (settle = resolve));
    this.asked = { answer, settle };
    this.asking.set(this.files.value);
    return answer;
  }

  /** The user's answer: close and lose the changes, or stay. */
  answer(close: boolean): void {
    const asked = this.asked;
    this.asked = undefined;
    this.asking.set(null);
    asked?.settle(close);
  }
}

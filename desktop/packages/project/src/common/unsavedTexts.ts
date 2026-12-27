import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { SessionRef } from "@koe/state";

/** A file of a session with text typed and not saved. */
export interface UnsavedText {
  readonly ref: SessionRef;
  /** The file's absolute path on its engine. */
  readonly path: string;
}

/** The unsaved texts of a tab's memory, telling only the changes of which files they are. */
export class UnsavedTexts {
  private readonly mutable = new StateValue<readonly UnsavedText[]>([]);

  get all(): ReadonlyState<readonly UnsavedText[]> {
    return this.mutable;
  }

  set(texts: readonly UnsavedText[]): void {
    const now = this.mutable.value;
    if (texts.length === now.length && texts.every((text, i) => text.path === now[i]?.path && text.ref === now[i]?.ref)) return;
    this.mutable.set(texts);
  }
}

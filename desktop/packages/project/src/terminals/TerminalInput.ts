/*
 * What the user types and pastes in one terminal, in the order they did it. A paste takes a while (the clipboard is
 * read, an image goes to the engine), so what comes behind it waits. It belongs to the terminal, not to a view of it
 * (`Terminals.input`): a paste goes on when its view leaves, and what was typed behind it still arrives.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";

/** Images on their way to a terminal: whether they got there (the user is told why when they did not). */
export type SendImages = () => Promise<boolean>;

/** What a paste turned out to be: the bytes it types, or images. */
export type Paste = Uint8Array | SendImages;

export class TerminalInput {
  private readonly write: (bytes: Uint8Array) => boolean;
  private readonly waiting: (Uint8Array | Promise<Paste | undefined>)[] = [];
  private pasting = false;
  private readonly images = new StateValue(false);

  /** `write` says whether the terminal could take the bytes. */
  constructor(write: (bytes: Uint8Array) => boolean) {
    this.write = write;
  }

  /** Whether images are on their way to the terminal. */
  get pastingImages(): ReadonlyState<boolean> {
    return this.images;
  }

  type(bytes: Uint8Array): void {
    if (this.pasting) this.waiting.push(bytes);
    else this.write(bytes);
  }

  /** The user pasted: `paste`, being read already, takes its place in the order; undefined when it could not be read. */
  paste(paste: Promise<Paste | undefined>): void {
    this.waiting.push(paste);
    if (!this.pasting) void this.run();
  }

  /**
   * The terminal opened on another device: nothing that waits goes. An image already on its way brings the terminal back
   * when it arrives, so looking where it is open before each one is not enough.
   */
  openedElsewhere(): void {
    this.waiting.length = 0;
  }

  private async run(): Promise<void> {
    this.pasting = true;
    try {
      for (let next = this.waiting.shift(); next !== undefined; next = this.waiting.shift()) {
        if (!(await this.deliver(await next))) return;
      }
    } finally {
      // An Enter typed behind a paste that did not arrive would send the message without it: nothing behind it goes.
      this.waiting.length = 0;
      this.pasting = false;
      this.images.set(false);
    }
  }

  /** Whether `what` got to the terminal. */
  private async deliver(what: Paste | undefined): Promise<boolean> {
    if (what === undefined) return false;
    if (typeof what !== "function") return this.write(what);
    this.images.set(true);
    return what();
  }
}

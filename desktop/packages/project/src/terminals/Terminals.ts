import type { ClientStore, EngineStore } from "@koe/state";
import type { TerminalDriverInfo, TerminalFeed, TerminalFrame, TerminalKey } from "./TerminalFeed";
import { terminalKeyText } from "./TerminalFeed";
import { TerminalInput } from "./TerminalInput";
import { type OpenTerminalOptions, TerminalRegistry, type TerminalRegistryOptions } from "./TerminalRegistry";

/** A view painting a terminal: it gets every frame in order, and says when it painted it. */
export interface TerminalSink {
  /**
   * Paints `frame`. The next frame waits for what it returns (the emulator's write callback), so output the
   * screen has not painted counts against the terminal's cap instead of piling up in the emulator.
   */
  frame(frame: TerminalFrame): void | Promise<void>;
}

/** What a view does with the terminal it shows, shared with the other views of it; what the user types goes to {@link Terminals.input}. */
export interface TerminalHandle {
  readonly engineId: string;
  readonly key: TerminalKey;
  /** The last driver known (see `TerminalFeed.driver`). */
  readonly driver: TerminalDriverInfo | undefined;
  resize(cols: number, rows: number): void;
  drive(cols: number, rows: number): void;
  /** This view leaves; the last one to leave unsubscribes the terminal. */
  close(): void;
}

/**
 * The terminals of the app: a {@link TerminalRegistry} per engine of the client, and the
 * views of each terminal. Two views of the same terminal (the shell in the main and the secondary panel) share
 * one subscription: a view that joins opens the terminal again on the same connection (the engine replays its
 * buffer, every view resets and repaints it), and only the last one to leave unsubscribes. An engine that
 * leaves the registry takes its terminals with it: their frames end and nothing subscribes them again.
 *
 * Terminals are named by engine + key (`SessionRef` + slot, or engine + process id): the shell of `s-1` in one
 * engine is not the one of `s-1` in another.
 */
export class Terminals {
  private readonly client: ClientStore;
  private readonly options: TerminalRegistryOptions;
  private readonly registries = new Map<EngineStore, TerminalRegistry>();
  private readonly shares = new Map<string, Share>();
  private readonly inputs = new Map<string, TerminalInput>();
  private readonly stop: () => void;

  constructor(client: ClientStore, options: TerminalRegistryOptions = {}) {
    this.client = client;
    this.options = options;
    this.stop = client.engineStores.subscribe((stores) => this.follow(stores));
  }

  /** The registry of `engineId`'s terminals; undefined when the engine is not in the registry. */
  registry(engineId: string): TerminalRegistry | undefined {
    const store = this.client.store(engineId);
    if (store === undefined) return undefined;
    let registry = this.registries.get(store);
    if (registry === undefined) {
      registry = new TerminalRegistry(store, { ...this.options, onElsewhere: (key) => this.inputs.get(`${engineId}/${terminalKeyText(key)}`)?.openedElsewhere() });
      this.registries.set(store, registry);
    }
    return registry;
  }

  /**
   * `sink` shows terminal `key` of `engineId` at `cols`×`rows`; undefined when the engine is not in the
   * registry. The first view subscribes it; a later one opens it again so that it gets the buffer too.
   */
  attach(engineId: string, key: TerminalKey, sink: TerminalSink, cols: number, rows: number, options: OpenTerminalOptions = {}): TerminalHandle | undefined {
    const registry = this.registry(engineId);
    if (registry === undefined) return undefined;
    const id = `${engineId}/${terminalKeyText(key)}`;
    let share = this.shares.get(id);
    if (share === undefined || share.registry !== registry) {
      share = new Share(registry, key, () => this.shares.delete(id));
      this.shares.set(id, share);
    }
    return share.join(sink, cols, rows, options);
  }

  /** What the user types and pastes in terminal `key` of `engineId`, from any view of it. */
  input(engineId: string, key: TerminalKey): TerminalInput {
    const id = `${engineId}/${terminalKeyText(key)}`;
    let input = this.inputs.get(id);
    if (input === undefined) {
      input = new TerminalInput((bytes) => this.registry(engineId)?.type(key, bytes) ?? false);
      this.inputs.set(id, input);
    }
    return input;
  }

  /** How many views follow terminal `key` of `engineId` (for the tests and the diagnostics). */
  viewsOf(engineId: string, key: TerminalKey): number {
    return this.shares.get(`${engineId}/${terminalKeyText(key)}`)?.size ?? 0;
  }

  /** The app closes: every terminal ends. */
  close(): void {
    this.stop();
    this.follow([]);
  }

  private follow(stores: readonly EngineStore[]): void {
    for (const [store, registry] of [...this.registries]) {
      if (stores.includes(store)) continue;
      registry.endAll();
      this.registries.delete(store);
      for (const [id, share] of [...this.shares]) {
        if (share.registry !== registry) continue;
        share.end();
        this.shares.delete(id);
      }
    }
  }
}

/** One terminal and the views that show it, over one feed at a time. */
class Share {
  readonly registry: TerminalRegistry;
  private readonly key: TerminalKey;
  private readonly onEmpty: () => void;
  private readonly sinks = new Set<TerminalSink>();
  private feed: TerminalFeed | null = null;
  private pumping = false;

  constructor(registry: TerminalRegistry, key: TerminalKey, onEmpty: () => void) {
    this.registry = registry;
    this.key = key;
    this.onEmpty = onEmpty;
  }

  get size(): number {
    return this.sinks.size;
  }

  join(sink: TerminalSink, cols: number, rows: number, options: OpenTerminalOptions): TerminalHandle {
    this.sinks.add(sink);
    // A later view opens it again: the registry ends the feed before (no unsubscribe) and the engine replays
    // its buffer to this connection, which every view paints from scratch.
    this.feed = this.registry.open(this.key, cols, rows, options);
    void this.pump();
    let left = false;
    const current = (): TerminalFeed | null => (left ? null : this.feed);
    return {
      engineId: this.registry.engineId,
      key: this.key,
      get driver() {
        return current()?.driver;
      },
      resize: (cols, rows) => current()?.resize(cols, rows),
      drive: (cols, rows) => current()?.drive(cols, rows),
      close: () => {
        if (left) return;
        left = true;
        this.leave(sink);
      },
    };
  }

  /** The engine left: the feed's frames end and no view gets more. */
  end(): void {
    this.sinks.clear();
    this.feed?.close();
    this.feed = null;
  }

  private leave(sink: TerminalSink): void {
    this.sinks.delete(sink);
    if (this.sinks.size > 0) return;
    const feed = this.feed;
    this.feed = null;
    feed?.close();
    this.onEmpty();
  }

  /** Hands every frame of the current feed to every view, waiting for them; a new feed starts with `resubscribed`. */
  private async pump(): Promise<void> {
    if (this.pumping) return;
    this.pumping = true;
    try {
      let followed: TerminalFeed | null = null;
      for (;;) {
        const feed = this.feed;
        if (feed === null || feed === followed) return;
        if (followed !== null) await this.hand({ kind: "resubscribed" });
        followed = feed;
        for await (const frame of feed.frames) await this.hand(frame);
      }
    } finally {
      this.pumping = false;
    }
  }

  private async hand(frame: TerminalFrame): Promise<void> {
    await Promise.all([...this.sinks].map((sink) => sink.frame(frame)));
  }
}

const byClient = new WeakMap<ClientStore, Terminals>();

/** The app's {@link Terminals} over `client` (one per client). */
export function terminalsOf(client: ClientStore): Terminals {
  let terminals = byClient.get(client);
  if (terminals === undefined) {
    terminals = new Terminals(client);
    byClient.set(client, terminals);
  }
  return terminals;
}

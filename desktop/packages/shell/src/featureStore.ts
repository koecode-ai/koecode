import type { ConnectionLogger } from "@koe/koewire-client";
import type { FeatureStore, StoredValue } from "./feature";

/**
 * The text files of the app's data the stores are kept in (`@koe/platform` gives the real one, over the
 * app's data directory; the tests, {@link MemoryFiles}). Paths are relative, with `/`.
 */
export interface AppFiles {
  /** The file's text; null when it does not exist. */
  read(path: string): Promise<string | null>;
  /** Replaces the file atomically, creating its folder. */
  write(path: string, text: string): Promise<void>;
}

/** {@link AppFiles} in memory, for the tests. */
export class MemoryFiles implements AppFiles {
  readonly files = new Map<string, string>();
  /** How many times each path was written. */
  readonly writes = new Map<string, number>();

  constructor(files: Readonly<Record<string, string>> = {}) {
    for (const [path, text] of Object.entries(files)) this.files.set(path, text);
  }

  read(path: string): Promise<string | null> {
    return Promise.resolve(this.files.get(path) ?? null);
  }

  write(path: string, text: string): Promise<void> {
    this.files.set(path, text);
    this.writes.set(path, (this.writes.get(path) ?? 0) + 1);
    return Promise.resolve();
  }

  /** The JSON of `path`, parsed. */
  json(path: string): unknown {
    const text = this.files.get(path);
    return text === undefined ? undefined : JSON.parse(text);
  }
}

const FEATURE_ID = /^[a-z0-9][a-z0-9-]*$/;

/** Where the store of `featureId` is kept, relative to the app's data. */
export function featureStorePath(featureId: string): string {
  if (!FEATURE_ID.test(featureId)) throw new Error(`not a feature id: ${featureId}`);
  return `store/${featureId}.json`;
}

class JsonFeatureStore implements FeatureStore {
  private values: Record<string, StoredValue>;
  private readonly changed: () => void;
  private saved: Record<string, StoredValue>;
  private readonly listeners = new Set<(saved: boolean) => void>();

  constructor(values: Record<string, StoredValue>, changed: () => void) {
    this.saved = this.values = values;
    this.changed = changed;
  }

  get<T extends StoredValue>(key: string): T | undefined {
    return this.values[key] as T | undefined;
  }

  set(key: string, value: StoredValue): void {
    this.values = { ...this.values, [key]: value };
    this.changed();
  }

  delete(key: string): void {
    if (!(key in this.values)) return;
    const { [key]: _gone, ...rest } = this.values;
    this.values = rest;
    this.changed();
  }

  onSave(listener: (saved: boolean) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  async persist(files: AppFiles, path: string): Promise<void> {
    const pending = this.values;
    try {
      await files.write(path, this.snapshot());
    } catch (error) {
      // A newer change already queued another write. Never discard it for an older failure.
      if (pending === this.values && this.listeners.size) {
        this.values = this.saved;
        for (const listener of this.listeners) listener(false);
      }
      throw error;
    }
    this.saved = pending;
    if (pending === this.values) for (const listener of this.listeners) listener(true);
  }

  snapshot(): string {
    return `${JSON.stringify(this.values, null, 2)}\n`;
  }
}

/**
 * The persisted key-value store of each feature (`AppContext.store(featureId)`): one JSON file per feature,
 * `store/<featureId>.json`, so no feature sees or overwrites another's keys. Reading is synchronous (the
 * files are loaded by {@link open} before the window is painted); a change is written soon after, the
 * writes of one file one after another.
 */
export class FeatureStores {
  private readonly files: AppFiles;
  private readonly logger: ConnectionLogger;
  private readonly stores = new Map<string, JsonFeatureStore>();
  private readonly dirty = new Set<string>();
  private writing: Promise<void> = Promise.resolve();
  private scheduled = false;

  private constructor(files: AppFiles, logger: ConnectionLogger) {
    this.files = files;
    this.logger = logger;
  }

  /**
   * Loads the store of every feature of `featureIds`. A file that is not a JSON object starts empty (and is
   * logged): a damaged layout must not keep the app from opening.
   */
  static async open(files: AppFiles, featureIds: readonly string[], options: { logger?: ConnectionLogger } = {}): Promise<FeatureStores> {
    const stores = new FeatureStores(files, options.logger ?? (() => {}));
    await Promise.all(
      [...new Set(featureIds)].map(async (featureId) => {
        const path = featureStorePath(featureId);
        let values: Record<string, StoredValue> = {};
        try {
          const text = await files.read(path);
          if (text !== null) {
            const parsed: unknown = JSON.parse(text);
            if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) throw new Error("not a JSON object");
            values = parsed as Record<string, StoredValue>;
          }
        } catch (e) {
          stores.logger("feature_store_unreadable", { path, error: String(e) });
        }
        stores.stores.set(featureId, stores.make(featureId, values));
      }),
    );
    return stores;
  }

  /** The store of `featureId`. One that was not loaded by {@link open} starts empty. */
  store(featureId: string): FeatureStore {
    let store = this.stores.get(featureId);
    if (store === undefined) {
      featureStorePath(featureId);
      store = this.make(featureId, {});
      this.stores.set(featureId, store);
    }
    return store;
  }

  /** Resolves when every change so far is written. */
  async flush(): Promise<void> {
    this.write();
    await this.writing;
  }

  private make(featureId: string, values: Record<string, StoredValue>): JsonFeatureStore {
    return new JsonFeatureStore(values, () => {
      this.dirty.add(featureId);
      if (this.scheduled) return;
      this.scheduled = true;
      // Several changes in a row (a divider being dragged) are one write.
      queueMicrotask(() => this.write());
    });
  }

  private write(): void {
    this.scheduled = false;
    const ids = [...this.dirty];
    this.dirty.clear();
    for (const featureId of ids) {
      const store = this.stores.get(featureId);
      if (store === undefined) continue;
      const path = featureStorePath(featureId);
      this.writing = this.writing.then(async () => {
        try {
          await store.persist(this.files, path);
        } catch (e) {
          this.logger("feature_store_not_written", { path, error: String(e) });
        }
      });
    }
  }
}

/** Stores that are not kept anywhere, for tests that do not look at persistence. */
export function memoryStores(): Promise<FeatureStores> {
  return FeatureStores.open(new MemoryFiles(), []);
}

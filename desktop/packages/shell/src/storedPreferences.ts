/*
 * A few settings of this computer kept in one of the app's own stores (not the engine's): read once, changed one by
 * one, and a value equal to its default kept as no value. The notification preferences and voice mode's behaviour
 * are two of them.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { AppContext, FeatureStore, StoredValue } from "./feature";

/** The settings `T`, read and changed; each change is kept at once. */
export class StoredPreferences<T extends { readonly [K in keyof T]: StoredValue }> {
  private readonly store: FeatureStore;
  private readonly defaults: T;
  private readonly keys: Readonly<Record<keyof T, string>>;
  private readonly current: StateValue<T>;
  private readonly read: (store: FeatureStore) => T;

  /** `keys` names each setting in `store`; `read` gives the settings kept there, a missing or wrong one its default. */
  constructor(store: FeatureStore, defaults: T, keys: Readonly<Record<keyof T, string>>, read: (store: FeatureStore) => T) {
    this.store = store;
    this.read = read;
    this.defaults = defaults;
    this.keys = keys;
    this.current = new StateValue(read(store));
  }

  reload(): void {
    this.current.set(this.read(this.store));
  }

  get value(): T {
    return this.current.value;
  }

  get state(): ReadonlyState<T> {
    return this.current;
  }

  /** Changes some of them; a value equal to the default is kept as no value. */
  update(change: Partial<T>): void {
    const next = { ...this.current.value, ...change };
    for (const key of Object.keys(this.keys) as (keyof T)[]) {
      if (next[key] === this.defaults[key]) this.store.delete(this.keys[key]);
      else this.store.set(this.keys[key], next[key]);
    }
    this.current.set(next);
  }
}

/** `make(app)` once per app: the same value for every caller with the same app. */
export function onePerApp<V>(make: (app: Pick<AppContext, "client" | "store">) => V): (app: Pick<AppContext, "client" | "store">) => V {
  const byApp = new WeakMap<object, V>();
  return (app) => {
    let value = byApp.get(app.client);
    if (value === undefined) {
      value = make(app);
      byApp.set(app.client, value);
    }
    return value;
  };
}

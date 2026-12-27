/*
 * «Evitar el reposo» (Settings › General › System): the mode chosen, kept in this feature's store («Nunca» by
 * default, kept as no value), and held by the platform's core while the app runs, also in the tray. The core lets it
 * go on «Nunca» and when the app quits.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { AppContext, FeatureStore } from "@koe/shell";
import { Distribution, type DistributionApi, SLEEP_PREVENTIONS, type SleepPrevention } from "./distribution";

/** The key in the distribution feature's store. */
export const SLEEP_PREVENTION_KEY = "sleepPrevention";

export interface SleepPreventionState {
  readonly mode: SleepPrevention;
  /** The system refused the last mode (English, as the core said it); null otherwise. */
  readonly error: string | null;
}

function modeOf(value: unknown): SleepPrevention {
  return SLEEP_PREVENTIONS.find((mode) => mode === value) ?? "never";
}

/** The mode chosen and its hold. */
export class SleepPreventionSetting {
  private readonly store: FeatureStore;
  private readonly api: () => DistributionApi;
  private readonly current: StateValue<SleepPreventionState>;

  constructor(store: FeatureStore, api: () => DistributionApi = () => Distribution.current) {
    this.store = store;
    this.api = api;
    this.current = new StateValue<SleepPreventionState>({ mode: modeOf(store.get(SLEEP_PREVENTION_KEY)), error: null });
  }

  get state(): ReadonlyState<SleepPreventionState> {
    return this.current;
  }

  /** The modes this system can hold (only «Nunca» where it holds none). */
  async modes(): Promise<readonly SleepPrevention[]> {
    return (await this.api().sleepModes?.()) ?? ["never"];
  }

  /** At launch: the mode kept is held again (nothing for «Nunca»). */
  async apply(): Promise<void> {
    const { mode } = this.current.value;
    if (mode !== "never") await this.hold(mode);
  }

  /** Chooses `mode`: kept and held at once. A mode the system refuses goes back to «Nunca», with the error. */
  async choose(mode: SleepPrevention): Promise<void> {
    this.keep(mode, null);
    await this.hold(mode);
  }

  private async hold(mode: SleepPrevention): Promise<void> {
    try {
      await this.api().setSleepPrevention?.(mode);
    } catch (error) {
      if (this.current.value.mode === mode) this.keep("never", error instanceof Error ? error.message : String(error));
    }
  }

  private keep(mode: SleepPrevention, error: string | null): void {
    if (mode === "never") this.store.delete(SLEEP_PREVENTION_KEY);
    else this.store.set(SLEEP_PREVENTION_KEY, mode);
    this.current.set({ mode, error });
  }
}

const byApp = new WeakMap<object, SleepPreventionSetting>();

/** The «Evitar el reposo» of `app`: one per app, in the distribution feature's store. */
export function sleepPreventionOf(app: Pick<AppContext, "client" | "store">): SleepPreventionSetting {
  let setting = byApp.get(app.client);
  if (setting === undefined) {
    setting = new SleepPreventionSetting(app.store("distribution"));
    byApp.set(app.client, setting);
  }
  return setting;
}

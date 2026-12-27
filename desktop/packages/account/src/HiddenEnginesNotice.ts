/*
 * The notice of engines out of view (the Mac's `ProEngines.hiddenNotice` and
 * `MacRegistry.hiddenEnginesNotice`): without Pro the app shows the own engine only, and the paired engines it hides
 * stay paired. Whenever one is hidden that the app has not told of, whatever hid it (Pro ended, signing out, engines
 * paired before the lock), one notice says so, until «OK». The one place that decides when; which engines are hidden
 * is the registry's (`EngineRegistry.shownOf`, `hiddenOf`). What it told of, and a notice not yet dismissed, are kept in the
 * account feature's store, apart from the account record, which exists only while signed in.
 */
import { type EngineEntry, EngineRegistry, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { FeatureStore } from "@koe/shell";
import type { ProState } from "./ProProof";

/** Whether the account allows several engines at once: the one input of the engine lock (`EngineRegistry.allowSeveral`). */
export function allowsSeveralEngines(state: ProState): boolean {
  return state === "pro";
}

/** The ids of the paired engines `entries` leaves out of view in `state`, in the registry's order. */
export function hiddenEngineIds(entries: readonly EngineEntry[], state: ProState): string[] {
  return EngineRegistry.hiddenOf(entries, EngineRegistry.shownOf(entries, allowsSeveralEngines(state))).map((engine) => engine.id);
}

/**
 * The rule: shown whenever an engine is hidden that is not among `told` (the engines told of while they stayed hidden).
 * An engine back in view leaves `told`, so hiding it again tells again. `unreachable` and `clock_wrong` say nothing
 * about the subscription: they hide the engines but change nothing here. The new `told`, and whether to show it.
 */
export function hiddenNotice(told: readonly string[], hidden: readonly string[], state: ProState): { told: string[]; notice: boolean } {
  if (state === "unreachable" || state === "clock_wrong") return { told: [...told], notice: false };
  const known = new Set(told);
  if (hidden.every((id) => known.has(id))) return { told: told.filter((id) => hidden.includes(id)), notice: false };
  return { told: [...hidden], notice: true };
}

const TOLD_KEY = "hidden_engines_told";
const NOTICE_KEY = "hidden_engines_notice";

export interface HiddenEnginesNoticeOptions {
  /** The account's Pro state. */
  readonly state: ReadonlyState<ProState>;
  /** Every engine of the registry (`EngineRegistry.entries`). */
  readonly entries: ReadonlyState<readonly EngineEntry[]>;
  /** The account feature's store. */
  readonly store: FeatureStore;
}

export class HiddenEnginesNotice {
  private readonly options: HiddenEnginesNoticeOptions;

  namesAfterSignOut(): string[] {
    const entries = this.options.entries.value;
    const hidden = hiddenEngineIds(entries, "signed_out");
    return entries.flatMap(e => e.kind === "remote" && hidden.includes(e.id) ? [e.name] : []);
  }
  private readonly pending: StateValue<boolean>;

  constructor(options: HiddenEnginesNoticeOptions) {
    this.options = options;
    // A notice not dismissed before the app quit is there again at once.
    this.pending = new StateValue(options.store.get<boolean>(NOTICE_KEY) === true);
  }

  /** Whether the notice is shown. */
  get notice(): ReadonlyState<boolean> {
    return this.pending;
  }

  /**
   * Follows the state and the engines from now on: called once the account has read its record, so that the state
   * it starts from before (signed out) is never taken for the account's. The function returned stops it.
   */
  start(): () => void {
    const stops = [this.options.state.subscribe(() => this.decide()), this.options.entries.subscribe(() => this.decide())];
    this.decide();
    return () => {
      for (const stop of stops) stop();
    };
  }

  /** «OK»: dismissed for good; the engines told of stay told of. */
  dismiss(): void {
    this.options.store.delete(NOTICE_KEY);
    this.pending.set(false);
  }

  private decide(): void {
    const { state, entries, store } = this.options;
    const told = store.get<string[]>(TOLD_KEY) ?? [];
    const decided = hiddenNotice(told, hiddenEngineIds(entries.value, state.value), state.value);
    if (decided.told.length !== told.length || decided.told.some((id, i) => id !== told[i])) store.set(TOLD_KEY, decided.told);
    if (decided.notice) {
      store.set(NOTICE_KEY, true);
      this.pending.set(true);
    } else if (state.value === "pro" && this.pending.value) {
      // Every engine is back in view: nothing left to tell.
      this.dismiss();
    }
  }
}

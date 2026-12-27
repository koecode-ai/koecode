/*
 * The user's four alert switches: the engine's, never the app's. Each engine keeps
 * them for every client and device (`alert.settings`, followed by `alert.settings_changed`) and decides with them
 * what sounds; the app only shows them and sends a change (`alert.update_settings`). Nothing is kept in the app's own
 * store.
 *
 * With several engines the latest change wins: each value carries when it was last changed, and the app brings every
 * engine that has an older one the latest (with its `at`, so an engine never takes back an older value). The engines
 * then tell it, and every screen follows.
 */
import type { EngineId } from "@koe/koewire-client";
import type { AppContext } from "@koe/shell";
import type { ClientDispatcher, ClientState, ClientStore, EngineView, HeldListKind } from "@koe/state";
import { type AlertSettings, type AlertSettingsParams, type AlertSettingsResult, type AlertUpdateSettingsParams, RpcMethods } from "@koecode/koewire";
import { HeldListKeeper } from "../agents/agentSettingsKeeper";

/** The engine's switches, as a held value of its state: `alert.settings`, replaced whole by `alert.settings_changed`. */
export const ALERT_SETTINGS: HeldListKind<null, AlertSettingsParams, AlertSettingsResult, AlertSettings> = {
  id: "alert.settings",
  method: RpcMethods.AlertSettings,
  keyOf: () => "",
  params: () => ({}),
  fromResult: (result) => result.settings,
  reduce: (_settings, frame) => (frame.message.type === "alert.settings_changed" ? frame.message.settings : null),
};

/** The four switches. */
export type AlertSwitch = "needsYou" | "planFinished" | "koeMessage" | "turnEnded";
export const ALERT_SWITCHES: readonly AlertSwitch[] = ["needsYou", "planFinished", "koeMessage", "turnEnded"];

/** One switch: its value and when it was last changed (undefined: never, it is the engine's default). */
export interface SwitchValue {
  readonly on: boolean;
  readonly at: number | undefined;
}

function valueOf(settings: AlertSettings, which: AlertSwitch): SwitchValue {
  return { on: settings[which] ?? (which !== "turnEnded"), at: settings[`${which}At`] };
}

/** The value of `which` whose change is the latest of `all`; a value never changed loses to any changed one. */
export function latestSwitch(all: readonly AlertSettings[], which: AlertSwitch): SwitchValue | undefined {
  let latest: SwitchValue | undefined;
  for (const settings of all) {
    const value = valueOf(settings, which);
    if (latest === undefined || (value.at ?? -1) > (latest.at ?? -1)) latest = value;
  }
  return latest;
}

/** The connected engines, whose switches the app shows and changes. */
export function switchEngines(state: ClientState): readonly EngineView[] {
  return state.engines.filter((engine) => engine.isConnected && engine.offers(RpcMethods.AlertSettings));
}

/** Why the switches cannot be changed: no engine is connected, or none lets this connection. */
export type AlertSwitchesNote = "no-engine" | "not-allowed" | null;

/** What Settings shows: the latest value of each switch among the connected engines, and whether they may change. */
export interface AlertSwitchesView {
  /** Why they cannot be changed, if they cannot. */
  readonly note: AlertSwitchesNote;
  /** The values; undefined until an engine gave them. */
  readonly needsYou: SwitchValue | undefined;
  readonly planFinished: SwitchValue | undefined;
  readonly koeMessage: SwitchValue | undefined;
  readonly turnEnded: SwitchValue | undefined;
  /** Some engine may be told a change by this connection. */
  readonly canChange: boolean;
}

export function alertSwitchesView(state: ClientState, canCall: (engineId: EngineId, method: string) => boolean): AlertSwitchesView {
  const engines = switchEngines(state);
  const held = engines.flatMap((engine) => engine.state.heldList(ALERT_SETTINGS, null) ?? []);
  const allowed = engines.some((engine) => canCall(engine.engineId, RpcMethods.AlertUpdateSettings.name));
  const note: AlertSwitchesNote = engines.length === 0 ? "no-engine" : allowed ? null : "not-allowed";
  return {
    note,
    needsYou: latestSwitch(held, "needsYou"),
    planFinished: latestSwitch(held, "planFinished"),
    koeMessage: latestSwitch(held, "koeMessage"),
    turnEnded: latestSwitch(held, "turnEnded"),
    canChange: held.length > 0 && allowed,
  };
}

/** The params of `alert.update_settings` that set `which` to `on`, changed at `at`. */
export function switchChange(which: AlertSwitch, on: boolean, at: number): AlertUpdateSettingsParams {
  return { [which]: on, at };
}

/**
 * The user turned `which` to `on`: one `alert.update_settings` to every connected engine that
 * may be told, all with the same `at`. The engines answer with `alert.settings_changed`, which every screen follows.
 */
export async function changeAlertSwitch(app: Pick<AppContext, "client" | "dispatcher">, which: AlertSwitch, on: boolean, at = Date.now()): Promise<void> {
  const engines = switchEngines(app.client.state.value).filter((engine) => app.dispatcher.canCall(engine.engineId, RpcMethods.AlertUpdateSettings));
  // Told to every engine already: the keeper does not carry it again while the engines' answers arrive one by one.
  for (const engine of engines) sentTo(app.dispatcher, engine).add(sentKey(which, at));
  const results = await Promise.all(engines.map((engine) => app.dispatcher.request(engine.engineId, RpcMethods.AlertUpdateSettings, switchChange(which, on, at))));
  if (results.some((result) => result.kind !== "done")) throw new Error("alert.update_settings failed");
}

/** What the app told each engine's connection, per dispatcher: `<switch>@<at>` per engine, for its host state. */
const SENT = new WeakMap<ClientDispatcher, Map<EngineId, { host: unknown; keys: Set<string> }>>();

function sentKey(which: AlertSwitch, at: number): string {
  return `${which}@${at}`;
}

/** The changes told to `engine` on its current connection. */
function sentTo(dispatcher: ClientDispatcher, engine: EngineView): Set<string> {
  let byEngine = SENT.get(dispatcher);
  if (byEngine === undefined) {
    byEngine = new Map();
    SENT.set(dispatcher, byEngine);
  }
  let sent = byEngine.get(engine.engineId);
  if (sent?.host !== engine.host) {
    sent = { host: engine.host, keys: new Set() };
    byEngine.set(engine.engineId, sent);
  }
  return sent.keys;
}

/**
 * Keeps the switches held on every engine, and brings every connected engine the latest change of
 * each switch (the latest change wins, also between engines that were apart when it was made). Each change is told
 * once per connection of an engine, whether the user made it here (`changeAlertSwitch`) or the keeper carries it.
 */
export class AlertSettingsKeeper {
  private readonly client: ClientStore;
  private readonly dispatcher: ClientDispatcher;
  private readonly keeper: HeldListKeeper<null>;

  constructor(client: ClientStore, dispatcher: ClientDispatcher) {
    this.client = client;
    this.dispatcher = dispatcher;
    this.keeper = new HeldListKeeper(client, dispatcher, ALERT_SETTINGS, null);
  }

  start(): () => void {
    const stopKeeper = this.keeper.start();
    const stop = this.client.state.subscribe((state) => this.carry(state));
    this.carry(this.client.state.value);
    return () => {
      stop();
      stopKeeper();
    };
  }

  private carry(state: ClientState): void {
    const engines = switchEngines(state).flatMap((engine) => {
      const settings = engine.state.heldList(ALERT_SETTINGS, null);
      return settings === undefined ? [] : [{ engine, settings }];
    });
    for (const which of ALERT_SWITCHES) {
      const latest = latestSwitch(
        engines.map((each) => each.settings),
        which,
      );
      if (latest?.at === undefined) continue;
      for (const { engine, settings } of engines) {
        const value = valueOf(settings, which);
        if ((value.at ?? -1) >= latest.at) continue;
        if (!this.dispatcher.canCall(engine.engineId, RpcMethods.AlertUpdateSettings)) continue;
        const sent = sentTo(this.dispatcher, engine);
        const key = sentKey(which, latest.at);
        if (sent.has(key)) continue;
        sent.add(key);
        void this.dispatcher.request(engine.engineId, RpcMethods.AlertUpdateSettings, switchChange(which, latest.on, latest.at));
      }
    }
  }
}

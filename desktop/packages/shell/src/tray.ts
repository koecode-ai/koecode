/*
 * The system tray: with a tray, closing the window leaves the app alive in it, with a menu
 * to open the window, go to each session of «Lo que te espera» and quit with the menu's own «Salir» (its
 * question included). Without one (GNOME without AppIndicator) the app is the same but for the icon, and closing
 * the window quits it (the engine and its sessions go on in their service).
 *
 * The model is pure (`trayModel`), its backend the system's (`@koe/platform`'s `TauriTray`) or a test's double.
 */
import { type ClientState, type SessionRef, refKey, waitingItems, waitingSession } from "@koe/state";
import type { App } from "./app";
import { APP_NAME } from "./menu";
import { engineName } from "./window/Sidebar";

/** An entry of the tray's menu. Its text is already translated. */
export type TrayEntry =
  | { readonly kind: "item"; readonly id: string; readonly text: string; readonly enabled: boolean; run(): void }
  | { readonly kind: "separator"; readonly id: string }
  | { readonly kind: "submenu"; readonly id: string; readonly text: string; readonly items: readonly TrayEntry[] };

/** The tray's icon and menu. */
export interface TrayMenu {
  readonly tooltip: string;
  readonly items: readonly TrayEntry[];
}

/** Whatever shows the tray: the system's (Tauri), or a test's double. */
export interface TrayBackend {
  /** Whether this desktop shows tray icons (on Linux, a StatusNotifierWatcher on the session bus). */
  available(): Promise<boolean>;
  /** Shows the icon with `menu`, or gives the icon up already the new menu. */
  show(menu: TrayMenu): Promise<void>;
  /** While true, closing the window hides it and the app goes on; false: closing quits. */
  keepInTray(enabled: boolean): Promise<void>;
  /** Shows the window (hidden in the tray, minimized or behind) and brings it to the front. */
  focus(): Promise<void>;
  /** Takes the icon away. */
  remove(): Promise<void>;
}

/** The ids of the fixed entries. */
export const TRAY_OPEN = "tray.open";
export const TRAY_NEEDS_YOU = "tray.needs_you";
export const TRAY_QUIT = "tray.quit";

/** The id of the entry of a waiting session. */
export function trayNeedsYouId(item: { readonly ref: SessionRef }): string {
  return `tray.needs_you.${refKey(item.ref)}`;
}

/**
 * The sessions of «Lo que te espera» (the engines' list, in its order, each once), with their names: the session's as
 * the app has it, else the alert's title (the session's name as the engine says it).
 */
function traySessions(state: ClientState): { readonly ref: SessionRef; readonly name: string }[] {
  const seen = new Set<string>();
  const sessions: { ref: SessionRef; name: string }[] = [];
  for (const item of waitingItems(state)) {
    const ref = waitingSession(item);
    if (ref === undefined || seen.has(refKey(ref))) continue;
    seen.add(refKey(ref));
    const named = state.session(ref)?.name.trim() ?? "";
    sessions.push({ ref, name: named !== "" ? named : item.alert.title.text.trim() !== "" ? item.alert.title.text : ref.sessionId });
  }
  return sessions;
}

/**
 * The tray's menu now: «Abrir KoeCode», «Lo que te espera» with each session of the engines' list (in its order; the
 * engine's name when the lists hold several engines, `listsSeveralEngines`), and «Salir». Each entry first brings the
 * window up with `focus`.
 */
export function trayModel(app: App, focus: () => Promise<void>): TrayMenu {
  const { t } = app.texts;
  const state = app.client.state.value;
  const up = () => void focus().catch((e: unknown) => app.log("tray_window_not_shown", { error: String(e) }));
  const several = state.listsSeveralEngines;
  const waiting: TrayEntry[] = traySessions(state).map((item) => {
    const engine = state.engine(item.ref.engineId);
    const { name } = item;
    return {
      kind: "item",
      id: trayNeedsYouId(item),
      text: several && engine !== undefined ? t("tray_session_on_engine", name, engineName(engine, t)) : name,
      enabled: true,
      run: () => {
        up();
        // A session gone meanwhile: the window comes up on its list.
        app.navigate({ kind: "session", ref: item.ref });
      },
    };
  });
  return {
    tooltip: APP_NAME,
    items: [
      { kind: "item", id: TRAY_OPEN, text: t("tray_open", APP_NAME), enabled: true, run: up },
      {
        kind: "submenu",
        id: TRAY_NEEDS_YOU,
        text: waiting.length === 0 ? t("waiting_list") : t("tray_needs_you_count", t("waiting_list"), waiting.length),
        items: waiting.length > 0 ? waiting : [{ kind: "item", id: `${TRAY_NEEDS_YOU}.none`, text: t("waiting_empty_title"), enabled: false, run: () => {} }],
      },
      { kind: "separator", id: "tray.separator" },
      {
        kind: "item",
        id: TRAY_QUIT,
        text: t("quit_confirm_quit"),
        enabled: true,
        run: () => {
          // The question of quitting shows in the window.
          up();
          void app.requestQuit();
        },
      },
    ],
  };
}

/** What makes the menu different: its waiting sessions, with their names and engines, and whether engines are named. */
function signature(app: App): string {
  const state = app.client.state.value;
  return JSON.stringify([
    state.listsSeveralEngines,
    state.engines.map((engine) => [engine.engineId, engine.name ?? ""]),
    traySessions(state).map((item) => [refKey(item.ref), item.name]),
  ]);
}

/**
 * Puts the app in the tray, when this desktop has one, and keeps the menu's «Lo que te espera» following the state.
 * Closing the window hides it only once the icon is up: without a tray, or when the icon could not be shown, there is
 * no icon to come back from, so closing the window quits (the engine goes on in its service). The function given
 * back takes the icon away.
 */
export async function installTray(app: App, backend: TrayBackend): Promise<() => void> {
  let available = false;
  try {
    available = await backend.available();
  } catch (e) {
    app.log("tray_not_checked", { error: String(e) });
  }
  if (!available) {
    app.log("tray_unavailable", {});
    return () => {};
  }
  // One change at a time, in order: the last state is what the menu ends with.
  let queue: Promise<void> = Promise.resolve();
  const run = (step: () => Promise<void>, failure: string) => {
    queue = queue.then(step).catch((e: unknown) => app.log(failure, { error: String(e) }));
    return queue;
  };
  const focus = () => backend.focus();
  let shown = signature(app);
  try {
    await backend.show(trayModel(app, focus));
  } catch (e) {
    app.log("tray_not_shown", { error: String(e) });
    return () => {};
  }
  await run(() => backend.keepInTray(true), "tray_close_not_kept");
  const stopFollowing = app.client.state.subscribe(() => {
    const now = signature(app);
    if (now === shown) return;
    shown = now;
    void run(() => backend.show(trayModel(app, focus)), "tray_not_updated");
  });
  return () => {
    stopFollowing();
    void run(() => backend.keepInTray(false), "tray_close_not_kept");
    void run(() => backend.remove(), "tray_not_removed");
  };
}

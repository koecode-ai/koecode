/*
 * Koe's band (the Mac's `MacOrchestratorBand` and `OrchestratorBandView`). Every engine has its own Koe, and all
 * the bands are pinned at the foot of the session list; each says under «Koe» its engine's computer and name, with one
 * engine as with several. The band shows Koe's state, or offers to create it (`koe.ensure`);
 * pressing it opens Koe's chat, which never starts it (writing to it does). Its menu, behind its «⋯» and its right
 * button: «Pausar a Koe» or «Reanudar a Koe» as `decision.paused` says (`decision.pause`), «Sobre Koe» with the folder of
 * its memory, «Lo que hizo Koe» of that engine, and close, clear and delete with their questions. An engine
 * that was never connected has no band.
 */
import type { EngineId } from "@koe/koewire-client";
import {
  type App,
  type ContextMenuEntry,
  Icon,
  IconButton,
  KoeFox,
  ListRow,
  Menu,
  inSettings,
  SIDEBAR_ROW,
  SessionBell,
  type SlotContribution,
  contextMenuItems,
  engineName,
  engineSymbol,
  slot,
  useApp,
  useCanCall,
  useEngine,
  useNavigation,
  useOpenContextMenu,
  useSessionBell,
} from "@koe/shell";
import { type ActionResult, type ClientDispatcher, type SessionRef, isRunning, sameRef, sessionRef } from "@koe/state";
import { useText } from "@koe/texts";
import { type KoeEnsureResult, RpcMethods, type Session } from "@koecode/koewire";
import { useCallback, useEffect, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { chatDrafts } from "../chat/ChatField";
import { ConfirmDialog } from "../manage/ConfirmDialog";
import { sessionActionEntries } from "../manage/SessionMenu";
import { ACTION_METHODS, type SessionAction, applies, asksFirst, isEnabled, runAction } from "../manage/sessionActions";
import { noticesOf } from "../notices/Notices";
import { SessionDot } from "../SessionDot";
import { sessionStatus } from "../sessionStatus";
import { AboutKoeDialog } from "./AboutKoe";
import { KoeLogDialog } from "./KoeLog";
import { pauseChange } from "./koeSettingsModel";
import { useKoeState } from "./koeState";
import "./koe.css";

/** What Koe's menu offers on its session: the Mac's band (no start: opening it and writing to it does). */
export const KOE_SESSION_ACTIONS: readonly KoeAction[] = ["close", "clear"];

/** An action of Koe's menu on its session. */
export type KoeAction = Extract<SessionAction, "close" | "clear">;

/** The actions Koe's menu offers on `koe`: those that apply and that `canCall` lets this connection call. */
export function koeActions(koe: Session | undefined, canCall: (method: string) => boolean): KoeAction[] {
  if (koe === undefined) return [];
  return KOE_SESSION_ACTIONS.filter((action) => applies(action, koe, undefined) && canCall(ACTION_METHODS[action]));
}

/** Engine `engineId`'s Koe: the one it has, or a new one (`koe.ensure`; the engine never makes a second). */
export function ensureKoe(dispatcher: ClientDispatcher, engineId: EngineId): Promise<ActionResult<KoeEnsureResult>> {
  return dispatcher.request(engineId, RpcMethods.KoeEnsure, {});
}

/**
 * Opens engine `engineId`'s Koe, `koe` when it has one, made first otherwise ({@link ensureKoe}): its chat, which
 * never starts it (writing to it does). With `draft`, its chat's field holds that text, ready to send, unless the
 * user had already written something there, which stays. Its band and the empty home's «Or just ask Koe».
 */
export async function openKoe(app: App, engineId: EngineId, koe: Session | undefined, draft?: string): Promise<ActionResult<SessionRef>> {
  let ref: SessionRef;
  if (koe !== undefined) {
    ref = sessionRef(engineId, koe.id);
  } else {
    const made = await ensureKoe(app.dispatcher, engineId);
    if (made.kind !== "done") return made;
    ref = sessionRef(engineId, made.value.session.id);
  }
  const drafts = chatDrafts(app.dispatcher);
  if (draft !== undefined && drafts.draft(ref).trim() === "") drafts.setDraft(ref, draft);
  app.navigation.select(ref);
  return { kind: "done", value: ref };
}

type Asking = "close" | "about" | "log" | null;

/** The band of engine `engineId`'s Koe; nothing for an engine that was never connected. */
export function KoeBand({ engineId }: { engineId: EngineId }) {
  const app = useApp();
  const t = useText();
  const koeState = useKoeState(engineId);
  const engine = useEngine(engineId);
  const navigation = useNavigation();
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  const openContextMenu = useOpenContextMenu();
  const [asking, setAsking] = useState<Asking>(null);
  const [pending, setPending] = useState<SessionAction | null>(null);
  const menuFrame = useRef<HTMLSpanElement>(null);
  const menuButton = useRef<HTMLButtonElement>(null);
  const closeMenu = useCallback(() => setMenuOpen(false), []);
  const stopAsking = useCallback(() => setAsking(null), []);

  const koe = koeState?.koe;
  const bell = useSessionBell(koe === undefined ? [] : [sessionRef(engineId, koe.id)]);
  // Koe came (from here or from another client): an error of an earlier try no longer applies.
  useEffect(() => {
    if (koe !== undefined) setError(null);
  }, [koe]);

  if (koeState === undefined || engine === undefined || !koeState.offersKoe) return null;
  const ref: SessionRef | undefined = koe === undefined ? undefined : sessionRef(engineId, koe.id);
  const selected = ref !== undefined && !inSettings(navigation) && sameRef(navigation.selected, ref);
  const available = engine.isConnected;
  const status = sessionStatus(koe);

  const press = async () => {
    if (busy) return;
    // Making it takes a moment: the band waits, and says why when it could not.
    if (koe === undefined) {
      setBusy(true);
      setError(null);
    }
    const result = await openKoe(app, engineId, koe);
    setBusy(false);
    if (result.kind !== "done") setError(problemText(result));
  };

  const run = async (action: KoeAction) => {
    if (ref === undefined) return;
    setPending(action);
    try {
      const problem = problemText(await runAction(app.dispatcher, ref, action));
      if (problem !== null) noticesOf(app.client).show(problem, "error");
    } finally {
      setPending(null);
    }
  };

  /** «Pausar a Koe» on or off: one `decision.pause`; the menu follows the engine's `decision.paused`. */
  const setPaused = async (paused: boolean) => {
    setMenuOpen(false);
    const problem = problemText(await app.dispatcher.request(engineId, RpcMethods.DecisionPause, pauseChange(paused)));
    if (problem !== null) noticesOf(app.client).show(problem, "error");
  };

  const actions = available ? koeActions(koe, (method) => canCall(engineId, method)) : [];
  // Its log is read from the engine: not offered while the engine is not connected.
  const offersLog = available && canCall(engineId, RpcMethods.AutonomyLogList.name);
  const choose = (choice: KoeAction | "about" | "log") => {
    setMenuOpen(false);
    if (choice === "about" || choice === "log") setAsking(choice);
    else if (koe !== undefined && asksFirst(choice, koe)) setAsking("close");
    else void run(choice);
  };
  // «Pausar a Koe» or «Reanudar a Koe», as the Mac's (apple/Shared/Views/KoeMenu.swift): an item like the others, with
  // its symbol, while Koe exists and its engine, connected, says whether it is paused; disabled while this connection
  // cannot change it.
  const paused = koe !== undefined && available ? koeState.paused : undefined;
  const canPause = available && canCall(engineId, RpcMethods.DecisionPause.name);
  const pauseEntries = (): ContextMenuEntry[] => {
    if (paused === undefined) return [];
    return [
      {
        kind: "item",
        id: "pause",
        text: t(paused ? "koe_menu_resume" : "koe_menu_pause"),
        icon: paused ? "play.circle" : "pause.circle",
        enabled: canPause,
        data: { "data-action": "pause" },
        run: () => void setPaused(!paused),
      },
      { kind: "separator" },
    ];
  };
  // The Mac's band menu (MacSidebarView.swift): «Pausar a Koe»; «Lo que hizo Koe», «Sobre Koe»; then close and «Limpiar
  // contexto» (enabled while Koe can take a prompt). It is never deleted. The «⋯»'s, the right button's and the
  // keyboard's.
  const actionEntries = (group: readonly KoeAction[]): ContextMenuEntry[] =>
    sessionActionEntries(t, group, pending !== null, (action) => choose(action as KoeAction), (action) => koe === undefined || isEnabled(action, koe));
  const menuEntries = (): ContextMenuEntry[] => {
    const entries: ContextMenuEntry[] = pauseEntries();
    if (offersLog) entries.push({ kind: "item", id: "log", text: t("autonomy_log_title"), icon: "list.bullet.rectangle", data: { "data-action": "log" }, run: () => choose("log") });
    entries.push({ kind: "item", id: "about", text: t("about_koe"), icon: "info.circle", data: { "data-action": "about" }, run: () => choose("about") });
    const session = actionEntries(actions);
    if (session.length > 0) entries.push({ kind: "separator" }, ...session);
    return entries;
  };

  const koeName = t("orchestrator_session_name");
  // Under «Koe», as the Mac's band: why creating it failed, in red; else the engine's computer and name
  // (no motto: the Mac shows none once Koe exists).
  const subtitle =
    koe === undefined && error !== null ? (
      <span className="koe-band-error" role="alert">
        {error}
      </span>
    ) : (
      <span className="koe-band-engine">
        <Icon name={engineSymbol(engine)} size={KOE_BAND_ENGINE_ICON_SIZE} />
        <span className="koe-band-engine-name">{engineName(engine, t)}</span>
      </span>
    );
  const running = koe !== undefined && isRunning(koe);

  return (
    <ListRow
      {...SIDEBAR_ROW}
      className="koe-band"
      data-engine={engineId}
      data-exists={koe === undefined ? "false" : "true"}
      data-status={koe === undefined ? undefined : status.kind}
      data-unavailable={available ? undefined : "true"}
      selected={selected}
      aria-busy={busy ? "true" : undefined}
      onSelect={() => void press()}
      onContextMenu={(event) => {
        if (event.defaultPrevented) return;
        event.preventDefault();
        openContextMenu(menuEntries(), { x: event.clientX, y: event.clientY });
      }}
      onKeyDown={(event) => {
        // The keyboard's way to the band's menu: the context-menu key, or Shift+F10.
        if (event.key === "ContextMenu" || (event.key === "F10" && event.shiftKey)) {
          event.preventDefault();
          setMenuOpen(true);
        }
      }}
      leading={
        <span className="koe-band-icon">
          <KoeFox paws />
        </span>
      }
      title={
        <span className="koe-band-name" data-running={running ? "true" : undefined}>
          {koeName}
        </span>
      }
      subtitle={subtitle}
      accessory={
        <>
          {bell && <SessionBell reason={bell} />}
          {koe !== undefined && <SessionDot engine={engine} className="koe-band-dot" color={status.color} />}
          {/* The menu (its «⋯», the right button, the context-menu key or Shift+F10) and its dialogs are inside the
              band: a click in them is theirs, not the band's. */}
          <span className="koe-session-menu" ref={menuFrame} onClick={(event) => event.stopPropagation()}>
            <IconButton
              ref={menuButton}
              icon="ellipsis"
              size="sm"
              className="koe-band-menu-button"
              label={t("koe_menu")}
              aria-haspopup="menu"
              aria-expanded={menuOpen}
              onClick={() => setMenuOpen(!menuOpen)}
            />
            <Menu open={menuOpen} onClose={closeMenu} anchor={menuButton} label={t("koe_menu")} className="koe-band-actions" data-engine={engineId}>
              {contextMenuItems(menuEntries())}
            </Menu>
            {asking === "close" && (
              <ConfirmDialog
                title={t("close_session")}
                message={t("close_session_processing_confirm")}
                confirm={t("close_session")}
                destructive
                onCancel={stopAsking}
                onConfirm={() => {
                  setAsking(null);
                  void run("close");
                }}
              />
            )}
            {asking === "about" && <AboutKoeDialog memoryFolder={koe?.path} onClose={stopAsking} />}
            {asking === "log" && <KoeLogDialog engineId={engineId} onClose={stopAsking} />}
          </span>
        </>
      }
    />
  );
}

/** The px size of the computer's symbol before the engine's name under «Koe» (the Mac's `EngineNameTag`, `.caption2`). */
const KOE_BAND_ENGINE_ICON_SIZE = 10;

/** An engine's band, pinned at the foot of the session list (the shell's `sidebar.engineFooter`). */
export const koeBandSlot: SlotContribution = slot("sidebar.engineFooter", { id: "koe-band", order: 0, render: ({ engineId }) => <KoeBand engineId={engineId} /> });

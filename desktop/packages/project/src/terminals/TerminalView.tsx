/*
 * The terminal view: one component for the agent's, the shell's and a process's terminal.
 * It paints one terminal of one engine with xterm.js and follows the rule of a terminal open on one device (`TerminalController`).
 * Over the emulator it says «Cargando terminal…» until the buffer is painted and keeps it in place on disconnect
 * (nothing is typed). A terminal with no chat to fall back to (the shell's, a process's) open
 * on another device shows «Abierta en ‹dispositivo›» with «Abrir aquí» in its place (`TerminalOpenElsewhereNotice`);
 * the agent's is on screen only while its session says it is this device's (`ownedBySession`), so it never shows it.
 * Closing and failing are told to the tab that shows it (`onClosed`, `onFailed`).
 */
import type { CallError } from "@koe/koewire-client";
import { OWN_ENGINE_ID, StateValue } from "@koe/koewire-client";
import { openSessionLink } from "@koe/sessions";
import { Button, type ContextMenuEntry, Icon, type IconName, PanelFocused, mayTakeFocus, useApp, useEngine, useContextMenu, useStateValue } from "@koe/shell";
import { type SessionRef, sessionRef } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import type { TerminalClosedReason } from "@koecode/koewire";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import type { TerminalEmulator } from "./TerminalEmulator";
import { TerminalController, type TerminalOpenElsewhere, type TerminalViewState } from "./TerminalController";
import { type TerminalDevice, type TerminalKey, TerminalSlot } from "./TerminalFeed";
import { clipboardImages } from "./pasteImages";
import { terminalEnvironmentOf } from "./terminalEnvironment";
import { terminalsOf } from "./Terminals";
import "./terminal.css";

export interface TerminalViewProps {
  readonly engineId: string;
  readonly terminalKey: TerminalKey;
  /** The user's take, just before the view opened (the agent's Terminal button): it brings the terminal here. */
  readonly take?: boolean;
  /**
   * Whether the view is on screen is its session's to say (the agent's, `Session.agent_terminal_open_on`): it never
   * shows «Abierta en ‹dispositivo›».
   */
  readonly ownedBySession?: boolean;
  /** `terminal.closed`: the PTY ended (the agent stopped, the shell exited). */
  readonly onClosed?: (reason: TerminalClosedReason) => void;
  /** `terminal.subscribe` was refused (`unavailable` for an agent without a terminal). */
  readonly onFailed?: (error: CallError) => void;
  /**
   * Takes the keyboard focus when it appears (the agent's and the shell's, as on the Mac), unless the user is typing
   * elsewhere or a dialog is open (`mayTakeFocus`).
   */
  readonly autoFocus?: boolean;
  /**
   * The session whose Web tab a loopback link of a remote engine opens in (`openSessionLink`): the terminal's own
   * session unless given, and none for a process's unless its dock gives the session on screen.
   */
  readonly linkSession?: SessionRef | null;
}

const NOT_STARTED = new StateValue<TerminalViewState>({ phase: "waiting" });

export function TerminalView({ engineId, terminalKey, take = false, ownedBySession = false, onClosed, onFailed, autoFocus = false, linkSession }: TerminalViewProps) {
  const app = useApp();
  const t = useText();
  const connected = useEngine(engineId)?.isConnected ?? false;
  const focused = useContext(PanelFocused);
  const mounted = useRef<TerminalEmulator | null>(null);
  const viewport = useRef<HTMLDivElement>(null);
  const screen = useRef<HTMLDivElement>(null);
  const [controller, setController] = useState<TerminalController | null>(null);
  const { sessionId, slot } = terminalKey;
  const links = linkSession !== undefined ? linkSession : slot === TerminalSlot.PROCESS ? null : sessionRef(engineId, sessionId);
  const { language } = useTexts();
  const told = useRef({ onClosed, onFailed, links, texts: { t, language } });
  told.current = { onClosed, onFailed, links, texts: { t, language } };
  // A process's terminal is not a session's, and this computer's programs read its clipboard themselves.
  const takesImages = engineId !== OWN_ENGINE_ID && slot !== TerminalSlot.PROCESS;

  useEffect(() => {
    const outer = viewport.current;
    const inner = screen.current;
    if (outer === null || inner === null) return;
    const environment = terminalEnvironmentOf(app.client);
    const emulator = environment.emulator();
    emulator.open(inner);
    const created = new TerminalController({
      terminals: terminalsOf(app.client),
      engineId,
      terminalKey: { sessionId, slot },
      emulator,
      system: environment.system,
      keyboard: environment.keyboard,
      take,
      ...(takesImages && { readImages: () => clipboardImages(app, () => told.current.texts, sessionRef(engineId, sessionId), slot, environment.system) }),
      onClosed: (reason) => told.current.onClosed?.(reason),
      onFailed: (error) => told.current.onFailed?.(error),
      openLink: (url) => openSessionLink(app.client, { engineId, session: told.current.links, url, browser: (link) => environment.system.open(link) }),
      logger: app.log,
      setTimer: (run, ms) => environment.timers.set(run, ms),
      clearTimer: (timer) => environment.timers.clear(timer),
    });
    setController(created);
    created.start();
    mounted.current = emulator;
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(() => created.relayout());
    observer?.observe(outer);
    return () => {
      observer?.disconnect();
      created.dispose();
      mounted.current = null;
      emulator.dispose();
      setController(null);
    };
    // `take` counts only when the view opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, engineId, sessionId, slot]);

  // Moving focus between mounted panels must never recreate a terminal or its subscription.
  useEffect(() => {
    const inner = screen.current;
    if (!autoFocus || inner === null) return;
    if (!focused) {
      const active = inner.ownerDocument.activeElement;
      if (active instanceof HTMLElement && inner.contains(active)) active.blur();
    } else if (!inner.contains(inner.ownerDocument.activeElement) && mayTakeFocus(inner.ownerDocument)) {
      mounted.current?.focus();
    }
  }, [app, engineId, sessionId, slot, autoFocus, focused]);

  useEffect(() => controller?.setConnected(connected), [controller, connected]);

  // Its own menu: copy the selection and paste, with xterm's; the window's edit menu never reaches it.
  const menuEntries = useCallback((): readonly ContextMenuEntry[] => {
    if (controller === null) return [];
    return [
      { kind: "item", id: "copy", text: t("edit_copy"), icon: "doc.on.doc", enabled: controller.hasSelection(), run: () => controller.copySelection() },
      { kind: "item", id: "paste", text: t("edit_paste"), icon: "doc.on.clipboard", enabled: controller.canPaste(), run: () => controller.pasteClipboard() },
    ];
  }, [controller, t]);
  const menu = useContextMenu(menuEntries);

  const state = useStateValue(controller?.state ?? NOT_STARTED);
  const pastingImages = useStateValue(terminalsOf(app.client).input(engineId, terminalKey).pastingImages);
  const loading = state.phase === "waiting" || state.phase === "loading";

  return (
    <div className="koe-terminal" data-engine={engineId} data-session={sessionId} data-slot={slot} data-phase={state.phase}>
      <div className="koe-terminal-viewport" ref={viewport} onContextMenu={menu.onContextMenu} data-open-elsewhere={state.openElsewhere !== undefined}>
        <div className="koe-terminal-screen" ref={screen} />
        {state.openElsewhere !== undefined && !ownedBySession ? <TerminalOpenElsewhereNotice openElsewhere={state.openElsewhere} enabled={connected} onOpenHere={() => controller?.take()} /> : null}
        {pastingImages ? (
          <p className="koe-terminal-pasting" role="status">
            {t("terminal_images_pasting")}
          </p>
        ) : null}
        {loading ? (
          <p className="koe-terminal-overlay" data-loading="true">
            {t("loading_terminal")}
          </p>
        ) : null}
        {state.phase === "failed" ? (
          <p className="koe-terminal-overlay" data-failed="true">
            {t("terminal_failed")}
          </p>
        ) : null}
      </div>
    </div>
  );
}

/** The symbol of the device a terminal is open on: a computer, a phone or a tablet. */
export function terminalDeviceSymbol(device: TerminalDevice | undefined): IconName {
  switch (device?.kind) {
    case "mac_app":
      return "laptopcomputer";
    case "ios":
      return "iphone";
    case "ipad":
      return "ipad";
    case "android":
      return device.isTablet === true ? "ipad" : "iphone";
    default:
      return "desktopcomputer";
  }
}

/**
 * In place of a terminal with no chat to fall back to (the shell's, a process's) open on another device: where it is
 * open and «Abrir aquí», the user's take, which opens it in this view (the same notice on every client: the Mac, the
 * iPhone and iPad, Android).
 */
export function TerminalOpenElsewhereNotice({ openElsewhere, enabled, onOpenHere }: { openElsewhere: TerminalOpenElsewhere; enabled: boolean; onOpenHere: () => void }) {
  const t = useText();
  const device = openElsewhere.device;
  const title = device !== undefined ? t("terminal_open_on", device.deviceName) : t("terminal_open_on_another_device");
  return (
    <div className="koe-terminal-elsewhere" data-notice="open-elsewhere">
      <span className="koe-terminal-elsewhere-icon">
        <Icon name={terminalDeviceSymbol(device)} size={40} />
      </span>
      <p className="koe-terminal-elsewhere-title">{title}</p>
      <p className="koe-terminal-elsewhere-detail">{t("terminal_one_device_at_a_time")}</p>
      <Button data-action="open-here" disabled={!enabled} onClick={onOpenHere}>
        {t("terminal_open_here")}
      </Button>
    </div>
  );
}

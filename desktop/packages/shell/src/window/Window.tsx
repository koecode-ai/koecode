import { ConnectionAnnouncements } from "./ConnectionAnnouncements";
import { useText } from "@koe/texts";
import { useEffect, useRef } from "react";
import { useApp, useNavigation, useStateValue } from "../hooks";
import { SIDEBAR_WIDTH_RANGE, inSettings } from "../navigation";
import { hasMainMenu, mainMenuModel } from "../menu";
import { isBack, shortcutMatches, windowActionOf } from "../windowActions";
import { DragRegion } from "../ui/DragRegion";
import { QuitDialog } from "./QuitDialog";
import { UnsavedDialog } from "./UnsavedDialog";
import { Separator } from "./Separator";
import { SessionHeader } from "./SessionHeader";
import { SessionView } from "./SessionView";
import { SettingsContent, SettingsSidebar } from "./SettingsArea";
import { Sidebar } from "./Sidebar";
import { Slot } from "./Slot";
import { Welcome } from "./Welcome";
import { KeyboardShortcutsDialog, MainMenuButton } from "./MainMenu";
import { useContextMenuGuard } from "../contextMenuGuard";
import { ContextMenuHost } from "../contextMenu";
import { CollapseButton, ResizeEdges, WindowButtons, useWindowFrame } from "./WindowFrame";

/** What keeps the back keys for itself while it is open: a dialog or popover, a menu, a select's list. */
const OVER_THE_PAGE = '[role="dialog"], [role="alertdialog"], .koe-ui-menu';

/**
 * The window: the sidebar on the left (the sessions by engine, or the Settings categories), a
 * divider to change its width, and the centre (the selected session, or the Settings sections). Mounted by
 * the app's entry inside `<AppProvider app>`.
 *
 * The sidebar is a floating card, as on the Mac: inset from the window's edges, rounded, with its border and
 * shadow, and the window's effect behind it (vibrancy, Mica) where there is one. Its top row (`--koe-titlebar-h`
 * from the window's top) drags the window; it leaves room for the traffic lights on macOS, or holds the own buttons of
 * the left side elsewhere, and has the collapse button on its right. Over the centre, a strip as high drags the window
 * too: it holds the session's header (title and buttons, window/SessionHeader.tsx), the own buttons of the right side and, while the sidebar is
 * collapsed, the left side's and the collapse button after the room kept for the traffic lights. On Linux and Windows
 * the main menu's button (window/MainMenu.tsx) goes beside the collapse button: before it on the card, after it on the
 * strip.
 */
export function Window() {
  const app = useApp();
  const t = useText();
  const navigation = useNavigation();
  const root = useRef<HTMLDivElement | null>(null);
  const welcome = useStateValue(app.welcome);

  // On macOS, Cmd+, (or Ctrl+,) opens Settings and Cmd+Q asks how to quit, also when the menu bar's accelerator does
  // not reach the window (keys that come through the webview, as WebDriver sends them). Linux and Windows have no menu
  // bar: their main menu's keys are caught below, with the focus anywhere.
  useEffect(() => {
    if (hasMainMenu(app.windowChrome.os)) return;
    const onKey = (event: KeyboardEvent): void => {
      if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return;
      // ⌃Q is the Window menu's «Close session» (the Mac's): Quit is ⌘Q only.
      if (event.ctrlKey && !event.metaKey && event.key.toLowerCase() === "q") return;
      if (event.key === ",") {
        event.preventDefault();
        app.navigation.openSettings();
      } else if (event.key.toLowerCase() === "q") {
        event.preventDefault();
        void app.requestQuit();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [app]);

  // The session moves (next, previous, next needing you, close session) and the menu's keys, with the focus anywhere:
  // caught on the way down, before a terminal or a field takes them. On Linux and Windows the main menu's (Settings,
  // the shortcuts, the guide, Quit: Ctrl+Q quits from a terminal too, as the menu bar's accelerator did); on macOS the
  // Help menu's (the guide). Anything else (Ctrl+C in a terminal) goes on as it was.
  useEffect(() => {
    const onKey = (event: KeyboardEvent): void => {
      const os = app.windowChrome.os;
      const entry = hasMainMenu(os)
        ? mainMenuModel(app).find((item) => item.shortcut !== undefined && shortcutMatches(item.shortcut.shortcut, event))
        : app.composition.helpMenu
            .filter((item) => {
              const shortcut = item.shortcut?.(os)?.shortcut;
              return shortcut !== undefined && shortcutMatches(shortcut, event);
            })
            .map((item) => ({ run: () => item.run(app.context) }))[0];
      if (entry !== undefined) {
        event.preventDefault();
        event.stopPropagation();
        if (!event.repeat) entry.run();
        return;
      }
      const action = windowActionOf(event, os);
      if (action === undefined) return;
      event.preventDefault();
      event.stopPropagation();
      if (!event.repeat || action !== "close_session") app.windowActions.run(action);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [app]);

  // In Settings, Escape, ⌘[ (macOS) or Alt+← go one level back, as the island's back button. On the way up, so a
  // dialog, menu or popover that takes Escape keeps it, and never while one of them is open.
  useEffect(() => {
    const onKey = (event: KeyboardEvent): void => {
      if (event.repeat || !inSettings(app.navigation.state.value)) return;
      if (!isBack(event, app.windowChrome.os)) return;
      if (document.querySelector(OVER_THE_PAGE) !== null) return;
      event.preventDefault();
      app.navigation.back();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [app]);

  const frame = useWindowFrame();
  useContextMenuGuard();
  const card = useRef<HTMLDivElement | null>(null);

  // A first launch opens on the welcome, under a strip that drags the window and holds its own buttons.
  if (welcome) {
    return (
      <div className="koe-window-welcome">
        <Welcome />
        <DragRegion className="koe-window-strip koe-window-welcome-strip">
          <WindowButtons side="left" frame={frame} />
          <span className="koe-window-strip-fill" />
          <WindowButtons side="right" frame={frame} />
        </DragRegion>
        <ResizeEdges frame={frame} />
        <ContextMenuHost />
      </div>
    );
  }

  const settings = inSettings(navigation);
  const collapsed = navigation.sidebarCollapsed;
  return (
    <div ref={root} className="koe-window" data-view={settings ? "settings" : "sessions"} data-sidebar-collapsed={collapsed}>
      <ConnectionAnnouncements />
      {!collapsed && (
        <>
          <div className="koe-window-sidebar-frame">
            <div ref={card} className="koe-window-sidebar" style={{ width: navigation.sidebarWidth }}>
              <DragRegion className="koe-window-card-top">
                <WindowButtons side="left" frame={frame} />
                <span className="koe-window-strip-fill" />
                <MainMenuButton />
                <CollapseButton />
              </DragRegion>
              <div className="koe-window-sidebar-body">{settings ? <SettingsSidebar /> : <Sidebar />}</div>
            </div>
          </div>
          <Separator
            orientation="vertical"
            value={navigation.sidebarWidth}
            min={SIDEBAR_WIDTH_RANGE.min}
            max={SIDEBAR_WIDTH_RANGE.max}
            step={16}
            label={t("sidebar_divider")}
            valueAt={(x) => x - (card.current?.getBoundingClientRect().left ?? root.current?.getBoundingClientRect().left ?? 0)}
            onChange={(width) => app.navigation.setSidebarWidth(width)}
          />
        </>
      )}
      <div className="koe-window-main">
        <DragRegion className="koe-window-strip">
          {collapsed && <WindowButtons side="left" frame={frame} />}
          {collapsed && <CollapseButton />}
          {collapsed && <MainMenuButton />}
          <SessionHeader />
          <WindowButtons side="right" frame={frame} />
        </DragRegion>
        {settings ? <SettingsContent /> : <SessionView />}
      </div>
      <ResizeEdges frame={frame} />
      <Slot id="window.watchers" ctx={{}} />
      <QuitDialog />
      <UnsavedDialog />
      <KeyboardShortcutsDialog />
      <ContextMenuHost />
    </div>
  );
}

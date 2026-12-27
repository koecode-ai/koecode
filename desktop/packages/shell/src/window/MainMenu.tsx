/*
 * The main menu of Linux and Windows, which have no menu bar: a button over the sidebar, beside the one that hides it
 * (GNOME's «placed above the sidebar list»), or at the start of the top strip, after the one that shows it, while the
 * sidebar is hidden. Its entries are `mainMenuModel`'s; F10 opens it, as in GNOME's apps, unless what has the focus
 * took the key (a terminal's program: htop and mc quit with it). And the keyboard shortcuts window it opens (Ctrl+?).
 */
import { useText } from "@koe/texts";
import { Fragment, useEffect, useRef, useState } from "react";
import { useApp, useStateValue } from "../hooks";
import { keyboardShortcutGroups } from "../keyboardShortcuts";
import { MAIN_MENU_KEY, hasMainMenu, mainMenuModel } from "../menu";
import { Dialog } from "../ui/Dialog";
import { IconButton } from "../ui/IconButton";
import { Menu, MenuItem, MenuSeparator } from "../ui/Menu";
import { overlayWindowOpen } from "../ui/overlayRegistry";

/** The main menu's button and its menu; nothing on macOS, whose menu is the system's. */
export function MainMenuButton() {
  const app = useApp();
  const t = useText();
  const button = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const os = app.windowChrome.os;

  // F10 on the way up: a terminal or a field that takes the key prevents its default, and keeps it.
  useEffect(() => {
    if (!hasMainMenu(os)) return;
    const onKey = (event: KeyboardEvent): void => {
      if (event.key !== MAIN_MENU_KEY || event.defaultPrevented || event.repeat) return;
      if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey || overlayWindowOpen()) return;
      event.preventDefault();
      button.current?.focus();
      setOpen(true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [os]);

  if (!hasMainMenu(os)) return null;
  const label = t("main_menu");
  return (
    <>
      <IconButton
        ref={button}
        className="koe-window-main-menu"
        icon="line.3.horizontal"
        label={label}
        title={`${label} (${MAIN_MENU_KEY})`}
        aria-haspopup="menu"
        aria-expanded={open}
        data-action="main-menu"
        onClick={() => setOpen((was) => !was)}
      />
      <Menu
        open={open}
        onClose={() => setOpen(false)}
        anchor={button}
        label={label}
        className="koe-main-menu koe-island-menu"
        // libadwaita's popover, centred under its button with its arrow; Fluent's flyout, lined up with it.
        align={os === "linux" ? "center" : "start"}
        arrow={os === "linux"}
      >
        {mainMenuModel(app).map((entry) => (
          <Fragment key={entry.id}>
            {entry.separatorBefore === true && <MenuSeparator />}
            <MenuItem label={entry.text} icon={entry.icon} shortcut={entry.shortcut?.label} data={{ "data-entry": entry.id }} onSelect={() => entry.run()} />
          </Fragment>
        ))}
      </Menu>
    </>
  );
}

/**
 * The keyboard shortcuts window (the main menu's «Atajos de teclado», Ctrl+?): what moves between sessions, which
 * had only the Window menu to be found in, and the rest of the window's keys, by group, each key in its keycap.
 */
export function KeyboardShortcutsDialog() {
  const app = useApp();
  const t = useText();
  const shown = useStateValue(app.keyboardShortcuts);
  if (!shown) return null;
  const close = (): void => app.hideKeyboardShortcuts();
  const groups = keyboardShortcutGroups(app);
  return (
    <Dialog
      open
      title={t("keyboard_shortcuts")}
      data-dialog="keyboard-shortcuts"
      width={760}
      primary={{ label: t("close"), onAction: close }}
      cancel={{ onAction: close, buttonless: true }}
    >
      <div className="koe-shortcuts">
        {/* Two columns, so the whole table fits without scrolling: the window's keys and the sessions', then the panels'
            and editing. */}
        {[groups.filter((group) => group.id === "general" || group.id === "sessions"), groups.filter((group) => group.id === "panels" || group.id === "edit")].map((column, at) => (
          <div key={at} className="koe-shortcuts-column">
            {column.map((group) => (
              <section key={group.id} className="koe-shortcuts-group" data-group={group.id}>
                <h3 className="koe-shortcuts-title">{group.title}</h3>
                <dl className="koe-shortcuts-rows">
                  {group.rows.map((row) => (
                    <div key={row.id} className="koe-shortcuts-row" data-shortcut={row.id}>
                      <dt>{row.text}</dt>
                      <dd>
                        {row.keys.map((combination, index) => (
                          <span key={combination} className="koe-shortcuts-combination">
                            {index > 0 && <span className="koe-shortcuts-or">{t("shortcuts_or")}</span>}
                            {keysOf(combination).map((key, place) => (
                              <kbd key={place}>{key}</kbd>
                            ))}
                          </span>
                        ))}
                      </dd>
                    </div>
                  ))}
                </dl>
              </section>
            ))}
          </div>
        ))}
      </div>
    </Dialog>
  );
}

/** The keys of a combination written with `+` (`Ctrl+Shift+Tab`); a `+` key of its own stays one (`Ctrl++`). */
export function keysOf(combination: string): string[] {
  return combination.split(/\+(?!$)/u);
}

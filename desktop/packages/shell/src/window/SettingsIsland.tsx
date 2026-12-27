/*
 * Settings' header, in the strip over the centre as the session's (window/SessionHeader.tsx): the back button, an
 * island of its own, and the breadcrumbs' island after it, with the gear («Ajustes › Motores › studio»). What they say
 * is the stack's (`settingsIsland`), and every way back is one operation of it (`Navigation.back`): the button, the
 * keys (Window) and the stack's menu, which holding the button down or a right click on it opens.
 */
import { useText } from "@koe/texts";
import { Fragment, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent, useCallback, useEffect, useRef } from "react";
import { type ContextMenuEntry, useContextMenu, useOpenContextMenu } from "../contextMenu";
import { engineName } from "../engineName";
import { GUIDE_TARGET_ID, type NavTarget, SETTINGS_CATEGORY_GUIDE_PAGES, SETTINGS_CATEGORY_TITLES } from "../feature";
import { useApp, useClientState, useNavigation, useSession, useStateValue } from "../hooks";
import { Icon } from "../icons/Icon";
import { settingsSection, type SettingsEntry } from "../navigation";
import { type Crumb, type PlaceBelow, settingsIsland } from "../settingsIsland";
import { DragRegion } from "../ui/DragRegion";
import { IconButton } from "../ui/IconButton";
import { contextMenuPointOf } from "../ui/roving";
import { backShortcut } from "../windowActions";
import { shownCategory } from "./SettingsArea";

/** The gear's size, as the project's badge in the session's title. */
const GEAR_SIZE = 14;

/** How long the back button is held before it shows the stack. */
export const BACK_HOLD_MS = 500;

export function SettingsIsland() {
  const app = useApp();
  const t = useText();
  const navigation = useNavigation();
  const client = useClientState();
  const session = useSession(navigation.selected);
  const unlisted = useStateValue(app.composition.unlistedEngineNames);
  const nameOf = (entry: SettingsEntry): string => {
    switch (entry.kind) {
      case "section":
        return t(SETTINGS_CATEGORY_TITLES[shownCategory(app.composition, entry.id)]);
      case "engine": {
        const engine = client.engine(entry.id);
        return engine !== undefined ? engineName(engine, t) : (unlisted.get(entry.id) ?? t("engine_fallback_name"));
      }
      default:
        return entry.id;
    }
  };
  const { crumbs, below } = settingsIsland(navigation, { settings: t("settings"), base: session?.name ?? t("navigation_home"), entry: nameOf });
  const category = shownCategory(app.composition, settingsSection(navigation) ?? navigation.lastSection);
  const guide: NavTarget = { kind: "target", targetId: GUIDE_TARGET_ID, data: SETTINGS_CATEGORY_GUIDE_PAGES[category] };

  return (
    <DragRegion className="koe-session-header" data-screen="settings">
      <div className="koe-session-islands koe-settings-islands">
        <BackButton below={below} />
        <div className="koe-session-title koe-settings-crumbs" data-island="title">
          <Icon name="gearshape" size={GEAR_SIZE} className="koe-settings-crumbs-gear" />
          {crumbs.map((crumb, index) => (
            <Fragment key={index}>
              {index > 0 && <Icon name="chevron.right" size={10} className="koe-session-title-separator" />}
              <CrumbText crumb={crumb} />
            </Fragment>
          ))}
          {app.canNavigate(guide) && (
            <IconButton icon="questionmark.circle" size="sm" label={t("guide_open_page", t(SETTINGS_CATEGORY_TITLES[category]))}
              data-action="open-guide-page" onClick={() => app.navigate(guide)} />
          )}
        </div>
      </div>
    </DragRegion>
  );
}

/** A breadcrumb: a button while it goes up to its level; «Ajustes» and the page shown are only read. */
function CrumbText({ crumb: { title, up, current } }: { crumb: Crumb }) {
  const app = useApp();
  if (up === undefined) {
    return (
      <span className="koe-settings-crumb" data-crumb="" aria-current={current ? "page" : undefined}>
        {title}
      </span>
    );
  }
  return (
    <button type="button" className="koe-settings-crumb" data-crumb="" onClick={() => app.navigation.up(up)}>
      {title}
    </button>
  );
}

/** The back button: a press goes one level back; held down, or with the right button, it shows the places below. */
function BackButton({ below }: { below: readonly PlaceBelow[] }) {
  const app = useApp();
  const t = useText();
  const openMenu = useOpenContextMenu();
  const entries = useCallback(
    (): readonly ContextMenuEntry[] =>
      below.map(({ title, steps }) => ({ kind: "item", id: `back-${steps}`, text: title, data: { "data-back-steps": String(steps) }, run: () => app.navigation.back(steps) })),
    [app, below],
  );
  const menu = useContextMenu(entries);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  /** The press under way showed the menu: letting go of it is not a press. */
  const held = useRef(false);
  const release = (): void => clearTimeout(timer.current);
  useEffect(() => () => clearTimeout(timer.current), []);

  const place = below[0]?.title;
  if (place === undefined) return null;
  return (
    <IconButton
      icon="chevron.left"
      label={t("back_to", place)}
      title={t("back_to_shortcut", place, backShortcut(app.windowChrome.os))}
      data-island="back"
      data-action="back"
      onPointerDown={(event: ReactPointerEvent<HTMLButtonElement>) => {
        release();
        held.current = false;
        if (event.button !== 0) return;
        const button = event.currentTarget;
        timer.current = setTimeout(() => {
          held.current = true;
          openMenu(entries(), contextMenuPointOf(button));
        }, BACK_HOLD_MS);
      }}
      onPointerUp={release}
      onPointerLeave={release}
      onPointerCancel={release}
      onClick={() => {
        release();
        if (!held.current) app.navigation.back();
        held.current = false;
      }}
      onContextMenu={(event: ReactMouseEvent<HTMLButtonElement>) => {
        release();
        // A finger held down is also a context menu for the system: the stack is already on screen.
        if (held.current) event.preventDefault();
        else menu.onContextMenu(event);
      }}
      onKeyDown={(event: ReactKeyboardEvent<HTMLButtonElement>) => {
        // A key's click has no press before it.
        held.current = false;
        menu.onKeyDown(event);
      }}
    />
  );
}

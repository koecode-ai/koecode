/*
 * The session's header, in the strip over the centre (the Mac's toolbar over the detail, apple/macOS/ContentView.swift):
 * islands together in the centre of the row, as Xcode's toolbar: the title, «Project › Session» or the session's name
 * alone, and after it the capsule of the focused panel (`panelIsland`; its tab's own actions in the slot
 * `session.islandActions`). Each island carries
 * `data-island`; the system's look for buttons in a title bar (libadwaita's header bar on Linux, Fluent's on Windows)
 * is the stylesheet's. The title (the slot `session.title`) is an island of two parts pressed apart, as Xcode's
 * scheme and destination: the project, which opens the project's actions, and the session, which opens the session's,
 * its row's own. With nothing in that slot, the title alone.
 *
 * Koe's session wears its fox before its name, at the badge's size (16 px, one per art pixel). A session Koe looks
 * after (its footprint, `Session.koe_footprint` `koe`) wears the fox without paws after its name, as in its sidebar row.
 */
import { type SessionRef, hasKoeFootprint, isKoe, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import type { Project, Session } from "@koecode/koewire";
import type { SessionTabId, TabContribution } from "../feature";
import { useApp, useCanCall, useClientState, useNavigation, useSession, useStateValue } from "../hooks";
import { CLOSE_PANEL_TEXT } from "../panelCommands";
import { drawnPanels, hiddenTabs } from "../panelGestures";
import { hasIslandCapsule, panelIsland } from "../panelIsland";
import { APP_NAME } from "../menu";
import { inSettings } from "../navigation";
import { DragRegion } from "../ui/DragRegion";
import { Icon } from "../icons/Icon";
import { IconButton } from "../ui/IconButton";
import { KoeFootprintMark, KoeFox } from "../ui/KoeFox";
import { ProjectBadge } from "./ProjectBadge";
import { visibleTabs } from "./SessionView";
import { SettingsIsland } from "./SettingsIsland";
import { Slot } from "./Slot";

/** The badge's size beside the title (the Mac's `ProjectIconView(size: 16)` in the toolbar). */
const TITLE_BADGE_SIZE = 16;

/** The panel's mark at the start of the capsule: smaller than the buttons' symbols. */
const CAPSULE_MARK_SIZE = 13;

/**
 * The strip's centre while a session is shown: its title and, after it, the island's capsule of the focused panel
 * (`panelIsland`, the one table): the panel's mark, small and grey, with two panels or more on screen; the focused tab's
 * own actions (the slot `session.islandActions`); and «Cerrar panel» (`closeFocused`) with two panels or more. Nothing
 * when the table gives nothing (one panel showing Files). In Settings, its island (window/SettingsIsland.tsx); without
 * a session, the app's name.
 */
export function SessionHeader() {
  const app = useApp();
  const t = useText();
  const navigation = useNavigation();
  const canCall = useCanCall();
  const state = useClientState();
  // The panels' container as the session view measured it: the island counts the panels on screen in it.
  const container = useStateValue(app.panelsSize);
  const ref = navigation.selected;
  const session = useSession(ref);
  if (inSettings(navigation)) return <SettingsIsland />;
  if (ref === null || session === undefined) {
    return (
      <DragRegion className="koe-screen-title-row" data-screen="start">
        <span className="koe-screen-title">{APP_NAME}</span>
      </DragRegion>
    );
  }

  const engine = state.engine(ref.engineId);
  const project = session.projectId === undefined ? undefined : engine?.state.projects.get(session.projectId);
  const tabs = visibleTabs(app.composition, ref, session, canCall, app.context);
  const hidden = hiddenTabs(tabs.map((tab) => tab.id));
  // The focused panel's island: its tab's own actions, and the panel's mark and «Cerrar panel» with several panels.
  const island = panelIsland(drawnPanels(navigation.layouts[refKey(ref)], hidden), container);
  const focused = island.tab;
  const tabOf = (id: SessionTabId | undefined): TabContribution | undefined => tabs.find((tab) => tab.id === id);
  const mark = tabOf(island.icon);
  const closeView = (tab: SessionTabId): void => app.navigation.changePanels(ref, hidden, { kind: "closeView", tab });
  const closePanel = (): void => app.navigation.changePanels(ref, hidden, { kind: "closeFocused" });

  return (
    <DragRegion className="koe-session-header" data-ref={refKey(ref)} data-focus-tab={focused}>
      <Slot id="session.closer" ctx={{ ref }} />
      <div className="koe-session-islands">
        {app.composition.slot("session.title").length > 0 ? (
          <Slot id="session.title" ctx={{ ref }} />
        ) : (
          <span className="koe-session-title" data-island="title">
            <SessionTitleContent sessionRef={ref} session={session} project={project} />
          </span>
        )}
        <div className="koe-session-header-actions">
          {hasIslandCapsule(island) && (
            <div
              className="koe-session-pair koe-session-capsule"
              data-island="capsule"
              data-tab={focused}
              role="group"
            >
              {/* The panel's mark: not a button, and not read (each button says what it does). */}
              {mark !== undefined && (
                <span className="koe-session-capsule-mark" data-tab={mark.id} aria-hidden="true">
                  <Icon name={mark.icon} size={CAPSULE_MARK_SIZE} />
                </span>
              )}
              {island.actions.length > 0 && <Slot id="session.islandActions" ctx={{ ref, actions: island.actions, closeView }} />}
              {island.closePanel && (
                <>
                  {island.actions.length > 0 && <span className="koe-session-pair-separator" aria-hidden="true" />}
                  <IconButton icon="xmark" label={t(CLOSE_PANEL_TEXT)} data-action="close-panel" onClick={closePanel} />
                </>
              )}
            </div>
          )}
        </div>
      </div>
    </DragRegion>
  );
}

/** «Project › Session», or the session's name alone; Koe's fox before it and Koe's footprint after it. */
export function SessionTitleContent({ sessionRef, session, project }: { sessionRef: SessionRef; session: Session; project: Project | undefined }) {
  return (
    <>
      {project !== undefined && (
        <>
          <ProjectBadge engineId={sessionRef.engineId} project={project} name={project.name} size={TITLE_BADGE_SIZE} />
          <span className="koe-session-title-project">{project.name}</span>
          <Icon name="chevron.right" size={10} className="koe-session-title-separator" />
        </>
      )}
      {isKoe(session) && <KoeFox paws className="koe-session-title-fox" />}
      <SessionTitleSession session={session} />
    </>
  );
}

/** The session name and optional footprint, beside the separate avatar. */
export function SessionTitleSession({ session }: { session: Session }) {
  const t = useText();
  return (
    <>
      <span className="koe-session-title-name">{session.name}</span>
      {hasKoeFootprint(session) && <KoeFootprintMark label={t("koe_footprint_mark")} className="koe-session-title-footprint" />}
    </>
  );
}

import { waitingCount } from "@koe/state";
import { useText } from "@koe/texts";
import { useClientState } from "../hooks";
import type { TextKey } from "../feature";
import type { IconName } from "../icons/symbols";
import type { SidebarListView } from "../navigation";
import { SIDEBAR_LIST_VIEWS } from "../navigation";
import { badgeLabel } from "../ui/Badge";
import { Segmented, type SegmentedItem } from "../ui/Segmented";

/** Each list's name, as the Mac's `SharedSessionListFilter.title` (apple/Shared/Views/SessionListFilterViews.swift). */
export const SIDEBAR_LIST_TITLES: Readonly<Record<SidebarListView, TextKey>> = {
  projects: "projects",
  active: "filter_active_sessions",
  inbox: "waiting_list",
};

/** Each list's symbol, filled when selected (SessionListFilterViews.swift). */
export function sidebarListSymbol(view: SidebarListView, selected: boolean): IconName {
  switch (view) {
    case "projects":
      return selected ? "folder.fill" : "folder";
    case "active":
      return selected ? "bolt.fill" : "bolt";
    case "inbox":
      return selected ? "tray.full" : "tray";
  }
}

/**
 * The Mac's compact selector of the sidebar's three lists (`SessionListFilterSelector`, SessionListFilterViews.swift:
 * 30-101): three icons on a faint rounded track, the selected one in the accent colour on an accent tint. Each
 * segment's tooltip is its list's name; the group is «Vista de la lista». «Lo que te espera» carries how many things
 * wait, the sum of the lists of the engines connected (`waitingCount`), as a red badge on its symbol's corner and in
 * its accessible name («Lo que te espera, 4»), and nothing at all while none waits.
 */
export function SidebarListSelector({ value, onChange }: { value: SidebarListView; onChange: (view: SidebarListView) => void }) {
  const t = useText();
  const waiting = waitingCount(useClientState());
  const items: SegmentedItem<SidebarListView>[] = SIDEBAR_LIST_VIEWS.map((view) => ({
    value: view,
    label: t(SIDEBAR_LIST_TITLES[view]),
    icon: sidebarListSymbol(view, view === value),
    ...(view === "inbox" ? { badge: waiting } : {}),
    attributes: {
      title: t(SIDEBAR_LIST_TITLES[view]),
      "aria-label": view === "inbox" ? badgeLabel(t, t(SIDEBAR_LIST_TITLES[view]), waiting) : t(SIDEBAR_LIST_TITLES[view]),
      "data-list": view,
      ...(view === "inbox" ? { "data-count": waiting } : {}),
    },
  }));
  return <Segmented className="koe-sidebar-list-selector" size="sm" aria-label={t("session_list_view_picker")} items={items} value={value} onChange={onChange} />;
}

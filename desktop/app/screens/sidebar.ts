/*
 * The sidebar's screens, each to put beside the Mac's (Mac references: `mac-sidebar-*` of
 * apple/macOSTests/ViewCaptureTests.swift, `barra-lateral-mac.png`, `pie-barra-mac.png`): its three lists, the inside
 * of a project, the foot in each state of the devices, the rows' menus and «+»'s menu (its two forms: newSession.ts).
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { refKey } from "@koe/state";
import type { ScreenContext } from "./harness";
import { FakeContextMenu } from "@koe/shell";
import { LIGHTHOUSE, ORBIT, ORBIT_MAIN, PIXEL_GARDEN, SAMS_PHONE, SAMS_TABLET, type SampleWorld } from "./sample";
import type { ScreenEntry } from "./screens";

/** The list the sidebar opens on, as the app keeps it (`store/shell.json`). */
export function sidebarList(world: SampleWorld, view: "projects" | "active" | "inbox"): void {
  world.stores["shell"] = { ...world.stores["shell"], sidebarList: view };
}

/** Enters Orbit Notes in the sidebar and waits for its main session, first and apart. */
export async function insideOrbit(ctx: ScreenContext): Promise<void> {
  await ctx.waitFor(`.koe-project-row[data-project-id="${ORBIT}"]`);
  ctx.app.navigation.enterProject(OWN_ENGINE_ID, ORBIT);
  await ctx.waitFor('[data-list="project"] .koe-project-main .koe-session-row');
}

/** The row of session `sessionId` of the own engine. */
export function sessionRow(sessionId: string): string {
  return `.koe-session-row[data-ref="${refKey({ engineId: OWN_ENGINE_ID, sessionId })}"]`;
}

/** Opens the app's own menu of the row `selector` from the keyboard (the context-menu key), and waits for it. */
export async function rowMenu(ctx: ScreenContext, selector: string): Promise<void> {
  const row = await ctx.waitFor(selector);
  row.focus();
  row.dispatchEvent(new KeyboardEvent("keydown", { key: "ContextMenu", bubbles: true, cancelable: true }));
  await ctx.waitFor('[role="menu"] [role^="menuitem"]');
}

/** Right-clicks the middle of `selector`, as the pointer does (pointerdown, then contextmenu): the app's context menu. */
export async function rightClick(ctx: ScreenContext, selector: string): Promise<void> {
  const row = await ctx.waitFor(selector);
  await ctx.settle();
  const box = row.getBoundingClientRect();
  const point = { clientX: Math.round(box.left + box.width / 2), clientY: Math.round(box.top + box.height / 2) };
  row.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, cancelable: true, button: 2, pointerType: "mouse", ...point }));
  row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, button: 2, ...point }));
  await ctx.waitUntil(() => document.querySelector('.koe-ui-menu[role="menu"]') !== null, "the context menu");
  await ctx.settle();
}

/**
 * «Icono…» of project `projectId`'s menu (the system's, by right click): its grid of icons beside the row, which is
 * marked. Neither the keyboard nor the pointer has moved in it, so only the project's icon shows marked.
 */
async function iconPicker(ctx: ScreenContext, projectId: string): Promise<void> {
  await rightClick(ctx, `.koe-project-row[data-project-id="${projectId}"]`);
  const menu = ctx.app.contextMenu;
  if (!(menu instanceof FakeContextMenu)) throw new Error("the harness's context menu is not the double");
  menu.choose("icon");
  await ctx.waitFor(".koe-project-icon-picker [data-action='picture']");
  await ctx.settle();
}

/** Chooses `id` in project `projectId`'s menu (the system's, by right click) and waits for what it opens. */
export async function projectMenuChoice(ctx: ScreenContext, projectId: string, id: string, shows: string): Promise<void> {
  await rightClick(ctx, `.koe-project-row[data-project-id="${projectId}"]`);
  const menu = ctx.app.contextMenu;
  if (!(menu instanceof FakeContextMenu)) throw new Error("the harness's context menu is not the double");
  menu.choose(id);
  await ctx.waitFor(shows);
  await ctx.settle();
}

/** The foot with the phones in one state: none paired, one paired but away, one connected. */
function footerScreen(name: string, devices: (world: SampleWorld) => void, state: string): ScreenEntry {
  return {
    name,
    sample: devices,
    open: async (ctx) => {
      await ctx.waitFor(`.koe-sidebar-footer .koe-device-indicator[data-state="${state}"]`);
    },
  };
}

/** The projects list with `count` things waiting in «Lo que te espera» (copies of the sample's permission). */
function inboxCountScreen(count: number): ScreenEntry {
  return {
    name: `sidebar-inbox-count-${count}`,
    sample: (world) => {
      sidebarList(world, "projects");
      const [permission] = world.waiting;
      world.waiting = permission === undefined ? [] : Array.from({ length: count }, (_, index) => ({ ...permission, id: `w-count-${index}` }));
    },
    open: async (ctx) => {
      await ctx.waitFor(`.koe-sidebar-list-selector [data-list="inbox"][data-count="${count}"]`);
    },
  };
}

export const SIDEBAR_SCREENS: readonly ScreenEntry[] = [
  // The projects list: a picture, a symbol, a monogram, a project without sessions, then the sessions
  // outside any project with their folder.
  {
    name: "sidebar-projects",
    sample: (world) => sidebarList(world, "projects"),
    open: async (ctx) => {
      await ctx.waitFor('[data-list="projects"] .koe-project-row img.koe-badge-image');
      await ctx.waitFor(".koe-loose-sessions .koe-session-row");
    },
  },
  // The running sessions under their project, then the loose ones.
  {
    name: "sidebar-activity",
    sample: (world) => sidebarList(world, "active"),
    open: async (ctx) => {
      await ctx.waitFor('.koe-session-group[data-list="active"] .koe-session-row');
    },
  },
  // «Lo que te espera» as the engine lists it: a session waiting on a permission, answered from its row.
  {
    name: "sidebar-inbox",
    sample: (world) => sidebarList(world, "inbox"),
    open: async (ctx) => {
      await ctx.waitFor('.koe-waiting .koe-inbox-item[data-reason="permission"] .koe-inbox-answer');
    },
  },
  // Inside Orbit Notes: «‹ Projects», no selector, the main session first and apart.
  { name: "sidebar-in-project", open: insideOrbit },
  // The count of «Lo que te espera» over the projects list, as the Mac's red badge on the tray's corner: nothing with
  // nothing waiting, a number, and «99+» above 99.
  inboxCountScreen(0),
  inboxCountScreen(4),
  inboxCountScreen(120),
  // The foot: Koe's band, the devices row and Settings, with no phone paired, one away and one connected.
  footerScreen(
    "footer-unpaired",
    (world) => {
      world.devices.devices.length = 0;
    },
    "not_paired",
  ),
  footerScreen(
    "footer-disconnected",
    (world) => {
      world.devices.devices.splice(0, world.devices.devices.length, SAMS_TABLET);
    },
    "disconnected",
  ),
  footerScreen(
    "footer-connected",
    (world) => {
      world.devices.devices.splice(0, world.devices.devices.length, SAMS_PHONE);
    },
    "connected",
  ),
  // The menu of a running session at its project's root, from the keyboard: the app's own menu at the row.
  // The connection may set Koe's footprint (Linux's role), so it offers «Llévala tú, Koe».
  {
    name: "session-menu",
    sample: (world) => {
      world.linuxRole = true;
      sidebarList(world, "active");
    },
    open: (ctx) => rowMenu(ctx, sessionRow(ORBIT_MAIN)),
  },
  // The menu of a project row by right click, the system's as on the Mac: rename, the colour submenu, «Icono…»,
  // «Agente del proyecto» and delete.
  {
    name: "project-menu",
    open: (ctx) => rightClick(ctx, `.koe-project-row[data-project-id="${ORBIT}"]`),
  },
  // «Icono…» of Lighthouse, which has a symbol: the grid in rows of seven, its icon marked; «Imagen
  // personalizada…» under it.
  { name: "project-icon", open: (ctx) => iconPicker(ctx, LIGHTHOUSE) },
  // «Icono…» of Pixel Garden, which has a picture: no icon marked; «Quitar imagen personalizada» too.
  { name: "project-icon-picture", open: (ctx) => iconPicker(ctx, PIXEL_GARDEN) },
  // «Renombrar proyecto» from that menu: the Mac's alert with a field, the name selected in a field as wide as it,
  // Cancel and «Renombrar» in two equal halves.
  { name: "project-rename", open: (ctx) => projectMenuChoice(ctx, ORBIT, "rename", ".koe-project-rename input.koe-project-rename-field") },
  // «Eliminar proyecto» from that menu: the Mac's question, «Conservar las demás» apart, Cancel and «Eliminar todo».
  { name: "project-delete", open: (ctx) => projectMenuChoice(ctx, ORBIT, "delete", ".koe-project-delete .koe-ui-dialog-primary") },
  // «+» at the top level: «New session» and «New project».
  {
    name: "new-menu",
    open: async (ctx) => {
      await ctx.click('.koe-sidebar-header [data-action="new-menu"]');
      await ctx.waitFor('[role="menu"] [data-action="new-project"]');
    },
  },
];

/*
 * The sidebar rows' own menus: a running session, a project's main session, a
 * loose session and a project row, by the right button (the app's context menu, never the browser's) and by the keyboard
 * (the same entries at the row); what each item sends to the engine; nothing that needs a disconnected engine.
 * Koe's band menu is checked in KoeBandTest. Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { FakeRpcError, KoeWireFixtures, readParams } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type Project, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type FakeContextMenu, PROJECT_ICONS, projectIconName } from "../../shell/src/index";
import { type Mounted, P_APP, P_REMOTE, P_WEB, REMOTE, SHARED, S_APP_2, S_LOOSE, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { type DeviceSystem, newSessionForm, noticesOf, sessionsFeature, setDeviceSystem } from "../src/index";
import { PROJECT_ICON_COLUMNS, type PickerSpot, pickerMove } from "../src/manage/ProjectIconPicker";
import { RENAME_PROJECT_DIALOG_WIDTH } from "../src/manage/ProjectMenu";

afterEach(cleanup);

const es = createTexts("es").t;

const APP_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const LOOSE = sessionRef(OWN_ENGINE_ID, S_LOOSE);

/**
 * Two engines that take project changes; «koecode app» has «app main» as its main session, «web» is rooted at «web
 * main»'s folder, with `web`'s fields over it.
 */
async function rig(web: Partial<Project> = {}): Promise<Mounted> {
  const e = await twoEngines();
  e.own.host.projects = [
    { ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), mainSessionId: SHARED, rootDirectory: "/Users/dev/app main" },
    { ...KoeWireFixtures.project(P_WEB, { name: "web" }), rootDirectory: "/Users/dev/web main/", ...web },
  ];
  e.own.store.reload();
  const m = await mount({ features: [sessionsFeature], engines: e });
  await m.settle();
  return m;
}

const native = (m: Mounted): FakeContextMenu => m.app.contextMenu as FakeContextMenu;

/** The row of `ref`, inside its project when it has one. */
function sessionRow(m: Mounted, ref: SessionRef, projectId?: string): HTMLElement {
  act(() => (projectId === undefined ? m.app.navigation.leaveProject() : m.app.navigation.enterProject(ref.engineId, projectId)));
  return one(m.container, `.koe-session-row[data-ref="${refKey(ref)}"]`);
}

/** The row of project `projectId` (unique across the two engines' doubles), in the projects list. */
function projectRow(m: Mounted, projectId: string): HTMLElement {
  act(() => m.app.navigation.leaveProject());
  return one(m.container, `.koe-project-row[data-project-id="${projectId}"]`);
}

async function rightClick(m: Mounted, element: HTMLElement): Promise<boolean> {
  const shown = fireEvent.contextMenu(element, { clientX: 7, clientY: 9 });
  await m.settle();
  return shown;
}

describe("RowMenusTest", () => {
  it("a running session at its project's root: the Mac's items in its order, «Convertir en principal» makes it main", async () => {
    const m = await rig();
    expect(await rightClick(m, sessionRow(m, WEB, P_WEB)), "the browser's menu never shows").toBe(false);
    expect(native(m).ids()).toEqual(["koe-give", "make-main", "duplicate", "close", "-", "clear", "delete"]);
    expect(native(m).texts()).toEqual([es("koe_footprint_give"), es("make_main_session"), es("duplicate_session"), es("close_session"), es("clear_context"), es("delete_session")]);
    expect(native(m).item("delete")?.destructive).toBe(true);
    act(() => native(m).choose("make-main"));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectUpdate.name).map((call) => call.paramsOf(RpcMethods.ProjectUpdate))).toEqual([
      { projectId: P_WEB, mainSessionId: S_WEB },
    ]);
  });

  it("a project's main session: «Llévala tú, Koe» and «Hecho» first, no «Convertir en principal» and never «Eliminar»; «Duplicar» opens «Nueva sesión»", async () => {
    const m = await rig();
    await rightClick(m, sessionRow(m, APP_MAIN, P_APP));
    expect(native(m).ids()).toEqual(["koe-give", "dismiss", "duplicate", "close", "-", "clear"]);
    act(() => native(m).choose("duplicate"));
    await m.settle();
    expect(newSessionForm(m.app.client).state.value).toEqual({ agent: "claude_code", engineId: OWN_ENGINE_ID, inProject: true, name: es("session_copy_name", "app main"), projectId: P_APP });
  });

  it("a loose session and a stopped one: no project items; «Iniciar» kept, «Limpiar contexto» disabled", async () => {
    const m = await rig();
    await rightClick(m, sessionRow(m, LOOSE));
    expect(native(m).ids()).toEqual(["koe-give", "duplicate", "close", "-", "clear", "delete"]);
    native(m).dismiss();
    await rightClick(m, sessionRow(m, sessionRef(OWN_ENGINE_ID, S_APP_2), P_APP));
    expect(native(m).ids()).toEqual(["duplicate", "start", "-", "clear", "delete"]);
    expect(native(m).item("clear")?.enabled).toBe(false);
    // «Eliminar» asks first, with the session's name.
    act(() => native(m).choose("delete"));
    await m.settle();
    expect(one(document.body, ".koe-confirm .koe-confirm-message").textContent).toBe(es("delete_session_confirm_named", "app tests"));
  });

  it("a project: «Renombrar», «Color», «Icono…», then «Eliminar proyecto» apart", async () => {
    const m = await rig();
    expect(await rightClick(m, projectRow(m, P_WEB))).toBe(false);
    const ids = native(m).ids();
    // The icons and the pictures are in «Icono…»'s grid, not rows of the menu.
    expect(ids.filter((id) => !id.includes(":"))).toEqual(["rename", "color", "icon", "agent", "-", "open-folder", "-", "delete"]);
    expect(ids.filter((id) => id.startsWith("color:"))).toEqual(["blue", "purple", "pink", "red", "orange", "yellow", "green", "teal", "gray"].map((c) => `color:${c}`));
    expect(native(m).item("icon")?.text).toBe(es("project_icon_choose"));
    expect(native(m).texts().slice(0, 3)).toEqual([es("rename_project"), es("project_color"), es("engine_color_blue")]);
    expect(native(m).item("delete")?.text).toBe(es("delete_project"));
    // A colour goes to the engine.
    act(() => native(m).choose("color:red"));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectUpdate.name).map((call) => call.paramsOf(RpcMethods.ProjectUpdate))).toEqual([{ projectId: P_WEB, color: "red" }]);

    // Renaming asks for the new name.
    await rightClick(m, projectRow(m, P_WEB));
    act(() => native(m).choose("rename"));
    await m.settle();
    const field = one(document.body, ".koe-project-rename input");
    fireEvent.change(field, { target: { value: "web site" } });
    fireEvent.click(one(document.body, ".koe-project-rename .koe-ui-dialog-primary"));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectUpdate.name).at(-1)?.paramsOf(RpcMethods.ProjectUpdate)).toEqual({ projectId: P_WEB, name: "web site" });
  });

  it("«Renombrar proyecto» is the Mac's alert with a field: narrow, the name selected in a field as wide as it, Cancel and «Renombrar»; an empty name cannot be sent", async () => {
    const m = await rig();
    await rightClick(m, projectRow(m, P_WEB));
    act(() => native(m).choose("rename"));
    await m.settle();
    const dialog = one(document.body, ".koe-project-rename");
    expect(dialog.style.getPropertyValue("--koe-ui-dialog-w")).toBe(`${RENAME_PROJECT_DIALOG_WIDTH}px`);
    const field = one(dialog, "input.koe-project-rename-field") as HTMLInputElement;
    expect(document.activeElement).toBe(field);
    expect([field.selectionStart, field.selectionEnd]).toEqual([0, "web".length]);
    expect(all(dialog, ".koe-ui-dialog-actions button").map((button) => button.textContent)).toEqual([es("cancel"), es("rename")]);
    fireEvent.change(field, { target: { value: "  " } });
    expect(one(dialog, ".koe-ui-dialog-primary").hasAttribute("disabled")).toBe(true);
    fireEvent.click(one(dialog, ".koe-ui-dialog-cancel"));
    await m.settle();
    expect(document.body.querySelector(".koe-project-rename")).toBeNull();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectUpdate.name)).toEqual([]);
  });

  it("a project of this computer's engine opens its root folder in the file manager, named as the system names it; a failure says so", async () => {
    const m = await rig();
    const opened: string[] = [];
    let works = true;
    const device: DeviceSystem = {
      copy: () => Promise.resolve(),
      open: () => Promise.resolve(),
      openFolder: (path) => {
        if (!works) return Promise.reject(new Error("no file manager"));
        opened.push(path);
        return Promise.resolve();
      },
    };
    setDeviceSystem(m.app.client, device);
    await rightClick(m, projectRow(m, P_WEB));
    const text = { macos: "Abrir en Finder", windows: "Abrir en el Explorador", linux: "Abrir en el gestor de archivos" }[m.app.windowChrome.os];
    expect(native(m).item("open-folder")?.text).toBe(text);
    act(() => native(m).choose("open-folder"));
    await m.settle();
    expect(opened).toEqual(["/Users/dev/web main/"]);

    works = false;
    await rightClick(m, projectRow(m, P_WEB));
    act(() => native(m).choose("open-folder"));
    await m.settle();
    expect(JSON.stringify(noticesOf(m.app.client).state.value)).toContain(es("project_open_folder_failed"));
  });

  it("a remote engine's project offers no «Abrir en Finder»: its folder is not on this computer", async () => {
    const m = await rig();
    await rightClick(m, projectRow(m, P_REMOTE));
    expect(native(m).last === null ? [] : native(m).ids()).not.toContain("open-folder");
  });

  it("«Eliminar proyecto» asks with the Mac's two choices and Cancel; keeping the others deletes only the main session", async () => {
    const m = await rig();
    await rightClick(m, projectRow(m, P_APP));
    act(() => native(m).choose("delete"));
    await m.settle();
    const dialog = one(document.body, ".koe-project-delete");
    expect(one(dialog, ".koe-confirm-message").textContent).toBe(es("delete_project_confirm"));
    expect(all(dialog, "button").map((button) => button.textContent)).toEqual(
      expect.arrayContaining([es("delete_project_and_sessions"), es("delete_project_keep_sessions"), es("cancel")]),
    );
    // Cancel sends nothing.
    fireEvent.click(one(dialog, ".koe-ui-dialog-cancel"));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectDelete.name)).toEqual([]);

    await rightClick(m, projectRow(m, P_APP));
    act(() => native(m).choose("delete"));
    await m.settle();
    fireEvent.click(one(document.body, ".koe-project-delete-keep"));
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectDelete.name).map((call) => call.paramsOf(RpcMethods.ProjectDelete))).toEqual([{ projectId: P_APP }]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionDelete.name).map((call) => call.paramsOf(RpcMethods.SessionDelete).sessionId)).toEqual([SHARED]);
  });

  it("«Eliminar todo» pressed with a pointer that moves a few pixels still deletes the project: the press never drags the row behind the dialog", async () => {
    const m = await rig();
    await rightClick(m, projectRow(m, P_APP));
    act(() => native(m).choose("delete"));
    await m.settle();
    const button = one(document.body, ".koe-project-delete .koe-ui-dialog-primary");
    const pointer = { pointerId: 1, isPrimary: true, pointerType: "mouse" };
    act(() => {
      fireEvent.pointerDown(button, { ...pointer, button: 0, buttons: 1, clientX: 600, clientY: 400 });
      fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: 604, clientY: 402 });
      fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: 608, clientY: 404 });
      fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: 608, clientY: 404 });
      fireEvent.click(button);
    });
    await m.settle();
    expect(document.documentElement.hasAttribute("data-koe-dragging")).toBe(false);
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectDelete.name).map((call) => call.paramsOf(RpcMethods.ProjectDelete))).toEqual([{ projectId: P_APP }]);
  });

  it("a delete the engine refuses says which project and why, as the Mac's alert, and the project stays", async () => {
    const m = await rig();
    m.engines.own.host.handlers.set(RpcMethods.ProjectDelete.name, () => {
      throw new FakeRpcError("unavailable", "busy", { detail: { code: "unknown_code", text: "A session of the project is working." } });
    });
    await rightClick(m, projectRow(m, P_APP));
    act(() => native(m).choose("delete"));
    await m.settle();
    fireEvent.click(one(document.body, ".koe-project-delete .koe-ui-dialog-primary"));
    await m.settle();
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([`${es("project_delete_failed_title", "koecode app")}. A session of the project is working.`]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionDelete.name)).toEqual([]);
    expect(projectRow(m, P_APP)).not.toBeNull();
  });

  it("a session that fails after the project was deleted says its own problem, never that the project was not deleted; the others are still tried", async () => {
    const m = await rig();
    const host = m.engines.own.host;
    // Only the main session fails; the others are deleted.
    host.handlers.set(RpcMethods.SessionDelete.name, (params) => {
      if (readParams(RpcMethods.SessionDelete, params).sessionId === SHARED) throw new FakeRpcError("unavailable", "busy", { detail: { code: "unknown_code", text: "The session is working." } });
      return new Map();
    });
    await rightClick(m, projectRow(m, P_APP));
    act(() => native(m).choose("delete"));
    await m.settle();
    fireEvent.click(one(document.body, ".koe-project-delete .koe-ui-dialog-primary"));
    await m.settle();
    expect(host.callsOf(RpcMethods.ProjectDelete.name).map((call) => call.paramsOf(RpcMethods.ProjectDelete))).toEqual([{ projectId: P_APP }]);
    const tried = host.callsOf(RpcMethods.SessionDelete.name).map((call) => call.paramsOf(RpcMethods.SessionDelete).sessionId);
    expect(tried).toContain(SHARED);
    expect(tried.length).toBeGreaterThan(1);
    expect(textsOf(m.container, ".koe-notice-text")).toEqual(["The session is working."]);
    expect(textsOf(m.container, ".koe-notice-text").join(" ")).not.toContain(es("project_delete_failed_title", "koecode app"));
  });

  it("the context-menu key and Shift+F10 open the same menu at the row", async () => {
    const m = await rig();
    const project = projectRow(m, P_WEB);
    project.focus();
    fireEvent.keyDown(project, { key: "F10", shiftKey: true });
    await m.settle();
    const menu = one(document.body, `.koe-project-actions[data-project-id="${P_WEB}"]`);
    expect(all(menu, '[role="menuitem"]')[0]?.textContent).toBe(es("rename_project"));
    expect(all(menu, '[role="menuitem"]').at(-1)?.dataset.action).toBe("delete");
    // «Color» is a submenu, as in the system's menu; «Icono…» opens its grid, which Escape closes back to the row.
    expect(all(menu, '[role="menuitem"]').map((item) => item.dataset.action ?? item.dataset.submenu)).toEqual(["rename", "color", "icon", "agent", "open-folder", "delete"]);
    act(() => void fireEvent.click(one(menu, '[data-action="icon"]')));
    await m.settle();
    expect(document.activeElement?.closest(".koe-project-icon-picker")).not.toBeNull();
    act(() => void fireEvent.keyDown(document.activeElement!, { key: "Escape" }));
    await m.settle();
    expect(document.body.querySelector(".koe-project-icon-picker")).toBeNull();
    expect(document.activeElement).toBe(project);

    const row = sessionRow(m, WEB, P_WEB);
    row.focus();
    fireEvent.keyDown(row, { key: "ContextMenu" });
    await m.settle();
    expect(all(one(document.body, `.koe-session-actions[data-ref="${refKey(WEB)}"]`), '[role="menuitem"]').map((item) => item.dataset.action)).toEqual([
      "koe-give",
      "make-main",
      "duplicate",
      "close",
      "clear",
      "delete",
    ]);
  });

  it("an engine that is not connected: no actions on its rows, and never the browser's menu", async () => {
    const m = await rig();
    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(await rightClick(m, projectRow(m, P_REMOTE))).toBe(false);
    expect(native(m).last).toBeNull();
    expect(await rightClick(m, sessionRow(m, sessionRef(REMOTE, SHARED), P_REMOTE))).toBe(false);
    expect(native(m).last).toBeNull();
  });
});

/** Opens «Icono…» of «web»'s menu by right click, and gives its picker. */
async function iconPicker(m: Mounted): Promise<HTMLElement> {
  await rightClick(m, projectRow(m, P_WEB));
  act(() => native(m).choose("icon"));
  await m.settle();
  return one(document.body, ".koe-project-icon-picker");
}

const press = async (m: Mounted, key: string) => {
  act(() => void fireEvent.keyDown(document.activeElement!, { key }));
  await m.settle();
};

/** The symbol of the focused cell, or the action of the focused entry. */
const focused = () => (document.activeElement as HTMLElement | null)?.dataset.symbol ?? (document.activeElement as HTMLElement | null)?.dataset.action;

describe("ProjectIconPicker: «Icono…», the Mac's submenu «Icono» as a grid", () => {
  it("the Mac's icons in its order, named, the project's checked and focused; «Imagen personalizada…» under them", async () => {
    const m = await rig({ icon: "star.fill" });
    const picker = await iconPicker(m);
    expect(picker.getAttribute("role")).toBe("dialog");
    const grid = one(picker, '[role="radiogroup"]');
    expect(grid.getAttribute("aria-label")).toBe(es("project_icon"));
    expect(grid.style.getPropertyValue("--koe-project-icon-columns")).toBe(String(PROJECT_ICON_COLUMNS));
    const radios = all(grid, '[role="radio"]');
    expect(radios.map((radio) => radio.dataset.symbol)).toEqual(PROJECT_ICONS.map((icon) => icon.symbol));
    expect(radios.map((radio) => radio.getAttribute("aria-label"))).toEqual(PROJECT_ICONS.map((icon) => projectIconName(icon.name, "es")));
    expect(radios.every((radio) => radio.querySelector("svg path") !== null)).toBe(true);
    expect(radios.filter((radio) => radio.getAttribute("aria-checked") === "true").map((radio) => radio.dataset.symbol)).toEqual(["star.fill"]);
    // One Tab stop in the grid, the project's icon, which has the focus.
    expect(radios.filter((radio) => radio.tabIndex === 0).map((radio) => radio.dataset.symbol)).toEqual(["star.fill"]);
    expect(focused()).toBe("star.fill");
    // No picture: «Quitar imagen personalizada» is not offered.
    expect(all(picker, "[data-action]").map((entry) => [entry.dataset.action, entry.textContent])).toEqual([["picture", es("custom_image")]]);
  });

  it("the arrows in both directions, Home and End; Enter chooses the icon, sends it and gives the focus back to the row", async () => {
    const m = await rig({ icon: "star.fill" });
    await iconPicker(m);
    const at = (index: number) => PROJECT_ICONS[index]?.symbol;
    await press(m, "ArrowRight");
    expect(focused()).toBe(at(6));
    await press(m, "ArrowDown");
    expect(focused()).toBe(at(13));
    // No icon under the end of the second row: the last icon, then the entry under the grid.
    await press(m, "ArrowDown");
    expect(focused()).toBe(at(PROJECT_ICONS.length - 1));
    await press(m, "ArrowDown");
    expect(focused()).toBe("picture");
    await press(m, "ArrowUp");
    expect(focused()).toBe(at(PROJECT_ICONS.length - 1));
    await press(m, "Home");
    expect(focused()).toBe(at(0));
    await press(m, "ArrowUp");
    await press(m, "ArrowLeft");
    expect(focused()).toBe(at(0));
    await press(m, "End");
    expect(focused()).toBe(at(PROJECT_ICONS.length - 1));
    await press(m, "ArrowUp");
    await press(m, "ArrowLeft");
    expect(focused()).toBe(at(PROJECT_ICONS.length - 1 - PROJECT_ICON_COLUMNS - 1));
    await press(m, "Enter");
    expect(document.body.querySelector(".koe-project-icon-picker")).toBeNull();
    expect(document.activeElement).toBe(projectRow(m, P_WEB));
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectUpdate.name).map((call) => call.paramsOf(RpcMethods.ProjectUpdate))).toEqual([
      { projectId: P_WEB, icon: at(PROJECT_ICONS.length - 1 - PROJECT_ICON_COLUMNS - 1) },
    ]);
  });

  it("on opening only the project's icon shows marked: the focus is painted once the keyboard or the pointer moves; the row is marked while it is open", async () => {
    const m = await rig({ image: { hash: "0".repeat(64), bytes: 10 } });
    const picker = await iconPicker(m);
    const painted = () => picker.querySelector("[data-moved]") !== null;
    // The focus is on the first icon, which is not the project's (a picture stands for it), and is not painted.
    expect(focused()).toBe(PROJECT_ICONS[0]?.symbol);
    expect(painted()).toBe(false);
    expect(projectRow(m, P_WEB).hasAttribute("data-menu-target")).toBe(true);
    await press(m, "ArrowRight");
    expect(painted()).toBe(true);
    await press(m, "Escape");
    expect(projectRow(m, P_WEB).hasAttribute("data-menu-target")).toBe(false);

    // The pointer paints it too.
    const again = await iconPicker(m);
    expect(again.querySelector("[data-moved]")).toBeNull();
    act(() => void fireEvent.mouseMove(all(again, "[data-symbol]")[3]!));
    await m.settle();
    expect(again.querySelector("[data-moved]")).not.toBeNull();
    expect(focused()).toBe(PROJECT_ICONS[3]?.symbol);
  });

  it("Escape closes it without choosing and gives the focus back to the row", async () => {
    const m = await rig({ icon: "star.fill" });
    await iconPicker(m);
    await press(m, "ArrowRight");
    await press(m, "Escape");
    expect(document.body.querySelector(".koe-project-icon-picker")).toBeNull();
    expect(document.activeElement).toBe(projectRow(m, P_WEB));
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectUpdate.name)).toEqual([]);
  });

  it("with a picture: no icon checked, «Quitar imagen personalizada» offered, and Space on it sends project.set_image without data", async () => {
    const m = await rig({ icon: "star.fill", image: { hash: "0".repeat(64), bytes: 10 } });
    const picker = await iconPicker(m);
    expect(all(picker, '[role="radio"][aria-checked="true"]')).toEqual([]);
    expect(focused()).toBe(PROJECT_ICONS[0]?.symbol);
    expect(all(picker, "[data-action]").map((entry) => [entry.dataset.action, entry.textContent])).toEqual([
      ["picture", es("custom_image")],
      ["remove-picture", es("remove_custom_image")],
    ]);
    one(picker, '[data-action="remove-picture"]').focus();
    await press(m, " ");
    expect(document.body.querySelector(".koe-project-icon-picker")).toBeNull();
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectSetImage.name).map((call) => call.paramsOf(RpcMethods.ProjectSetImage))).toEqual([{ projectId: P_WEB }]);
  });

  it("pickerMove: rows of seven over twenty icons, then two entries", () => {
    const cell = (index: number): PickerSpot => ({ kind: "cell", index });
    const action = (index: number): PickerSpot => ({ kind: "action", index });
    const move = (key: string, from: PickerSpot, stop = 0) => pickerMove(key, from, 20, 2, 7, stop);
    expect(move("ArrowRight", cell(6))).toEqual(cell(7));
    expect(move("ArrowLeft", cell(7))).toEqual(cell(6));
    expect(move("ArrowRight", cell(19))).toBeNull();
    expect(move("ArrowDown", cell(12))).toEqual(cell(19));
    expect(move("ArrowDown", cell(13))).toEqual(cell(19));
    expect(move("ArrowDown", cell(14))).toEqual(action(0));
    expect(move("ArrowUp", cell(16))).toEqual(cell(9));
    expect(move("ArrowUp", cell(3))).toBeNull();
    expect(move("ArrowDown", action(0))).toEqual(action(1));
    expect(move("ArrowDown", action(1))).toBeNull();
    expect(move("ArrowUp", action(0), 15)).toEqual(cell(15));
    expect(move("End", action(0))).toEqual(action(1));
    expect(pickerMove("ArrowDown", cell(18), 20, 0, 7, 0)).toBeNull();
    expect(pickerMove("ArrowUp", action(0), 0, 2, 7, 0)).toBeNull();
  });
});

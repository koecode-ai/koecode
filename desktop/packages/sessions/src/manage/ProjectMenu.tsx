/*
 * The menu of a project's row, the Mac's `MacProjectContextMenu` (apple/macOS/Views/Rows/
 * MacProjectContextMenu.swift): «Renombrar», «Color» with the Mac's palette, «Icono…», which opens
 * the grid of its symbols with «Imagen personalizada…» and «Quitar imagen personalizada» under it (the Mac's submenu
 * «Icono»; a system menu holds only rows, so here it is a popover, `ProjectIconPicker`); «Agente del proyecto», its
 * own agent and model (`ProjectAgentDialog`), on an engine that keeps them; «Abrir en Finder» (Explorer,
 * the file manager) for a project of this computer's engine; then «Eliminar proyecto» apart, which asks with the
 * Mac's two choices (delete its sessions too, or keep the others) and Cancel. Every change goes to the engine; the row
 * changes with its `project.upsert`. Changing the root folder is not offered: the engine has no call for it.
 */
import { type EngineId, OWN_ENGINE_ID } from "@koe/koewire-client";
import { Button, type ContextMenuEntry, Dialog, Menu, SYSTEM_COLORS, type TextKey, TextField, contextMenuItems, useApp, useCanCall, useEngine } from "@koe/shell";
import { type ActionResult, type DesktopOs, sessionRef } from "@koe/state";
import { type Translate, useText } from "@koe/texts";
import { type Project, type ProjectSetImageParams, type ProjectUpdateParams, RpcMethods, type Session } from "@koecode/koewire";
import { type Ref, type RefObject, useCallback, useEffect, useImperativeHandle, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { deviceSystemOf } from "../device/deviceSystem";
import { noticesOf } from "../notices/Notices";
import { PROJECT_COLOR_TEXT } from "./newSession";
import { ProjectAgentDialog } from "./ProjectAgentDialog";
import { ProjectIconPicker } from "./ProjectIconPicker";
import "./manage.css";

/** The pictures a project may take (`project.set_image`): PNG, JPEG or GIF. */
export const PROJECT_PICTURE_TYPES: readonly string[] = ["image/png", "image/jpeg", "image/gif"];

/** What a project row asks its menu for: the entries of its context menu, computed when it opens. */
export interface ProjectMenuHandle {
  entries(): ContextMenuEntry[];
}

/** What the project menu may do on its engine. */
export interface ProjectMenuAbilities {
  readonly update: boolean;
  readonly picture: boolean;
  readonly delete: boolean;
  /** Opening the project's root folder in the file manager: the system's name for it, or null (a remote engine's folder, or none). */
  readonly openFolder: DesktopOs | null;
}

/** «Abrir en Finder», «Abrir en el Explorador» or «Abrir en el gestor de archivos», as each system calls it. */
const OPEN_FOLDER_TEXT: Record<DesktopOs, TextKey> = {
  macos: "project_open_in_finder",
  windows: "project_open_in_explorer",
  linux: "project_open_in_file_manager",
};

/** What the project menu asks for before acting, or the icon picker or «Agente del proyecto» it opens. */
type Asking = "rename" | "icon" | "agent" | "delete" | null;

/**
 * The entries of `project`'s menu in the Mac's order; only what `can` allows. `choose` receives the chosen item's
 * id: `rename`, `color:<name>`, `icon` (the picker, whose own choices come as `icon:<symbol>`, `picture` and
 * `remove-picture`), `agent`, `open-folder` or `delete`.
 */
export function projectMenuEntries(t: Translate, project: Project, can: ProjectMenuAbilities, choose: (id: string) => void): ContextMenuEntry[] {
  const entries: ContextMenuEntry[] = [];
  const item = (id: string, text: string, extra: Partial<Extract<ContextMenuEntry, { kind: "item" }>> = {}): ContextMenuEntry => ({
    kind: "item",
    id,
    text,
    data: { "data-action": id },
    run: () => choose(id),
    ...extra,
  });
  if (can.update) {
    entries.push(item("rename", t("rename_project"), { icon: "pencil" }));
    entries.push({
      kind: "submenu",
      id: "color",
      text: t("project_color"),
      items: SYSTEM_COLORS.map((color) => item(`color:${color}`, t(PROJECT_COLOR_TEXT[color]), { checked: project.color.toLowerCase() === color })),
    });
  }
  if (can.update || can.picture) entries.push(item("icon", t("project_icon_choose"), { icon: "square.grid.2x2" }));
  if (can.update) entries.push(item("agent", t("project_agent"), { icon: "cpu" }));
  if (can.openFolder !== null) {
    if (entries.length > 0) entries.push({ kind: "separator" });
    entries.push(item("open-folder", t(OPEN_FOLDER_TEXT[can.openFolder]), { icon: "folder" }));
  }
  if (can.delete) {
    if (entries.length > 0) entries.push({ kind: "separator" });
    entries.push(item("delete", t("delete_project"), { icon: "trash", destructive: true }));
  }
  return entries;
}

/** How a project's delete went: the project's own call, then each of its sessions that went with it. */
export interface ProjectDeletion {
  readonly project: ActionResult<unknown>;
  /** One per session deleted after the project, in order; none when the project was not deleted. */
  readonly sessions: readonly ActionResult<unknown>[];
}

/**
 * Deletes `project` as the Mac does (`MacProjectActions.deleteProject`): `project.delete`, then its main session, and
 * with `withSessions` every other session of it too; without, they stay as sessions outside any project. Once the
 * project is deleted each session is tried, also after one that fails, as the Mac's.
 */
export async function deleteProject(
  dispatcher: ReturnType<typeof useApp>["dispatcher"],
  engineId: EngineId,
  project: Project,
  sessions: readonly Session[],
  withSessions: boolean,
): Promise<ProjectDeletion> {
  const result = await dispatcher.request(engineId, RpcMethods.ProjectDelete, { projectId: project.id });
  if (result.kind !== "done") return { project: result, sessions: [] };
  const doomed = sessions.filter((session) => withSessions || session.id === project.mainSessionId);
  const deleted: ActionResult<unknown>[] = [];
  for (const session of doomed) deleted.push(await dispatcher.delete(sessionRef(engineId, session.id)));
  return { project: result, sessions: deleted };
}

/**
 * The menu of `project`'s row, its dialogs, its icon picker and its picture picker. The row opens it with the context
 * menu (the system's, through `handle`) or with the keyboard (`open`, the web menu at the row). The icon picker opens
 * beside `row`, past the sidebar it is in, and `onPicking` says while it is open (the row marks itself). Nothing is
 * offered while the engine is not connected.
 */
export function ProjectMenu({
  engineId,
  project,
  sessions,
  open,
  onOpenChange,
  handle,
  row,
  onPicking,
  anchor,
  leading = [],
  island = false,
}: {
  engineId: EngineId;
  project: Project;
  sessions: readonly Session[];
  open: boolean;
  onOpenChange(open: boolean): void;
  handle?: Ref<ProjectMenuHandle>;
  row: RefObject<HTMLElement | null>;
  onPicking?: (open: boolean) => void;
  /** Where the menu opens: its own frame unless said (the project's part of the header's title). */
  anchor?: RefObject<HTMLElement | null> | undefined;
  /** Entries before the project's own (the header's «Nueva sesión»), a separator between them. */
  leading?: readonly ContextMenuEntry[] | undefined;
  /** Opened from an island of the window's title bar: centred under it, with the system's popover look. */
  island?: boolean | undefined;
}) {
  const t = useText();
  const app = useApp();
  const engine = useEngine(engineId);
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const [asking, setAsking] = useState<Asking>(null);
  const frame = useRef<HTMLSpanElement>(null);
  // The navigation the row is in (the sidebar): the icon picker opens past its edge, not over it.
  const sidebar = useRef<Element | null>(null);
  const picker = useRef<HTMLInputElement>(null);
  const close = useCallback(() => onOpenChange(false), [onOpenChange]);
  const stopAsking = useCallback(() => setAsking(null), []);

  const connected = engine?.isConnected === true;
  const can: ProjectMenuAbilities = {
    update: connected && canCall(engineId, RpcMethods.ProjectUpdate.name),
    picture: connected && canCall(engineId, RpcMethods.ProjectSetImage.name),
    delete: connected && canCall(engineId, RpcMethods.ProjectDelete.name),
    // The own engine's folders are on this computer; a remote engine's are not.
    openFolder: engineId === OWN_ENGINE_ID && (project.rootDirectory ?? "") !== "" ? app.windowChrome.os : null,
  };

  const report = (result: ActionResult<unknown>) => {
    const problem = problemText(result);
    if (problem !== null) noticesOf(app.client).show(problem, "error");
  };
  // A project the engine did not delete says which one, as the Mac's alert does (`projectDeleteFailedTitle`), and
  // why; a session that failed after the project went says only its own problem, as its row's «Eliminar» does.
  const reportDelete = ({ project: deleted, sessions: gone }: ProjectDeletion) => {
    const problem = problemText(deleted);
    if (problem !== null) noticesOf(app.client).show(t("project_delete_failed", t("project_delete_failed_title", project.name), problem), "error");
    for (const result of gone) report(result);
  };
  const update = (params: ProjectUpdateParams) => void app.dispatcher.request(engineId, RpcMethods.ProjectUpdate, params).then(report);
  const setPicture = (params: ProjectSetImageParams) => void app.dispatcher.request(engineId, RpcMethods.ProjectSetImage, params).then(report);

  const choose = (id: string) => {
    onOpenChange(false);
    if (id === "rename" || id === "agent" || id === "delete") setAsking(id);
    else if (id === "icon") {
      sidebar.current = row.current?.closest("nav") ?? null;
      setAsking("icon");
    }
    else if (id === "picture") picker.current?.click();
    else if (id === "remove-picture") setPicture({ projectId: project.id });
    else if (id === "open-folder" && project.rootDirectory !== undefined)
      deviceSystemOf(app.client)
        .openFolder(project.rootDirectory)
        .catch(() => noticesOf(app.client).show(t("project_open_folder_failed"), "error"));
    else if (id.startsWith("color:")) {
      const color = id.slice("color:".length);
      if (project.color.toLowerCase() !== color) update({ projectId: project.id, color });
    } else if (id.startsWith("icon:")) {
      const icon = id.slice("icon:".length);
      // The same symbol again still drops a picture (the Mac's).
      if (icon !== project.icon || project.image !== undefined || project.customIcon !== undefined) update({ projectId: project.id, icon });
    }
  };
  const entries = () => {
    const own = projectMenuEntries(t, project, can, choose);
    return leading.length > 0 && own.length > 0 ? [...leading, { kind: "separator" } as const, ...own] : [...leading, ...own];
  };
  const picking = asking === "icon";
  useEffect(() => onPicking?.(picking), [onPicking, picking]);
  useImperativeHandle(handle, () => ({ entries }));

  const pick = (file: File | undefined) => {
    if (file === undefined || !PROJECT_PICTURE_TYPES.includes(file.type)) return;
    void file.arrayBuffer().then((buffer) => setPicture({ projectId: project.id, data: new Uint8Array(buffer) }));
  };

  if (!can.update && !can.picture && !can.delete && can.openFolder === null && leading.length === 0) return null;
  return (
    <span className="koe-project-menu" ref={frame} data-project-id={project.id} onClick={(event) => event.stopPropagation()} onKeyDown={(event) => event.stopPropagation()}>
      <input
        ref={picker}
        type="file"
        hidden
        accept={PROJECT_PICTURE_TYPES.join(",")}
        aria-label={t("custom_image")}
        className="koe-project-picture-input"
        onChange={(event) => {
          pick(event.target.files?.[0]);
          event.target.value = "";
        }}
      />
      <Menu
        open={open}
        onClose={close}
        anchor={anchor ?? frame}
        label={t("project_actions")}
        className={island ? "koe-project-actions koe-island-menu" : "koe-project-actions"}
        align={island ? "center" : "start"}
        arrow={island && app.windowChrome.os !== "windows"}
        data-project-id={project.id}
      >
        {contextMenuItems(entries())}
      </Menu>
      {asking === "icon" && (
        <ProjectIconPicker
          anchor={row}
          clearOf={sidebar}
          current={project.image === undefined ? project.icon : null}
          icons={can.update}
          picture={can.picture}
          hasPicture={project.image !== undefined}
          onClose={stopAsking}
          onChoose={choose}
        />
      )}
      {asking === "agent" && can.update && <ProjectAgentDialog engineId={engineId} project={project} onClose={stopAsking} />}
      {asking === "rename" && (
        <RenameProjectDialog
          name={project.name}
          onCancel={stopAsking}
          onRename={(typed) => {
            setAsking(null);
            const name = typed.trim();
            if (name !== "" && name !== project.name) update({ projectId: project.id, name });
          }}
        />
      )}
      {asking === "delete" && (
        <Dialog
          open
          role="alertdialog"
          className="koe-confirm koe-project-delete"
          title={t("delete_project")}
          primary={{
            label: t("delete_project_and_sessions"),
            destructive: true,
            onAction: () => {
              setAsking(null);
              void deleteProject(app.dispatcher, engineId, project, sessions, true).then(reportDelete);
            },
          }}
          cancel={{ onAction: stopAsking }}
          footerStart={
            <Button
              variant="destructive"
              className="koe-project-delete-keep"
              onClick={() => {
                setAsking(null);
                void deleteProject(app.dispatcher, engineId, project, sessions, false).then(reportDelete);
              }}
            >
              {t("delete_project_keep_sessions")}
            </Button>
          }
        >
          <p className="koe-confirm-message">{t("delete_project_confirm")}</p>
        </Dialog>
      )}
    </span>
  );
}

/** The px width of «Renombrar proyecto», a Mac alert's rather than a sheet's. */
export const RENAME_PROJECT_DIALOG_WIDTH = 320;

/**
 * «Renombrar proyecto», the Mac's alert with a field (`projectRenameAlert`, apple/macOS/Views/Rows/
 * MacProjectContextMenu.swift): the title, the project's name in a field as wide as the alert, already
 * selected, and Cancel and «Renombrar» side by side, each half of the row; no separators. «Renombrar» while the name
 * is not empty.
 */
function RenameProjectDialog({ name, onCancel, onRename }: { name: string; onCancel(): void; onRename(name: string): void }) {
  const t = useText();
  const [typed, setTyped] = useState(name);
  const field = useRef<HTMLInputElement>(null);
  // As the Mac's alert, the name comes selected when the field first takes the focus: typing replaces it.
  const selected = useRef(false);
  const selectOnce = (input: HTMLInputElement) => {
    if (selected.current) return;
    selected.current = true;
    input.select();
  };
  return (
    <Dialog
      open
      title={t("rename_project")}
      className="koe-project-rename"
      width={RENAME_PROJECT_DIALOG_WIDTH}
      initialFocus={field}
      cancel={{ onAction: onCancel }}
      primary={{ label: t("rename"), disabled: typed.trim() === "", onAction: () => onRename(typed) }}
    >
      <TextField ref={field} className="koe-project-rename-field" onFocus={(event) => selectOnce(event.currentTarget)} aria-label={t("new_name")} placeholder={t("new_name")} value={typed} onChange={setTyped} />
    </Dialog>
  );
}

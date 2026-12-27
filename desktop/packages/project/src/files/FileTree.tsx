/*
 * The tree of the Files tab: each folder as `files.list` gave it, in the engine's order (folders
 * first), expanded one at a time; an empty folder says «Carpeta vacía». Each entry is a shared `ListRow` of the Mac's
 * `FileExplorerView` (24 px, a 16 px `FileIcon`, the name truncated in the middle). Files (not folders) wear the Mac's
 * git colours: untracked and added green, modified orange, deleted red and struck through, renamed blue, conflicted
 * red.
 *
 * The keyboard moves like a tree: Up/Down go between the visible rows, Right expands a folder (or goes into it), Left
 * collapses it (or goes to its parent), Enter opens a file or toggles a folder, Shift+F10 opens the context menu.
 */
import { EmptyState, FileIcon, Icon, ListRow } from "@koe/shell";
import { useActionProblemText } from "@koe/sessions";
import { useText } from "@koe/texts";
import type { GitFileStatus } from "@koecode/koewire";
import { type CSSProperties, type KeyboardEvent, type MouseEvent, useRef, useState } from "react";
import { type FilesModel, type FilesSnapshot, childPath } from "./FilesModel";

/** The px size of a folder's disclosure chevron: the sidebar list's (FileExplorerView.swift). */
const CHEVRON_SIZE = 10;
/** How many characters of a name stay at its end when it is truncated in the middle (`.truncationMode(.middle)`). */
const NAME_TAIL = 10;

/** The Mac's colour of a git state (`FileNodeRow.gitStatusColor`); undefined: the text's own. */
export function gitColorOf(status: GitFileStatus | undefined): "green" | "orange" | "red" | "blue" | undefined {
  switch (status) {
    case "untracked":
    case "added":
      return "green";
    case "modified":
      return "orange";
    case "deleted":
    case "conflicted":
      return "red";
    case "renamed":
      return "blue";
    default:
      return undefined;
  }
}

/** A row of the tree the keyboard can stop at. */
export interface TreeRow {
  readonly path: string;
  readonly isDir: boolean;
  readonly expanded: boolean;
  /** The folder it is in; undefined at the root. */
  readonly parent: string | undefined;
}

/** The entries on screen, top to bottom: the root's, and inside each expanded folder that is loaded, its own. */
export function visibleRows(snapshot: FilesSnapshot): TreeRow[] {
  const rows: TreeRow[] = [];
  const walk = (folder: string, parent: string | undefined) => {
    const state = snapshot.folders.get(folder);
    if (state?.kind !== "loaded") return;
    for (const entry of state.entries) {
      const path = childPath(folder, entry.name);
      const expanded = entry.isDir && snapshot.expanded.has(path);
      rows.push({ path, isDir: entry.isDir, expanded, parent });
      if (expanded) walk(path, path);
    }
  };
  walk(snapshot.root, undefined);
  return rows;
}

/** The name, its end kept: the start shrinks with an ellipsis, the last characters stay. */
function MiddleTruncated({ text }: { text: string }) {
  const cut = text.length > NAME_TAIL ? text.length - NAME_TAIL : 0;
  return (
    <span className="koe-files-name">
      <span className="koe-files-name-head">{text.slice(0, cut)}</span>
      <span className="koe-files-name-tail">{text.slice(cut)}</span>
    </span>
  );
}

interface TreeProps {
  readonly connected: boolean;
  readonly model: FilesModel;
  readonly snapshot: FilesSnapshot;
  /** The context menu of an entry, at the pointer. */
  readonly onMenu?: ((entry: { path: string; isDir: boolean; x: number; y: number }) => void) | undefined;
}

interface FolderProps extends TreeProps {
  readonly folder: string;
  readonly depth: number;
  /** The row that takes the Tab key (roving tabindex). */
  readonly focusable: string | undefined;
  readonly rowRef: (path: string) => (element: HTMLDivElement | null) => void;
  readonly onRowKey: (path: string, event: KeyboardEvent<HTMLDivElement>) => void;
  readonly onRowFocus: (path: string) => void;
}

const depthStyle = (depth: number) => ({ "--koe-files-depth": depth }) as CSSProperties;

function Folder(props: FolderProps) {
  const { model, snapshot, onMenu, folder, depth, focusable, rowRef, onRowKey, onRowFocus } = props;
  const t = useText();
  const problemText = useActionProblemText();
  const menu = (path: string, isDir: boolean) => (event: MouseEvent) => {
    if (onMenu === undefined) return;
    event.preventDefault();
    onMenu({ path, isDir, x: event.clientX, y: event.clientY });
  };
  const state = snapshot.folders.get(folder);
  const style = depthStyle(depth);
  if (state === undefined || state.kind === "loading") return <li role="none" className="koe-files-note" style={style} data-note="loading" aria-busy="true" />;
  if (state.kind === "failed") {
    return (
      <li className="koe-files-note" style={style} data-note="failed" role="alert">
        {problemText(state.result)}
      </li>
    );
  }
  if (state.entries.length === 0) {
    return (
      <li role="none" className="koe-files-note" style={style} data-note="empty-folder">
        {t("files_empty_folder")}
      </li>
    );
  }
  return (
    <>
      {state.entries.map((entry) => {
        const path = childPath(folder, entry.name);
        const common = {
          ref: rowRef(path),
          role: "treeitem",
          className: "koe-files-row",
          style,
          title: <MiddleTruncated text={entry.name} />,
          tabIndex: path === focusable ? 0 : -1,
          "aria-level": depth + 1,
          onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => onRowKey(path, event),
          onFocus: () => onRowFocus(path),
          onContextMenu: menu(path, entry.isDir),
        } as const;
        if (entry.isDir) {
          const expanded = snapshot.expanded.has(path);
          const available = expanded || props.connected || snapshot.folders.get(path)?.kind === "loaded";
          return (
            <li key={path} role="none" className="koe-files-node" data-path={path} data-dir="true">
              <ListRow
                {...common}
                leading={
                  <span className="koe-files-lead">
                    <Icon name="chevron.right" size={CHEVRON_SIZE} className="koe-files-chevron" />
                    <FileIcon name={entry.name} directory expanded={expanded} />
                  </span>
                }
                data-expanded={expanded}
                aria-expanded={expanded}
                aria-disabled={!available}
                onSelect={available ? () => void model.toggle(path) : undefined}
              />
              {expanded ? (
                <ul className="koe-files-children" role="group">
                  <Folder {...props} folder={path} depth={depth + 1} />
                </ul>
              ) : null}
            </li>
          );
        }
        const status = snapshot.gitStatus.get(path);
        const available = props.connected || snapshot.open.some(file => file.path === path);
        return (
          <li key={path} role="none" className="koe-files-node" data-path={path} data-dir="false">
            <ListRow
              {...common}
              leading={
                <span className="koe-files-lead">
                  <span className="koe-files-chevron-space" />
                  <FileIcon name={entry.name} />
                </span>
              }
              selected={snapshot.active === path}
              data-active={snapshot.active === path}
              data-git={status}
              data-git-color={gitColorOf(status)}
              aria-disabled={!available}
              onSelect={available ? () => void model.open(path) : undefined}
            />
          </li>
        );
      })}
    </>
  );
}

export function FileTree({ connected, model, snapshot, onMenu }: TreeProps) {
  const t = useText();
  const [current, setCurrent] = useState<string | undefined>(undefined);
  const elements = useRef(new Map<string, HTMLDivElement>());
  const refs = useRef(new Map<string, (element: HTMLDivElement | null) => void>());
  const rowRef = (path: string) => {
    let ref = refs.current.get(path);
    if (ref === undefined) {
      ref = (element) => {
        if (element === null) elements.current.delete(path);
        else elements.current.set(path, element);
      };
      refs.current.set(path, ref);
    }
    return ref;
  };

  const rows = visibleRows(snapshot);
  const focusable = rows.some((row) => row.path === current) ? current : (rows.find((row) => row.path === snapshot.active) ?? rows[0])?.path;

  const focusRow = (path: string | undefined) => {
    if (path === undefined) return;
    setCurrent(path);
    elements.current.get(path)?.focus();
  };

  const onRowKey = (path: string, event: KeyboardEvent<HTMLDivElement>) => {
    if (event.target !== event.currentTarget) return;
    const index = rows.findIndex((row) => row.path === path);
    const row = rows[index];
    if (row === undefined) return;
    if ((event.key === "F10" && event.shiftKey) || event.key === "ContextMenu") {
      if (onMenu === undefined) return;
      event.preventDefault();
      const rect = event.currentTarget.getBoundingClientRect();
      onMenu({ path, isDir: row.isDir, x: rect.left, y: rect.bottom });
      return;
    }
    switch (event.key) {
      case "ArrowDown":
        focusRow(rows[index + 1]?.path);
        break;
      case "ArrowUp":
        focusRow(rows[index - 1]?.path);
        break;
      case "Home":
        focusRow(rows[0]?.path);
        break;
      case "End":
        focusRow(rows.at(-1)?.path);
        break;
      case "ArrowRight":
        if (!row.isDir) break;
        if (!row.expanded && (connected || snapshot.folders.get(path)?.kind === "loaded")) void model.toggle(path);
        else if (rows[index + 1]?.parent === path) focusRow(rows[index + 1]?.path);
        break;
      case "ArrowLeft":
        if (row.isDir && row.expanded) void model.toggle(path);
        else focusRow(row.parent);
        break;
      default:
        return;
    }
    event.preventDefault();
  };

  const root = snapshot.folders.get(snapshot.root);
  if (root?.kind === "loaded" && root.entries.length === 0) {
    return (
      <EmptyState className="koe-files-empty-tree" data-note="empty-folder" symbol="folder.badge.questionmark" headline={null} footer={t("files_empty_folder")} />
    );
  }
  return (
    <ul className="koe-files-tree" role="tree" aria-label={t("files_tree")}>
      <Folder
        connected={connected}
        model={model}
        snapshot={snapshot}
        onMenu={onMenu}
        folder={snapshot.root}
        depth={0}
        focusable={focusable}
        rowRef={rowRef}
        onRowKey={onRowKey}
        onRowFocus={setCurrent}
      />
    </ul>
  );
}

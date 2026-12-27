/*
 * The Files tab: the Mac's `FileExplorerView` over KoeWire. On the left the tree
 * of the session's folder (it can be hidden); on the right the open files in tabs and the viewer of the active one:
 * text in the Mac's Monaco with the language of its extension, an image with its zoom, and the Mac's texts for a
 * binary, too large or unreadable file.
 *
 * Like the Mac, one Monaco serves every text file: switching tabs keeps the leaving file's cursor and unsaved text and
 * puts the next one in (no new page, no second of loading). Saving is Ctrl+S on Linux and ⌘S on macOS, in Monaco or
 * anywhere in the tab, or the Save button: `files.write` with the whole text. A failed save shows a localized line
 * and keeps the edits, and so does one that finds another program's version, which asks «Sobrescribir» or «Seguir
 * editando»; closing a file with changes asks «Guardar», «Descartar» or «Cancelar».
 *
 * Each session's state lives in the app's {@link FilesMemory}: leaving the tab (another tab, another session)
 * takes the editor's text and place first, and coming back finds it all. «Volver a escanear» and the `git.changed` of
 * the session's repositories refresh the tree and the open files without changes; the file on screen also follows its
 * own changes on the engine's disk. The context menu of an
 * entry copies its full path or its name, and on the own engine opens it with the default app or shows it in the file
 * manager.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import {
  Button,
  EmptyState,
  type IconName,
  IconButton,
  type ContextMenuEntry,
  Notice,
  PanelHeader,
  Progress,
  TabStrip,
  type TabContribution,
  useApp,
  useEngine,
  useOpenContextMenu,
  useSession,
} from "@koe/shell";
import { useActionProblemText } from "@koe/sessions";
import { type ActionResult, type SessionRef, refKey } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { ConfirmDialog } from "../common/ConfirmDialog";
import type { MonacoBridge, MonacoConfig } from "../monaco/MonacoBridge";
import { MonacoFrame, monacoTheme } from "../monaco/MonacoFrame";
import { useGitChanged } from "../git/useGitChanged";
import { terminalEnvironmentOf } from "../terminals/terminalEnvironment";
import { MarkdownPreview } from "./MarkdownPreview";
import { FileTree } from "./FileTree";
import { editorViewsOf } from "./EditorViews";
import { filesMemoryOf } from "./FilesMemory";
import { type FileBase, type FilePreview, FilesModel, type OpenFile, type PreviewSource, REMOTE_PREVIEWS, fileName } from "./FilesModel";
import { previewShowsProgress } from "./filePreview";
import { PdfView } from "./PdfView";
import { filesCalls, formatBytes } from "./filesCalls";
import { FilesSystem } from "./filesSystem";
import { ImageView } from "./ImageView";
import "../common/panes.css";
import "./files.css";

/** Whether `event` is the editor's save shortcut: ⌘S on macOS, Ctrl+S elsewhere. */
export function isSaveShortcut(event: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey">, keyboard: "mac" | "pc"): boolean {
  const modifier = keyboard === "mac" ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
  return modifier && !event.shiftKey && !event.altKey && event.key.toLowerCase() === "s";
}

/** A state of the viewer with nothing to edit: the Mac's `placeholder(icon:message:)`, a 40 px symbol and its text. */
function Placeholder({ note, symbol, message, alert = false }: { note: string; symbol: IconName; message: string; alert?: boolean }) {
  return <EmptyState className="koe-files-placeholder" data-note={note} role={alert ? "alert" : undefined} symbol={symbol} headline={null} footer={message} />;
}

/** Video or audio with the webview's own player; it stops when the file's tab leaves the screen. */
function MediaView({ show, url, onBroken }: { show: "video" | "audio"; url: string; onBroken(): void }) {
  const media = useRef<HTMLMediaElement | null>(null);
  useEffect(() => {
    const element = media.current;
    return () => {
      if (element !== null && !element.paused) element.pause();
    };
  }, [url]);
  return (
    <div className="koe-files-media" data-show={show}>
      {show === "video" ? (
        <video ref={(element) => void (media.current = element)} src={url} controls preload="metadata" onError={onBroken} />
      ) : (
        <audio ref={(element) => void (media.current = element)} src={url} controls preload="metadata" onError={onBroken} />
      )}
    </div>
  );
}

/** A preview's file shown inside: the PDF viewer, the image viewer, or the webview's player. */
function PreviewShown({ model, file, source, show }: { model: FilesModel; file: OpenFile; source: PreviewSource; show: "pdf" | "image" | "video" | "audio" }) {
  const path = file.path;
  const size = source.version?.size ?? (file.view.kind === "binary" || file.view.kind === "too_large" ? file.view.bytes : 0);
  const onBroken = useCallback(() => model.cannotShow(path), [model, path]);
  const read = useCallback((offset: number, length: number) => model.readPreview(source.id, offset, length), [model, source.id]);
  switch (show) {
    case "pdf":
      return <PdfView key={source.id} path={path} size={size} read={read} onBroken={onBroken} />;
    case "image":
      return <ImageView key={source.id} path={path} source={{ url: source.url }} bytes={size} onBroken={onBroken} />;
    case "video":
    case "audio":
      return <MediaView key={source.id} show={show} url={source.url} onBroken={onBroken} />;
  }
}

/**
 * The viewer of a `binary` or `too_large` file with a preview: its download (the bar with «x de y» and «Cancelar» from
 * 1 MB, the loading note under it), the file shown inside, or a notice with its button: «Mostrar vista
 * previa» after a cancel or a failure, «Abrir con la app por defecto» for the other types and what the window could not
 * show.
 */
function PreviewViewer({ model, file, preview, note, symbol, message }: { model: FilesModel; file: OpenFile; preview: FilePreview; note: string; symbol: IconName; message: string }) {
  const { t, language } = useTexts();
  if (preview.kind === "downloading") {
    if (!previewShowsProgress(preview.total)) return <div data-note="loading" aria-busy="true" />;
    const progress = t("files_preview_progress", formatBytes(preview.received, language), formatBytes(preview.total, language));
    return (
      <EmptyState
        className="koe-files-placeholder koe-files-download"
        data-note="downloading"
        // A download, not a warning: the file's notice (a too large file's triangle) comes back only if it stops.
        symbol="arrow.down.circle"
        headline={file.name}
        footer={
          <span className="koe-files-download-progress">
            <Progress value={preview.received} total={preview.total} aria-label={t("files_preview_downloading", file.name)} aria-valuetext={progress} />
            <span data-info="progress">{progress}</span>
          </span>
        }
        action={
          <Button size="sm" data-action="preview-cancel" onClick={() => model.cancelPreview(file.path)}>
            {t("cancel")}
          </Button>
        }
      />
    );
  }
  if (preview.kind === "ready" && preview.mode === "inside" && preview.show !== undefined && preview.problem !== "cannot_show") {
    return <PreviewShown model={model} file={file} source={preview.source} show={preview.show} />;
  }
  // Shown inside, waiting for its download to start.
  if (preview.kind === "offer" && preview.mode === "inside" && preview.problem === undefined) return <div data-note="loading" aria-busy="true" />;

  const cannotShow = preview.problem === "cannot_show";
  const openWith = preview.mode === "open_with" || cannotShow;
  return (
    <div className="koe-files-preview-offer">
      {preview.problem === "open_failed" ? (
        <Notice tone="error" className="koe-files-error" data-error="open">
          {t("files_open_failed")}
        </Notice>
      ) : null}
      <EmptyState
        className="koe-files-placeholder"
        data-note={cannotShow ? "cannot-show" : note}
        data-problem={preview.problem}
        symbol={cannotShow ? "eye.slash" : symbol}
        headline={null}
        footer={
          cannotShow ? (
            t("files_preview_cannot_show")
          ) : preview.problem === "download_failed" ? (
            <>
              <span className="koe-files-preview-line">{message}</span>
              <span className="koe-files-preview-line" role="alert">
                {t("files_preview_download_failed")}
              </span>
            </>
          ) : (
            message
          )
        }
        action={
          openWith ? (
            <Button size="sm" data-action="open-with-default-app" onClick={() => void model.openWithDefaultApp(file.path)}>
              {t("files_open_with_default_app")}
            </Button>
          ) : (
            <Button size="sm" data-action="show-preview" onClick={() => void model.showPreview(file.path)}>
              {t("files_show_preview")}
            </Button>
          )
        }
      />
    </div>
  );
}

function FileViewer({ model, file }: { model: FilesModel; file: OpenFile | undefined }) {
  const { t, language } = useTexts();
  const problemText = useActionProblemText();
  if (file === undefined) return <Placeholder note="select-file" symbol="doc.text" message={t("files_select_file_hint")} />;
  const view = file.view;
  if (file.preview !== undefined && (view.kind === "binary" || view.kind === "too_large")) {
    const binary = view.kind === "binary";
    return (
      <PreviewViewer
        model={model}
        file={file}
        preview={file.preview}
        note={binary ? "binary" : "too-large"}
        symbol={binary ? "doc.zipper" : "exclamationmark.triangle"}
        message={t(binary ? "files_binary_file" : "files_too_large", formatBytes(view.bytes, language))}
      />
    );
  }
  switch (view.kind) {
    case "text":
      // Monaco, under this layer, shows it.
      return null;
    case "loading":
      return <div data-note="loading" aria-busy="true" />;
    case "image":
      return <ImageView key={file.path} path={file.path} source={{ data: view.data }} bytes={view.bytes} />;
    case "binary":
      return <Placeholder note="binary" symbol="doc.zipper" message={t("files_binary_file", formatBytes(view.bytes, language))} />;
    case "too_large":
      return <Placeholder note="too-large" symbol="exclamationmark.triangle" message={t("files_too_large", formatBytes(view.bytes, language))} />;
    case "unreadable":
      return <Placeholder note="unreadable" symbol="xmark.octagon" message={t("files_unreadable")} />;
    case "directory":
      return <Placeholder note="directory" symbol="folder" message={t("files_folder_selected_hint")} />;
    case "failed":
      return <Placeholder note="read-failed" symbol="xmark.octagon" message={problemText(view.result) ?? ""} alert />;
  }
}

/**
 * What `files.write` refused, with a text of its own: a path outside the session's folder (a file the agent opened that
 * the engine no longer serves: it started again), or a file or folder that is gone and the engine does not make again.
 */
function saveProblemKey(result: ActionResult<unknown>): "files_error_outside" | "files_error_gone" | undefined {
  if (result.kind !== "failed" || result.error.kind !== "remote") return undefined;
  if (result.error.code === "invalid_params") return "files_error_outside";
  return result.error.code === "not_found" ? "files_error_gone" : undefined;
}

function FilesPanel({ sessionRef, root }: { sessionRef: SessionRef; root: string }) {
  const app = useApp();
  const t = useText();
  const problemText = useActionProblemText();
  const engine = useEngine(sessionRef.engineId);
  const connected = engine?.isConnected === true;
  // The own engine's files are on this disk (the context menu's criterion): previews read them where they are.
  const own = engine?.kind === "own" || sessionRef.engineId === OWN_ENGINE_ID;
  const [model] = useState(() =>
    filesMemoryOf(app.client).model(sessionRef, root, () => new FilesModel(root, filesCalls(app.context, sessionRef), { ...REMOTE_PREVIEWS, own })),
  );
  const subscribe = useCallback((listener: () => void) => model.subscribe(listener), [model]);
  const snapshot = useSyncExternalStore(subscribe, () => model.snapshot);
  const keyboard = terminalEnvironmentOf(app.client).keyboard;

  useEffect(() => {
    void model.start();
    return () => model.hide();
  }, [model]);
  useGitChanged(sessionRef, () => void model.refresh());

  const active = snapshot.open.find((file) => file.path === snapshot.active);
  const closing = snapshot.open.find((file) => file.path === snapshot.closing);
  const errorKey = active?.saveError === undefined ? undefined : saveProblemKey(active.saveError);

  // --- Monaco: one page for every text file -------------------------------------------------------------------------
  const bridge = useRef<MonacoBridge | undefined>(undefined);
  /** {@link bridge}, for the effects that fill it: a page that comes back (React's strict mode mounts twice) is filled again. */
  const [editorReady, setEditorReady] = useState<MonacoBridge | undefined>(undefined);
  /** The file whose text is in Monaco. */
  const mounted = useRef<string | undefined>(undefined);
  /** The text of the engine's that Monaco's comes from: a later one may be on its way to it. */
  const held = useRef<FileBase | undefined>(undefined);
  const [config] = useState<MonacoConfig>(() => ({ theme: monacoTheme(), lineNumbers: true, minimap: false, readOnly: false, fontSize: 13 }));
  const [editorWanted, setEditorWanted] = useState(() => model.snapshot.open.some((file) => file.path === model.snapshot.active && file.view.kind === "text"));
  /** The `reloads` of the file in Monaco that the editor has. */
  const mountedReloads = useRef(0);
  const activeText = active?.view.kind === "text" ? active : undefined;
  if (activeText !== undefined && !editorWanted) setEditorWanted(true);

  // The file in Monaco was closed: nothing of it may be kept again.
  if (mounted.current !== undefined && !snapshot.open.some((file) => file.path === mounted.current)) mounted.current = undefined;

  // What Monaco's page says of an edit takes a turn to arrive: a read must not replace a text typed just before.
  useEffect(() => model.attachEditor((path, saved) => mounted.current === path && bridge.current?.hasTyped(saved) === true), [model]);

  /** What Monaco holds of the file in it goes to the model (the page answers at once: same origin). */
  const keepMounted = useCallback(() => {
    const editor = bridge.current;
    const leaving = mounted.current;
    if (editor === undefined || leaving === undefined) return;
    void Promise.all([editor.getViewState(), editor.currentContent()]).then(([viewState, draft]) => model.keep(leaving, { viewState, draft }));
  }, [model]);

  useEffect(() => {
    const editor = bridge.current;
    if (activeText === undefined || editor === undefined || activeText.view.kind !== "text") return;
    if (mounted.current === activeText.path) {
      // A refresh found another text on the engine for the file in Monaco, and it has no changes: it goes in, in place.
      if (activeText.reloads === mountedReloads.current || activeText.dirty) return;
      mountedReloads.current = activeText.reloads;
      const { path, base } = activeText;
      void editor.getViewState().then((viewState) => {
        // Typed until this moment: it stays, over the text it was typed over.
        if (mounted.current !== path || editor.hasTyped(held.current?.text ?? "")) return;
        held.current = base;
        editor.setContent(base.text, viewState);
      });
      return;
    }
    keepMounted();
    mounted.current = activeText.path;
    mountedReloads.current = activeText.reloads;
    held.current = activeText.base;
    editor.setContent(activeText.draft ?? activeText.view.saved, activeText.viewState);
    editor.setLanguage(activeText.view.language);
  }, [activeText, model, editorReady, keepMounted]);

  // Leaving the tab (another tab, another session): the editor's text and place stay in the session's memory. A
  // layout effect, so the page is still there when it is read.
  useLayoutEffect(() => keepMounted, [keepMounted]);

  // `editor.open_file`'s range: selected once the file is in Monaco, then forgotten.
  useEffect(() => {
    const editor = bridge.current;
    const reveal = activeText?.reveal;
    if (editor === undefined || activeText === undefined || reveal === undefined || mounted.current !== activeText.path) return;
    editor.revealRange(reveal.line, reveal.column, reveal.endLine, reveal.endColumn);
    model.revealed(activeText.path, reveal.n);
  }, [activeText, model, editorReady]);

  // `editor.state` asks the tab on screen what its editor shows.
  useEffect(
    () =>
      editorViewsOf(app.client).register(sessionRef, {
        root,
        shown: async () => {
          const file = model.snapshot.open.find((open) => open.path === model.snapshot.active);
          if (file === undefined) return undefined;
          if (file.view.kind !== "text") return { path: file.path };
          const state = mounted.current === file.path ? await bridge.current?.getEditorState() : undefined;
          return { path: file.path, language: file.view.language, state };
        },
      }),
    [app.client, sessionRef, root, model],
  );

  // --- the context menu -------------------------------------------------------------------------------------
  const openMenu = useOpenContextMenu();
  const [menuError, setMenuError] = useState<"files_copy_failed" | "files_open_failed" | undefined>(undefined);
  const menuAction = (run: () => Promise<void>, failure: "files_copy_failed" | "files_open_failed") => {
    run().then(
      () => setMenuError(undefined),
      () => setMenuError(failure),
    );
  };
  /** An entry's menu: copy its full path or its name; on the own engine, open it or show it in the file manager. */
  const entryMenu = (path: string): ContextMenuEntry[] => [
    { kind: "item", id: "copy_full_path", icon: "doc.on.doc", text: t("files_copy_full_path"), run: () => menuAction(() => FilesSystem.copy(path), "files_copy_failed") },
    { kind: "item", id: "copy_name", icon: "doc.on.clipboard", text: t("files_copy_name"), run: () => menuAction(() => FilesSystem.copy(fileName(path)), "files_copy_failed") },
    ...(own
      ? ([
          { kind: "item", id: "open_with_default_app", icon: "arrow.up.forward.app", text: t("files_open_with_default_app"), run: () => menuAction(() => FilesSystem.open(path), "files_open_failed") },
          { kind: "item", id: "show_in_file_manager", icon: "folder", text: t("files_show_in_file_manager"), run: () => menuAction(() => FilesSystem.reveal(path), "files_open_failed") },
        ] as const)
      : []),
  ];

  /** The editor's text of `file`: Monaco's when it holds it, else what was kept. */
  const contentOf = useCallback(async (file: OpenFile): Promise<string | undefined> => {
    if (file.view.kind !== "text") return undefined;
    const fromEditor = mounted.current === file.path ? await bridge.current?.currentContent() : undefined;
    return fromEditor ?? file.draft ?? file.view.saved;
  }, []);

  const save = async (file: OpenFile | undefined, o?: { overwrite: boolean }): Promise<boolean> => {
    if (!connected || file === undefined || file.view.kind !== "text") return false;
    const content = await contentOf(file);
    return content === undefined ? false : model.save(file.path, content, o);
  };

  const answerClose = async (answer: "save" | "discard" | "cancel") => {
    if (closing === undefined) return;
    if (answer === "cancel") return model.cancelClose();
    if (answer === "discard") return model.close(closing.path);
    model.cancelClose();
    await save(closing);
    // Not written, or typed on meanwhile: there is something to save, and the file stays.
    if (model.snapshot.open.find((file) => file.path === closing.path)?.dirty !== true) model.close(closing.path);
    else void model.activate(closing.path);
  };

  return (
    <div
      className="koe-files"
      data-ref={refKey(sessionRef)}
      data-tree-hidden={snapshot.treeHidden}
      onKeyDown={(event) => {
        if (!isSaveShortcut(event, keyboard)) return;
        event.preventDefault();
        void save(active);
      }}
    >
      {snapshot.treeHidden ? null : (
        <aside className="koe-files-sidebar">
          <PanelHeader
            className="koe-files-sidebar-header"
            icon="folder"
            title={
              <span className="koe-files-root" title={root}>
                {fileName(root)}
              </span>
            }
            actions={
              <>
                <IconButton icon="arrow.clockwise" label={t("files_rescan")} size="sm" data-action="rescan" disabled={!connected} onClick={() => void model.refresh()} />
                <IconButton icon="sidebar.left" label={t("files_toggle_tree")} size="sm" data-action="toggle-tree" onClick={() => model.setTreeHidden(true)} />
              </>
            }
          />
          <FileTree connected={connected} model={model} snapshot={snapshot} onMenu={({ path, x, y }) => openMenu(entryMenu(path), { x, y })} />
        </aside>
      )}
      <section className="koe-files-detail">
        {snapshot.open.length > 0 || snapshot.treeHidden ? (
          <div className="koe-files-tabbar">
            {snapshot.treeHidden ? (
              <IconButton
                icon="sidebar.left"
                label={t("files_toggle_tree")}
                className="koe-files-tree-toggle"
                data-action="toggle-tree"
                onClick={() => model.setTreeHidden(false)}
              />
            ) : null}
            <TabStrip
              size="regular"
              className="koe-files-tabs"
              label={t("files_open_tabs")}
              items={snapshot.open.map((file) => ({
                id: file.path,
                label: file.name,
                tooltip: file.path,
                modified: file.dirty,
                modifiedLabel: t("files_modified"),
                closable: true,
              }))}
              selectedId={snapshot.active}
              onSelect={(path) => void model.activate(path)}
              onClose={(path) => model.requestClose(path)}
            />
            {activeText && FilesModel.supportsMarkdown(activeText.name) && (
              <IconButton
                icon={activeText.formatted ? "chevron.left.forwardslash.chevron.right" : "eye"}
                label={t(activeText.formatted ? "files_show_source" : "files_show_markdown")}
                onClick={() => model.toggleMarkdown(activeText.path)}
              />
            )}
            {activeText === undefined ? null : (
              <IconButton
                icon="square.and.arrow.down"
                label={t("save")}
                className="koe-files-save"
                data-action="save"
                disabled={!connected || !activeText.dirty || activeText.saving}
                onClick={() => void save(activeText)}
              />
            )}
          </div>
        ) : null}
        {menuError === undefined ? null : (
          <Notice tone="error" className="koe-files-error" data-error="menu">
            {t(menuError)}
          </Notice>
        )}
        {active?.saveError === undefined ? null : (
          <Notice tone="error" className="koe-files-error" data-error="save">
            {errorKey !== undefined ? t(errorKey) : t("engine_data_write_failed", problemText(active.saveError) ?? "")}
          </Notice>
        )}
        <div className="koe-files-viewer">
          {editorWanted ? (
            <div className="koe-files-editor" data-hidden={activeText === undefined || !!activeText.formatted}>
              <MonacoFrame
                page="editor"
                config={config}
                onBridge={(b) => {
                  bridge.current = b;
                  if (b === undefined) mounted.current = undefined;
                  setEditorReady(b);
                }}
                events={{
                  onModified: () => {
                    if (mounted.current !== undefined) model.markModified(mounted.current, held.current);
                  },
                  onSave: (content) => {
                    if (connected && mounted.current !== undefined) void model.save(mounted.current, content);
                  },
                }}
              />
            </div>
          ) : null}
          {activeText?.formatted && (
            <MarkdownPreview key={activeText.path} file={activeText} session={sessionRef} read={contentOf} />
          )}
          {activeText === undefined ? (
            <div className="koe-files-layer">
              <FileViewer model={model} file={active} />
            </div>
          ) : null}
        </div>
      </section>
      {closing === undefined ? null : (
        <ConfirmDialog
          title={t("files_unsaved_title", closing.name)}
          message={t("files_unsaved_message")}
          confirm={t("save")}
          disabled={!connected}
          alternative={{ label: t("files_discard"), destructive: true, onChoose: () => void answerClose("discard") }}
          onConfirm={() => void answerClose("save")}
          onCancel={() => void answerClose("cancel")}
        />
      )}
      {active?.conflict !== true || closing !== undefined ? null : (
        <ConfirmDialog
          title={t("files_overwrite_title")}
          message={t("files_overwrite_message")}
          confirm={t("files_overwrite")}
          cancel={t("project_context_keep_editing")}
          destructive
          disabled={!connected}
          onConfirm={() => void save(active, { overwrite: true })}
          onCancel={() => model.keepEditing(active.path)}
        />
      )}
    </div>
  );
}

export function FilesTab({ sessionRef }: { sessionRef: SessionRef }) {
  const session = useSession(sessionRef);
  if (session === undefined) return null;
  // A session moved to another folder is another tree.
  return <FilesPanel key={session.fullPath} sessionRef={sessionRef} root={session.fullPath} />;
}

/** The Mac's tab `files`, on every session. */
export const filesTab: TabContribution = Object.freeze({
  id: "files",
  icon: "folder",
  title: "session_tab_files",
  projectTab: false,
  available: ({ ref, canCall }: { ref: SessionRef; canCall: (engineId: string, method: string) => boolean }) => canCall(ref.engineId, RpcMethods.FilesList.name),
  render: ({ ref }: { ref: SessionRef }) => <FilesTab key={refKey(ref)} sessionRef={ref} />,
});

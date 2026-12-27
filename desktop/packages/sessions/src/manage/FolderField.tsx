/*
 * The folder of «Nueva sesión» and of «Nuevo proyecto»: the one chosen and «Elegir…», which opens the system's dialog
 * on this computer's engine and the engine's folders (`FolderBrowser`) on a remote one, in place of the form while it
 * is open: a path is never typed.
 */
import { Button, Dialog, Icon, TextField, useApp, useStateValue } from "@koe/shell";
import type { EngineView } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { FolderBrowser, type FolderUse } from "./folderBrowser";
import { folderName } from "./folderPath";

/** The px size of the folder's symbol in the folder box (the Mac's body-size symbol), and of the symbols of the browser. */
const FOLDER_ICON_SIZE = 14;
const CRUMB_ICON_SIZE = 10;

/** The folder chosen, or `empty`, with «Elegir…» beside it (without `onChoose`, the folder alone). */
export function FolderChoice({ folder, empty, disabled, onChoose }: { folder: string; empty: string; disabled: boolean; onChoose?: (() => void) | undefined }) {
  const t = useText();
  return (
    <div className="koe-folder-choice">
      <span className="koe-folder-box" title={folder}>
        <Icon name="folder.fill" size={FOLDER_ICON_SIZE} className="koe-folder-box-icon" />
        <span className="koe-folder-path" data-field="folder-path" data-empty={folder === "" ? "true" : undefined}>
          {folder === "" ? empty : <bdi dir="ltr">{folder}</bdi>}
        </span>
      </span>
      {onChoose !== undefined && (
        <Button data-action="pick-folder" disabled={disabled} onClick={onChoose}>
          {t("choose")}
        </Button>
      )}
    </div>
  );
}

/** The folder browser of a form on a remote engine. */
export interface FolderBrowsing {
  /** Opens the browser at `start`, else at the engine's home; `within`: a project's root, which it does not leave. */
  open(start?: string, within?: string): void;
  /** What the form shows in place of itself while the browser is open; null when it is not. */
  readonly dialog: ReactNode;
}

/** The browser of `engine`'s folders for a form that needs one for `use`; `onUse` hears the folder chosen, an absolute path. */
export function useFolderBrowsing(engine: EngineView | undefined, use: FolderUse, onUse: (path: string) => void): FolderBrowsing {
  const app = useApp();
  const [browser, setBrowser] = useState<FolderBrowser | null>(null);
  const online = engine?.isConnected === true;
  return {
    open: (start, within) => {
      if (engine === undefined) return;
      const { engineId } = engine;
      const next = new FolderBrowser((path) => app.dispatcher.request(engineId, RpcMethods.FoldersList, path === undefined ? {} : { path }), use, within);
      void next.open(start);
      setBrowser(next);
    },
    // Without connection the form explains it; the browser comes back with the engine.
    dialog:
      browser === null || !online ? null : (
        <FolderBrowserDialog
          browser={browser}
          projectName={(id) => engine.state.projects.get(id)?.name}
          onCancel={() => setBrowser(null)}
          onUse={(path) => {
            setBrowser(null);
            onUse(path);
          }}
        />
      ),
  };
}

/**
 * The engine's folders: where the open one is, the one above, those inside it and, for a project's root, «Nueva
 * carpeta…». «Usar» chooses the open one.
 */
function FolderBrowserDialog({ browser, projectName, onCancel, onUse }: { browser: FolderBrowser; projectName(id: string): string | undefined; onCancel(): void; onUse(path: string): void }) {
  const t = useText();
  const problemText = useActionProblemText();
  const { listing, failure, loading } = useStateValue(browser.state);
  const [newName, setNewName] = useState<string | null>(null);
  const [nameProblem, setNameProblem] = useState<string | null>(null);
  const list = useRef<HTMLUListElement>(null);
  const path = listing?.path;
  const forProject = browser.use === "project";
  /** The project's name; its folder's while this app does not have the project yet. */
  const named = (projectId: string, folder: string) => projectName(projectId) ?? folder;

  // Another folder: what was being named was for the last one, and the row pressed is gone, so the keys go to the new rows.
  useEffect(() => {
    setNewName(null);
    setNameProblem(null);
    const active = document.activeElement;
    if (active === null || active === document.body || !active.isConnected) list.current?.querySelector<HTMLElement>("button:not(:disabled)")?.focus();
  }, [path]);

  const useNewFolder = () => {
    if (newName === null) return;
    const folder = browser.newFolder(newName);
    if (folder.kind === "path") onUse(folder.path);
    else setNameProblem(folder.kind === "invalid" ? t("folder_name_invalid") : t("new_project_folder_taken", named(folder.folder.projectId ?? "", folder.folder.name)));
  };

  const crumbs = browser.crumbs;
  return (
    <Dialog
      open
      className="koe-folder-browser"
      title={t(forProject ? "new_project_folder" : "new_session_folder")}
      aria-busy={loading}
      cancelPlacement="leading"
      cancel={{ onAction: onCancel }}
      primary={{ label: t("folder_use"), onAction: () => path !== undefined && onUse(path), disabled: !browser.canUse }}
    >
      {failure !== undefined ? (
        <div className="koe-folder-failure" data-field="folder-failure">
          <p className="koe-form-error" role="alert">
            {problemText(failure.result)}
          </p>
          <div className="koe-folder-choice">
            <Button data-action="retry" onClick={() => void browser.retry()}>
              {t("retry")}
            </Button>
            {browser.canGoBack && (
              <Button variant="plain" data-action="back" onClick={() => void browser.goBack()}>
                {t("back")}
              </Button>
            )}
          </div>
        </div>
      ) : listing === undefined ? (
        <p className="koe-form-note">{t("loading")}</p>
      ) : (
        <div className="koe-new-session-form koe-folder-browser-body">
          <div className="koe-folder-crumbs" data-field="crumbs" title={listing.path}>
            {crumbs.map((crumb, index) => (
              <span key={crumb.path} className="koe-folder-crumb">
                {index > 0 && <Icon name="chevron.right" size={CRUMB_ICON_SIZE} className="koe-folder-box-icon" />}
                <button type="button" disabled={index === crumbs.length - 1} data-crumb={crumb.path} data-home={crumb.home ? "true" : undefined} onClick={() => void browser.open(crumb.path)}>
                  {crumb.name}
                </button>
              </span>
            ))}
          </div>
          <ul ref={list} className="koe-folder-list" data-field="folders">
            {listing.parent !== undefined && (
              <li>
                <button type="button" className="koe-folder-row" data-action="go-up" onClick={() => void browser.goUp()}>
                  <Icon name="arrow.up" size={FOLDER_ICON_SIZE} className="koe-folder-box-icon" />
                  <span className="koe-folder-row-name">{t("folder_go_up")}</span>
                </button>
              </li>
            )}
            {listing.folders.map((folder) => (
              <li key={folder.path}>
                <button type="button" className="koe-folder-row" data-folder={folder.name} disabled={!browser.admits(folder)} onClick={() => void browser.enter(folder)}>
                  <Icon name="folder.fill" size={FOLDER_ICON_SIZE} className="koe-folder-row-icon" />
                  <span className="koe-folder-row-name" title={folder.name}>
                    {folder.name}
                  </span>
                  {folder.projectId !== undefined && (
                    <span className="koe-folder-row-project">
                      {forProject ? t("folder_taken_by", named(folder.projectId, folder.name)) : named(folder.projectId, folder.name)}
                    </span>
                  )}
                  {browser.admits(folder) && <Icon name="chevron.right" size={CRUMB_ICON_SIZE} className="koe-folder-box-icon" />}
                </button>
              </li>
            ))}
          </ul>
          {listing.folders.length === 0 && <p className="koe-form-note">{t("folder_no_subfolders")}</p>}
          {listing.truncated && (
            <p className="koe-form-note" data-field="truncated">
              {t("folders_truncated")}
            </p>
          )}
          {forProject && listing.projectId !== undefined && (
            <p className="koe-form-error" data-field="folder-taken">
              {t("new_project_folder_taken", named(listing.projectId, folderName(listing.path)))}
            </p>
          )}
          {forProject && <p className="koe-form-note">{t("folder_browser_note")}</p>}
          {forProject &&
            (newName === null ? (
              <Button variant="plain" icon="folder.badge.plus" className="koe-new-folder" data-action="new-folder" onClick={() => setNewName("")}>
                {t("new_folder_ellipsis")}
              </Button>
            ) : (
              <div className="koe-form-field" role="group" aria-label={t("new_folder")}>
                <span className="koe-form-label">{t("new_folder")}</span>
                <div className="koe-folder-choice">
                  <TextField
                    autoFocus
                    data-field="new-folder"
                    className="koe-new-folder-name"
                    aria-label={t("new_session_name")}
                    placeholder={t("new_session_name")}
                    value={newName}
                    spellCheck={false}
                    onChange={(name) => {
                      setNameProblem(null);
                      setNewName(name);
                    }}
                    onKeyDown={(event) => {
                      // The new folder's, not the open one's: Enter uses it and Escape leaves it.
                      if (event.nativeEvent.isComposing || (event.key !== "Enter" && event.key !== "Escape")) return;
                      event.preventDefault();
                      event.stopPropagation();
                      if (event.key === "Enter") useNewFolder();
                      else setNewName(null);
                    }}
                  />
                  <Button data-action="use-new-folder" disabled={newName.trim() === ""} onClick={useNewFolder}>
                    {t("folder_use")}
                  </Button>
                </div>
                {nameProblem === null ? (
                  <span className="koe-form-note">{t("new_folder_note")}</span>
                ) : (
                  <span className="koe-form-error" role="alert">
                    {nameProblem}
                  </span>
                )}
              </div>
            ))}
        </div>
      )}
    </Dialog>
  );
}

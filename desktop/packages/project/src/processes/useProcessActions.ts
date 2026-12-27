/*
 * What a process's menu, the dock's action column and a chip's start/stop button do: the engine's actions,
 * whose refusal shows «No se pudo completar la acción»; «Eliminar», which asks first; «Editar», which opens the
 * editor; and the URL, in the system's browser or in the session's Web tab. The chips and the dock share it through
 * the project's dock state.
 */
import { useApp, useCanCall, useSession } from "@koe/shell";
import { useActionProblemText } from "@koe/sessions";
import type { ActionResult, SessionRef } from "@koe/state";
import { type ProjectProcess, RpcMethods } from "@koecode/koewire";
import { useCallback, useMemo } from "react";
import { ProcessDraft } from "./ProcessDraft";
import type { ProcessMenuItem } from "./ProcessesPanel";
import { ProcessCalls } from "./processCalls";
import type { ProjectDock } from "./processDock";

export interface ProcessActions {
  readonly calls: ProcessCalls;
  /** True when `webViewRef`'s session is this project's and may publish a page: «Abrir en la vista web» is offered. */
  readonly webView: boolean;
  /** `webViewRef` when {@link webView}: the session whose Web tab a process's page and loopback links open in. */
  readonly webViewRef: SessionRef | null;
  act(item: ProcessMenuItem, process: ProjectProcess): void;
  /** Sends `process.remove`, once the user said yes. */
  remove(process: ProjectProcess): void;
}

/**
 * The actions on the processes of (engine, project). `webViewRef` is the session on screen when it is on this
 * engine, whose Web tab a process's page opens in when it is this project's; `update` changes the project's dock state.
 */
export function useProcessActions(engineId: string, projectId: string, webViewRef: SessionRef | null, update: (change: Partial<ProjectDock>) => void): ProcessActions {
  const app = useApp();
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const calls = useMemo(() => new ProcessCalls(app.context, engineId, projectId), [app, engineId, projectId]);
  const shown = useSession(webViewRef);
  const webView = webViewRef !== null && shown?.projectId === projectId && canCall(engineId, RpcMethods.SessionSetWebView.name);

  const report = useCallback(
    (result: ActionResult<unknown>) => {
      const problem = problemText(result);
      if (problem !== null) update({ actionError: problem });
    },
    [problemText, update],
  );

  const act = (item: ProcessMenuItem, process: ProjectProcess) => {
    switch (item) {
      case "start":
      case "stop":
      case "restart":
        void calls.act(item, process.id).then(report);
        return;
      case "remove":
        update({ deleting: process });
        return;
      case "edit":
        update({ editing: ProcessDraft.of(process) });
        return;
      case "open_url":
        void calls.openInBrowser(process).catch((error: unknown) => app.log("process_open_url_failed", { error: String(error) }));
        return;
      case "open_webview":
        if (webViewRef !== null) void calls.openInWebView(webViewRef, process).then(report);
        return;
    }
  };

  const remove = (process: ProjectProcess) => void calls.act("remove", process.id).then(report);

  return { calls, webView, webViewRef: webView ? webViewRef : null, act, remove };
}

/*
 * What the processes' chips, panel and editor ask of the engine: `process.define/start/stop/restart/remove`
 * and `session.set_web_view`, all through the app's dispatcher. Nothing here changes the list: it changes only by the
 * engine's `process.upsert` / `process.removed` (processLists). Opening a URL follows the session's links' rule
 * (`linkPlace`): the system's browser or the session's Web tab, at the URL as the process has it.
 */
import { linkPlace } from "@koe/sessions";
import type { AppContext } from "@koe/shell";
import type { ActionResult, SessionRef } from "@koe/state";
import { type ProcessDefineResult, type ProjectProcess, RpcMethods } from "@koecode/koewire";
import type { ProcessDraft } from "./ProcessDraft";
import { terminalEnvironmentOf } from "../terminals/terminalEnvironment";
import { openInWebTab } from "../web/WebPages";

/** An action on one process, by the Mac's name for it. */
export type ProcessAction = "start" | "stop" | "restart" | "remove";

const METHODS = {
  start: RpcMethods.ProcessStart,
  stop: RpcMethods.ProcessStop,
  restart: RpcMethods.ProcessRestart,
  remove: RpcMethods.ProcessRemove,
} as const;

/** The process calls of one project on one engine. */
export class ProcessCalls {
  private readonly app: Pick<AppContext, "client" | "dispatcher" | "canCall" | "navigate">;
  readonly engineId: string;
  readonly projectId: string;

  constructor(app: Pick<AppContext, "client" | "dispatcher" | "canCall" | "navigate">, engineId: string, projectId: string) {
    this.app = app;
    this.engineId = engineId;
    this.projectId = projectId;
  }

  /** `process.start` / `stop` / `restart` / `remove` of `processId`. */
  act(action: ProcessAction, processId: string): Promise<ActionResult<unknown>> {
    const method = METHODS[action] as typeof RpcMethods.ProcessStart;
    return this.app.dispatcher.request(this.engineId, method, { projectId: this.projectId, processId });
  }

  /** `process.define` of what `draft` holds (checked before, with {@link ProcessDraft.validate}). */
  define(draft: ProcessDraft): Promise<ActionResult<ProcessDefineResult>> {
    return this.app.dispatcher.request(this.engineId, RpcMethods.ProcessDefine, draft.params(this.projectId));
  }

  /**
   * «Abrir en el navegador»: the system's browser, at the process's URL as it is. Only where the session's links go
   * there (`linkPlace`): a remote engine's loopback page is never offered it and is not opened.
   */
  openInBrowser(process: ProjectProcess): Promise<void> {
    if (process.url === undefined || linkPlace(this.engineId, process.url) !== "browser") return Promise.resolve();
    return terminalEnvironmentOf(this.app.client).system.open(process.url);
  }

  /**
   * «Abrir en la vista web»: the page of session `ref`, loaded here and published with `session.set_web_view`, the
   * URL as the process has it (a remote engine's loopback goes through its tunnel), and the session's Web tab brought
   * to the front.
   */
  openInWebView(ref: SessionRef, process: ProjectProcess): Promise<ActionResult<unknown>> {
    return openInWebTab(this.app, ref, process.url ?? "");
  }
}

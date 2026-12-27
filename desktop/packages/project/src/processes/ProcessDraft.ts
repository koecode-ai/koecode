import type { ActionResult } from "@koe/state";
import type { TextArguments, TextKey } from "@koe/texts";
import type { ProcessDefineParams, ProjectProcess, ProjectProcessState, Text } from "@koecode/koewire";

/** Where a process is, as the Mac and the iPhone tell it (`ProjectProcessState`): its dot, its text, its actions. */
export type ProcessPhase =
  | "idle"
  | "running"
  | "stopping"
  | "stopped"
  /** Ended by itself with code 0: «Terminado». */
  | "finished"
  /** Ended by itself with another code, or could not be launched: «Falló (código N)», in red. */
  | "failed";

export const ProcessPhase = {
  /** Every phase, in the order of the type. */
  all: ["idle", "running", "stopping", "stopped", "finished", "failed"] as readonly ProcessPhase[],

  /** A state this version does not know reads as stopped: it can be started again. */
  of(state: ProjectProcessState): ProcessPhase {
    const known: string = state;
    switch (known) {
      case "idle":
      case "running":
      case "stopping":
      case "stopped":
      case "failed":
        return known;
      case "exited":
        return "finished";
      default:
        return "stopped";
    }
  },

  /** Alive: «Parar» and «Reiniciar» (not while stopping); otherwise «Arrancar». */
  isAlive(phase: ProcessPhase): boolean {
    return phase === "running" || phase === "stopping";
  },
};

/** `process.state` as a {@link ProcessPhase}. */
export function processPhase(process: ProjectProcess): ProcessPhase {
  return ProcessPhase.of(process.state);
}

/** What the editor shows under its fields when a save did not go. Android's `ProcessDraftError`. */
export type ProcessDraftError =
  | { readonly kind: "name_required" }
  | { readonly kind: "command_required" }
  | { readonly kind: "name_taken"; readonly name: string }
  /** The engine refused it and said why (`RpcError.detail`, a `process_error_*` of its catalog). */
  | { readonly kind: "engine"; readonly detail: Text }
  /** It did not reach the engine, the app may not call it there, or the engine did not answer (nor say why). */
  | { readonly kind: "problem"; readonly problem: "unavailable" | "not_connected" | "failed" };

export const ProcessDraftError = {
  nameRequired: { kind: "name_required" } as ProcessDraftError,
  commandRequired: { kind: "command_required" } as ProcessDraftError,
  nameTaken: (name: string): ProcessDraftError => ({ kind: "name_taken", name }),

  /** Why `result` (of `process.define`) did not go; null when it did. */
  of(result: ActionResult<unknown>): ProcessDraftError | null {
    switch (result.kind) {
      case "done":
        return null;
      case "unavailable":
      case "not_connected":
        return { kind: "problem", problem: result.kind };
      case "failed": {
        const error = result.error;
        const detail = error.kind === "remote" ? error.error?.detail : undefined;
        return detail === undefined ? { kind: "problem", problem: "failed" } : { kind: "engine", detail };
      }
    }
  },
};

/** The Mac's text of a check made here (`process_error_*`) and its arguments; undefined for the engine's and the problems. */
export function processDraftErrorText(error: ProcessDraftError): { readonly key: TextKey; readonly args: TextArguments[TextKey] } | undefined {
  switch (error.kind) {
    case "name_required":
      return { key: "process_error_name_required", args: [] };
    case "command_required":
      return { key: "process_error_command_required", args: [] };
    case "name_taken":
      return { key: "process_error_name_taken", args: [error.name] };
    default:
      return undefined;
  }
}

/**
 * What the editor («Añadir proceso» / «Editar proceso») holds: the fields as typed, and the id of the process
 * ({@link isNew}: a UUID made here, the client's, as `process.define` takes). Android's `ProcessDraft`.
 */
export class ProcessDraft {
  readonly id: string;
  readonly isNew: boolean;
  readonly name: string;
  readonly command: string;
  readonly folder: string;
  readonly url: string;

  constructor(fields: { id: string; isNew: boolean; name?: string; command?: string; folder?: string; url?: string }) {
    this.id = fields.id;
    this.isNew = fields.isNew;
    this.name = fields.name ?? "";
    this.command = fields.command ?? "";
    this.folder = fields.folder ?? "";
    this.url = fields.url ?? "";
  }

  /** A new process, with a fresh id. */
  static create(): ProcessDraft {
    return new ProcessDraft({ id: crypto.randomUUID(), isNew: true });
  }

  /** `process` to edit. */
  static of(process: ProjectProcess): ProcessDraft {
    return new ProcessDraft({
      id: process.id,
      isNew: false,
      name: process.name,
      command: process.command,
      folder: process.folder ?? "",
      url: process.url ?? "",
    });
  }

  /** This draft with `changes` typed. */
  with(changes: Partial<Pick<ProcessDraft, "name" | "command" | "folder" | "url">>): ProcessDraft {
    return new ProcessDraft({ ...this.fields(), ...changes });
  }

  /**
   * Why it cannot be saved among `processes` (the project's), checked before asking the engine as the Mac does
   * (`ProjectProcessesPanel.validate`); null when it can. The name first, then the command, then a name another
   * process of the project has, case ignored.
   */
  validate(processes: readonly ProjectProcess[]): ProcessDraftError | null {
    const trimmed = this.name.trim();
    if (trimmed === "") return ProcessDraftError.nameRequired;
    if (this.command.trim() === "") return ProcessDraftError.commandRequired;
    const lower = trimmed.toLowerCase();
    if (processes.some((process) => process.id !== this.id && process.name.toLowerCase() === lower)) return ProcessDraftError.nameTaken(trimmed);
    return null;
  }

  /** `process.define` for project `projectId`: trimmed; a blank folder or URL is none. */
  params(projectId: string): ProcessDefineParams {
    const folder = this.folder.trim();
    const url = this.url.trim();
    return {
      projectId,
      processId: this.id,
      name: this.name.trim(),
      command: this.command.trim(),
      ...(folder === "" ? {} : { folder }),
      ...(url === "" ? {} : { url }),
    };
  }

  private fields(): { id: string; isNew: boolean; name: string; command: string; folder: string; url: string } {
    return { id: this.id, isNew: this.isNew, name: this.name, command: this.command, folder: this.folder, url: this.url };
  }
}

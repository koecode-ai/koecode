import type { HeldListKind } from "@koe/state";
import { type ProcessListParams, type ProcessListResult, type ProjectProcess, RpcMethods } from "@koecode/koewire";

/** Whose processes: a project's (`process.list {project_id}`). Android's `ProcessScopeRef`. */
export interface ProcessScopeRef {
  readonly projectId: string;
}

export const ProcessScopeRef = {
  of: (projectId: string): ProcessScopeRef => ({ projectId }),
};

/**
 * A project's processes as this app holds them: the engine's order (by creation).
 * Immutable; events change it through {@link processLists}. `process.list` has no `seq`: it is loaded between two
 * events of the store's queue, so every event read after it is newer, and each `process.upsert` carries the whole
 * process with its `rev`. Android's `ProcessList`.
 */
export class ProcessList {
  readonly processes: readonly ProjectProcess[];

  constructor(processes: readonly ProjectProcess[]) {
    this.processes = processes;
  }

  /** The result of `process.list` for `scope`: only that project's (an engine answers by project anyway). */
  static of(scope: ProcessScopeRef, result: ProcessListResult): ProcessList {
    return new ProcessList(result.processes.filter((process) => process.projectId === scope.projectId));
  }

  /** `process.upsert`: replaced in place when its `rev` is higher than the copy held, or appended at the end. */
  upsert(process: ProjectProcess): ProcessList {
    const index = this.processes.findIndex((item) => item.id === process.id);
    if (index < 0) return new ProcessList([...this.processes, process]);
    if (process.rev <= this.processes[index]!.rev) return this;
    return new ProcessList(this.processes.map((item, at) => (at === index ? process : item)));
  }

  /** `process.removed`. */
  remove(processId: string): ProcessList {
    return new ProcessList(this.processes.filter((process) => process.id !== processId));
  }

  /** The process `processId`, if the list has it. */
  get(processId: string): ProjectProcess | undefined {
    return this.processes.find((process) => process.id === processId);
  }
}

/**
 * A project's processes as a held list of the engine's state: `process.list`, `process.upsert` (the
 * highest `rev` wins) and `process.removed`. The list changes only through these events, never through the result
 * of an action, and the app's store loads it again with the sessions, on a new connection and after a gap.
 */
export const processLists: HeldListKind<ProcessScopeRef, ProcessListParams, ProcessListResult, ProcessList> = {
  id: "project.processes",
  method: RpcMethods.ProcessList,
  keyOf: (key) => key.projectId,
  params: (key) => ({ projectId: key.projectId }),
  fromResult: (result, key) => ProcessList.of(key, result),
  reduce(list, frame, key) {
    const message = frame.message;
    switch (message.type) {
      case "process.upsert":
        return message.process.projectId === key.projectId ? list.upsert(message.process) : null;
      case "process.removed":
        return message.projectId === key.projectId ? list.remove(message.processId) : null;
      default:
        return null;
    }
  },
};

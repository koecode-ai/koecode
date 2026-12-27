import type { ProjectProcess } from "@koecode/koewire";
import { ProcessPhase, processPhase } from "./ProcessDraft";

/**
 * The project bar's order (the Mac's `barOrder`): the processes that failed first, then those running, then the rest,
 * each in the project's own order. `shown` are the ids already on screen, which keep their place whatever their state
 * becomes: starting one never moves the row under the pointer. New ones go after them.
 */
export function barOrder(processes: readonly ProjectProcess[], shown: readonly string[]): readonly ProjectProcess[] {
  const kept = shown.flatMap((id) => processes.filter((process) => process.id === id));
  const added = processes.filter((process) => !shown.includes(process.id));
  const failed = (process: ProjectProcess) => processPhase(process) === "failed";
  const alive = (process: ProjectProcess) => ProcessPhase.isAlive(processPhase(process));
  return [...kept, ...added.filter(failed), ...added.filter(alive), ...added.filter((process) => !failed(process) && !alive(process))];
}

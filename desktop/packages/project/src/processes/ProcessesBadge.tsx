/*
 * How many of a project's processes run, on its row in the sidebar (the Mac's `ProjectProcessesBadge`,
 * apple/Shared/Processes/ProjectProcessStateStyle.swift): a green capsule with a play symbol and the count,
 * «N procesos en marcha» as its name and tooltip; nothing when none runs. The project's processes are a held list,
 * so it follows the engine's `process.upsert` and `process.removed` live.
 */
import { Icon, slot, useCanCall, useHeldList } from "@koe/shell";
import { useText } from "@koe/texts";
import { type ProjectProcess, RpcMethods } from "@koecode/koewire";
import { ProcessPhase, processPhase } from "./ProcessDraft";
import { ProcessScopeRef, processLists } from "./ProcessList";

/** The processes that run (the Mac's `runningCount`: running or stopping). */
export function runningProcesses(processes: readonly ProjectProcess[]): number {
  return processes.filter((process) => ProcessPhase.isAlive(processPhase(process))).length;
}

/** The px size of the badge's play symbol (the Mac's 8 pt). */
const BADGE_ICON_SIZE = 8;

/** Project `projectId`'s running processes on engine `engineId`, when the engine has processes at all. */
export function ProjectProcessesBadge({ engineId, projectId }: { engineId: string; projectId: string }) {
  const canCall = useCanCall();
  if (!canCall(engineId, RpcMethods.ProcessList.name)) return null;
  return <HeldProcessesBadge engineId={engineId} projectId={projectId} />;
}

function HeldProcessesBadge({ engineId, projectId }: { engineId: string; projectId: string }) {
  const t = useText();
  const list = useHeldList(engineId, processLists, ProcessScopeRef.of(projectId));
  const running = runningProcesses(list?.processes ?? []);
  if (running === 0) return null;
  const label = t("processes_running", running);
  return (
    <span className="koe-project-processes" role="img" aria-label={label} title={label} data-running={running}>
      <Icon name="play.fill" size={BADGE_ICON_SIZE} />
      <span className="koe-project-processes-count" aria-hidden="true">
        {running}
      </span>
    </span>
  );
}

/** The badge on each project's row of the sidebar. */
export const processesBadgeSlot = slot("sidebar.projectRowAccessory", {
  id: "processes",
  order: 10,
  render: ({ engineId, projectId }) => <ProjectProcessesBadge engineId={engineId} projectId={projectId} />,
});

/*
 * The project in the project's bar: its badge and name, which open its main session on the Agent tab (the Mac's
 * `ProjectBarView`, apple/Shared/Processes/ProjectBarView.swift, and `ProjectBarContainer`, which opens the
 * main session). First in the bar, before the plans' chips and the processes.
 */
import { ProjectBadge, useAppContext, useClientState } from "@koe/shell";
import { useText } from "@koe/texts";
import { projectSessionRef } from "../plans/planNavigation";
import "./project.css";

/** The badge's size in the bar (the Mac's `ProjectIconView(size: 13)`). */
const BADGE_SIZE = 13;

export function ProjectBarName({ engineId, projectId }: { engineId: string; projectId: string }) {
  const app = useAppContext();
  const t = useText();
  const state = useClientState();
  const project = state.engine(engineId)?.state.projects.get(projectId);
  if (project === undefined) return null;

  const open = () => {
    const ref = projectSessionRef(app.client.state.value, engineId, projectId);
    if (ref !== undefined) app.navigate({ kind: "session", ref, tab: "agent" });
  };
  return (
    <button type="button" className="koe-project-bar-name" data-action="open-project" title={t("project_overview")} onClick={open}>
      <ProjectBadge engineId={engineId} project={project} name={project.name} size={BADGE_SIZE} />
      <span className="koe-project-bar-name-text">{project.name}</span>
    </button>
  );
}

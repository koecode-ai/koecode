import type { AppContext } from "@koe/shell";
import type { ClientState, SessionRef } from "@koe/state";
import { planSelection } from "./PlanTabModel";

/**
 * The session of a project where its plans open: `preferred` when it is a session of that project on that
 * engine (the one on screen), else the project's main session (`Project.main_session_id`), else another of
 * its sessions on that engine, the first in the sidebar's order. Undefined: the engine or the project is not
 * there, or it has no session.
 */
export function projectSessionRef(state: ClientState, engineId: string, projectId: string, preferred?: SessionRef | null): SessionRef | undefined {
  const engine = state.engine(engineId);
  if (engine === undefined) return undefined;
  const { sessions, projects } = engine.state;
  if (preferred != null && preferred.engineId === engineId && sessions.get(preferred.sessionId)?.projectId === projectId) return preferred;
  const project = projects.get(projectId);
  if (project === undefined) return undefined;
  const main = project.mainSessionId;
  if (main !== undefined && sessions.get(main)?.projectId === projectId) return { engineId, sessionId: main };
  const others = [...sessions.values()].filter((session) => session.projectId === projectId).sort((a, b) => a.sortOrder - b.sortOrder);
  const first = others[0];
  return first === undefined ? undefined : { engineId, sessionId: first.id };
}

/**
 * Opens the Plan tab of a project in `ref`, on plan `planId` (a chip, a notification), or as it was (null:
 * «+N»). False when the window could not go there.
 */
export function openPlanTab(app: AppContext, ref: SessionRef, projectId: string, planId: string | null): boolean {
  if (planId !== null) planSelection(app.client, ref.engineId, projectId).set(planId);
  return app.navigate({ kind: "session", ref, tab: "plan" });
}

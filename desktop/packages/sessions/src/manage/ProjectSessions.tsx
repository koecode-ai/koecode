/*
 * The project's Sesiones tab (the Mac's `ProjectTabView`): the project's sessions,
 * its main one first with «Principal», each with its dot, name, folder and state in words; how many are running;
 * pressing one opens it; «Nueva sesión» opens the form with this engine and this project chosen. A session
 * without a project has no such tab.
 */
import { type TabContribution, useApp, useCanCall, useEngine, useSession } from "@koe/shell";
import { type SessionRef, SessionOrder, isRunning, refKey } from "@koe/state";
import { useTexts } from "@koe/texts";
import { type Project, RpcMethods, type Session } from "@koecode/koewire";
import { SessionDot } from "../SessionDot";
import { sessionStatus, statusText } from "../sessionStatus";

/** The px size of a session's dot in the project's list (the Mac's 10 pt). */
const PROJECT_SESSION_DOT = 10;
import { newSessionForm } from "./newSession";
import { isMainSession } from "./sessionActions";
import "./manage.css";

/** The sessions of `project` on `engine`'s state as the tab lists them: the main one first, then the engine's order. Koe is not one. */
export function projectSessions(order: SessionOrder, project: Project): Session[] {
  const sessions = [...order.project(project.id)];
  return [...sessions.filter((s) => isMainSession(s, project)), ...sessions.filter((s) => !isMainSession(s, project))];
}

export function ProjectSessions({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const { t, language } = useTexts();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const canCall = useCanCall();
  if (session === undefined || engine === undefined || session.projectId === undefined) return null;
  const project = engine.state.projects.get(session.projectId);
  if (project === undefined) return null;
  const sessions = projectSessions(SessionOrder.of(engine.state), project);
  const running = sessions.filter(isRunning).length;
  const canCreate = engine.isConnected && canCall(sessionRef.engineId, RpcMethods.SessionCreate.name);
  return (
    <section className="koe-project-sessions" data-project-id={project.id} aria-label={t("sessions")}>
      <header className="koe-project-sessions-header">
        {running > 0 && <span className="koe-project-sessions-running">{t("project_sessions_running", running)}</span>}
        <span className="koe-spacer" />
        {canCreate && (
          <button
            type="button"
            data-action="new-session"
            onClick={() => newSessionForm(app.client).show({ engineId: sessionRef.engineId, projectId: project.id })}
          >
            {t("new_session")}
          </button>
        )}
      </header>
      {sessions.length === 0 ? (
        <p className="koe-empty">{t("no_sessions")}</p>
      ) : (
        <ul className="koe-project-session-list">
          {sessions.map((s) => {
            const ref: SessionRef = { engineId: sessionRef.engineId, sessionId: s.id };
            const status = sessionStatus(s);
            const on = isRunning(s);
            const main = isMainSession(s, project);
            return (
              <li key={s.id}>
                <button
                  type="button"
                  className="koe-project-session-row"
                  data-ref={refKey(ref)}
                  data-main={main ? "true" : undefined}
                  data-running={on ? "true" : undefined}
                  onClick={() => app.navigation.select(ref)}
                >
                  <SessionDot engine={engine} color={status.color} size={PROJECT_SESSION_DOT} />
                  <span className="koe-project-session-text">
                    <span className="koe-project-session-title">
                      <span className="koe-project-session-name">{s.name}</span>
                      {main && <span className="koe-main-badge">{t("main_session_badge")}</span>}
                    </span>
                    <span className="koe-project-session-path" title={s.fullPath}>
                      {s.path}
                    </span>
                  </span>
                  <span className="koe-project-session-status" data-status={status.kind}>
                    {statusText(status, t, language)}
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}

/** The project's Sesiones tab. */
export const projectSessionsTab: TabContribution = Object.freeze({
  id: "sessions",
  icon: "bubble.left.and.bubble.right",
  title: "sessions",
  projectTab: true,
  render: ({ ref }: { ref: SessionRef }) => <ProjectSessions key={refKey(ref)} sessionRef={ref} />,
});

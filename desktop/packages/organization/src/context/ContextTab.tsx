import { Button, EmptyState, Icon, Notice, ScreenHeader, Spinner, TextArea, useApp, useCanCall, useClientState, useEngine, useStateValue } from "@koe/shell";
import { actionProblem, type SessionRef } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { type Project, RpcMethods } from "@koecode/koewire";
import { useEffect, useMemo, useState } from "react";
import { CONTEXT_GUIDE_PAGE } from "../common/guidePages";
import { Markdown } from "../common/Markdown";
import { problemText } from "../common/problems";
import { KnowledgeBrowser, KnowledgeEditingMark } from "../knowledge/KnowledgeBrowser";
import { KnowledgeScopeRef } from "../knowledge/KnowledgeList";
import { ConfirmDialog, useNow } from "../plans/planPieces";
import { ContextDraft, MAX_CONTEXT_LENGTH, contextChangeText, contextDraft, runningSessions } from "../project/ProjectFacts";
import { ProblemNote } from "../common/ProblemNote";
import "../common/organization.css";
import "../project/project.css";

/**
 * The Contexto tab of every session of a project (the Mac's `ProjectTabView.contextTab`):
 * the knowledge browser of the project with its context pinned first, and beside the list what is selected: the
 * context, or an entry with its reader or its editor. No project card and no explanations: the screen's «?» opens
 * the guide, and the project is customized from its row in the sidebar.
 */
export function ContextTab({ sessionRef }: { sessionRef: SessionRef }) {
  const t = useText();
  const state = useClientState();
  const session = state.session(sessionRef);
  const project = session?.projectId === undefined ? undefined : state.engine(sessionRef.engineId)?.state.projects.get(session.projectId);
  const scope = useMemo(() => (project === undefined ? null : KnowledgeScopeRef.project(project.id)), [project?.id]); // eslint-disable-line react-hooks/exhaustive-deps
  if (project === undefined || scope === null) {
    return (
      <div className="koe-context-tab" data-state="loading">
        <p className="koe-context-loading">
          <Spinner />
          <span>{t("loading")}</span>
        </p>
      </div>
    );
  }
  return (
    <div className="koe-context-tab" data-project={project.id}>
      <ScreenHeader icon="text.book.closed" title={t("project_tab_context")} guidePage={CONTEXT_GUIDE_PAGE} />
      <KnowledgeBrowser
        engineId={sessionRef.engineId}
        scope={scope}
        pinned={{
          className: "koe-context-row",
          row: <ContextRow engineId={sessionRef.engineId} project={project} />,
          detail: <ContextPane engineId={sessionRef.engineId} project={project} />,
        }}
      />
    </div>
  );
}

/** The context's pinned row (the Mac's `ProjectContextKnowledgeRow`), with a pencil while it is edited. */
function ContextRow({ engineId, project }: { engineId: string; project: Project }) {
  const t = useText();
  const app = useApp();
  const draft = useStateValue(contextDraft(app.client, engineId, project.id));
  return (
    <>
      <span className="koe-context-symbol" aria-hidden="true">
        <Icon name="doc.text" size={14} />
      </span>
      <span className="koe-knowledge-row-text">
        <span className="koe-knowledge-row-title">
          <span className="koe-knowledge-row-name">{t("project_context")}</span>
          {draft.editing && <KnowledgeEditingMark />}
        </span>
        <span className="koe-knowledge-row-summary">{project.context === undefined ? t("knowledge_context_row_empty") : t("knowledge_context_row_summary")}</span>
      </span>
    </>
  );
}

/**
 * The context of the project (the Mac's `ProjectContextPane`): in Markdown with its last change, an explicit
 * edit mode with «Guardar» and «Cancelar», and after saving how many running sessions keep the previous
 * one. The draft lives outside the tab (`contextDraft`), so it survives a change of tab or of session.
 */
export function ContextPane({ engineId, project }: { engineId: string; project: Project }) {
  const t = useText();
  const texts = useTexts();
  const app = useApp();
  const state = useClientState();
  const engine = useEngine(engineId);
  const canCall = useCanCall();
  const canSave = engine?.isConnected === true && canCall(engineId, RpcMethods.ProjectSetContext.name);
  const store = contextDraft(app.client, engineId, project.id);
  const draft = useStateValue(store);
  const context = project.context;
  const now = useNow(60_000);
  const [savedWithRunning, setSavedWithRunning] = useState<number | null>(null);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  // The stored context, unless the user has changes of their own (someone else's edit is picked up).
  useEffect(() => {
    if (!ContextDraft.hasChanges(store.value)) store.set(ContextDraft.load(store.value, context));
  }, [store, context]);

  const beginEditing = () => {
    const current = store.value;
    store.set({ ...(ContextDraft.hasChanges(current) ? current : ContextDraft.load(current, context)), editing: true });
    setSavedWithRunning(null);
  };
  const discard = () => {
    setConfirmingDiscard(false);
    store.set({ ...ContextDraft.load(store.value, context), editing: false });
  };
  const cancel = () => (ContextDraft.hasChanges(store.value) ? setConfirmingDiscard(true) : discard());
  const commit = () => {
    const current = store.value;
    if (!ContextDraft.hasChanges(current) || !canSave) return;
    const running = runningSessions(state, engineId, project.id);
    store.set(ContextDraft.saved(current));
    setProblem(null);
    setSavedWithRunning(running);
    void app.dispatcher.request(engineId, RpcMethods.ProjectSetContext, { projectId: project.id, context: current.text }).then((result) => {
      const found = actionProblem(result);
      if (found === null) return;
      // Not saved: the text goes back to the editor, with why.
      setSavedWithRunning(null);
      setProblem(problemText(texts, found));
      store.set({ text: current.text, loaded: current.loaded, editing: true });
    });
  };

  const change = contextChangeText(t, texts.language, project, state, engineId, now);
  const length = ContextDraft.length(draft);
  return (
    <div className="koe-context-pane" data-editing={draft.editing ? "true" : undefined}>
      <div className="koe-context-title-row">
        <h3>{t("project_context")}</h3>
        {draft.editing ? (
          <>
            <Button onClick={cancel}>{t("cancel")}</Button>
            <Button variant="primary" disabled={!ContextDraft.hasChanges(draft) || !canSave} onClick={commit}>
              {t("save")}
            </Button>
          </>
        ) : (
          context !== undefined && (
            <Button icon="pencil" disabled={!canSave} onClick={beginEditing}>
              {t("edit")}
            </Button>
          )
        )}
      </div>
      {change !== null && <p className="koe-context-change">{change}</p>}
      {savedWithRunning !== null && !draft.editing && (
        <p className="koe-context-saved" role="status">
          <Icon name="checkmark.circle.fill" size={14} />
          {savedWithRunning === 0 ? t("project_context_saved") : savedWithRunning === 1 ? t("project_context_saved_one_running") : t("project_context_saved_running", savedWithRunning)}
        </p>
      )}
      {problem !== null && <ProblemNote problem={problem} onClose={() => setProblem(null)} />}
      {draft.editing ? (
        <>
          {ContextDraft.isStale(draft, context) && (
            <Notice
              tone="warning"
              icon="exclamationmark.triangle.fill"
              role="alert"
              actions={
                <Button size="sm" onClick={() => store.set({ ...ContextDraft.load(store.value, context), editing: true })}>
                  {t("project_context_use_new")}
                </Button>
              }
            >
              {t("project_context_changed_while_editing")}
            </Notice>
          )}
          <TextArea
            className="koe-context-editor"
            aria-label={t("project_context")}
            value={draft.text}
            onChange={(text) => store.set({ ...store.value, text })}
            onKeyDown={(event) => {
              if (event.key === "s" && (event.ctrlKey || event.metaKey)) {
                event.preventDefault();
                commit();
              }
            }}
          />
          <p className="koe-context-length" data-too-long={length > MAX_CONTEXT_LENGTH ? "true" : undefined}>
            {length > MAX_CONTEXT_LENGTH && <span>{t("project_context_too_long", MAX_CONTEXT_LENGTH)}</span>}
            <span className="koe-context-count">{t("project_context_length", length, MAX_CONTEXT_LENGTH)}</span>
          </p>
        </>
      ) : context !== undefined ? (
        <div className="koe-context-document">
          <Markdown text={context} />
        </div>
      ) : (
        <EmptyState
          className="koe-knowledge-empty"
          symbol="doc.text"
          headline={<span className="koe-context-empty-title">{t("project_context_empty_title")}</span>}
          action={
            <Button variant="primary" disabled={!canSave} onClick={beginEditing}>
              {t("project_context_write")}
            </Button>
          }
        />
      )}
      {confirmingDiscard && <ConfirmDialog message={t("project_context_discard_title")} action={t("project_context_discard")} cancel={t("project_context_keep_editing")} onCancel={() => setConfirmingDiscard(false)} onConfirm={discard} />}
    </div>
  );
}

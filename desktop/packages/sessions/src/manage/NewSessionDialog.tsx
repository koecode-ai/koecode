/*
 * The sidebar's «+» and «Nueva sesión»: the menu at the top level, the form
 * inside a project. The new session opens as soon as the engine answers; a refusal is said in the app's language
 * and the form stays as it was. «Nuevo proyecto» is `NewProjectDialog.tsx`. In a project «Nuevo proyecto…» drafted,
 * «Crear» first asks whether the user trusts its folder when the engine has no answer for it, as «Nuevo proyecto» does
 * (`useFolderTrustQuestion`, in place of the form while it waits).
 */
import {
  Button,
  Dialog,
  IconButton,
  Menu,
  MenuItem,
  Select,
  Slot,
  type SlotContribution,
  TextField,
  engineName,
  engineStatusLabel,
  slot,
  useApp,
  useCanCall,
  useClientState,
  useNavigation,
  useStateValue,
} from "@koe/shell";
import { CreationId, type SessionRef } from "@koe/state";
import { useText } from "@koe/texts";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { AgentFields, useAgentPick } from "./AgentPicker";
import { NO_AGENT_CHOICE } from "./agentForm";
import { FolderChoice, useFolderBrowsing } from "./FolderField";
import { folderInside, isAbsolutePath, relativeTo } from "./folderPath";
import { folderPickerOf } from "./folderPicker";
import {
  type NewSessionDraft,
  type NewSessionPreset,
  type ProjectProgress,
  canCreate,
  changedDraft,
  createBlocker,
  createSession,
  folderProject,
  folderRefusalKey,
  initialDraft,
  newProjectForm,
  newSessionForm,
  projectEngines,
  projectFormEngines,
  resumeOf,
  sessionFormEngines,
} from "./newSession";
import { Field } from "./Field";
import { useFolderTrustQuestion } from "./FolderTrustDialog";
import { NewProjectDialog } from "./NewProjectDialog";
import "./manage.css";

/**
 * The `plus` of the sidebar's header, as the Mac's (`MacSidebarView.swift`): at the top level a menu with
 * «Nueva sesión» and «Nuevo proyecto»; inside a project «Nueva sesión» for it, at once. It stays while an engine
 * can create a session or one is without connection (the form then explains why); nothing when every connected
 * engine refuses `session.create` and none is without connection, and inside a project when its engine is not one
 * of those (the form never moves to another engine).
 */
export function NewSessionButton() {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const canCall = useCanCall();
  const { openProject } = useNavigation();
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  const engines = sessionFormEngines(state, canCall);
  if (openProject !== null) {
    if (!engines.some((engine) => engine.engineId === openProject.engineId)) return null;
    return (
      <IconButton
        icon="plus"
        label={t("new_session")}
        className="koe-new-session-button"
        data-action="new-session"
        onClick={() => newSessionForm(app.client).show({ engineId: openProject.engineId, projectId: openProject.projectId, inProject: true })}
      />
    );
  }
  if (engines.length === 0) return null;
  const canProject = projectFormEngines(state, canCall).length > 0;
  return (
    <>
      <IconButton
        ref={button}
        icon="plus"
        label={t("new_session")}
        className="koe-new-session-button"
        data-action="new-menu"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      />
      <Menu open={open} onClose={() => setOpen(false)} anchor={button} label={t("new_session")}>
        <MenuItem
          label={t("new_session")}
          icon="terminal"
          data={{ "data-action": "new-session" }}
          onSelect={() => {
            setOpen(false);
            newSessionForm(app.client).show();
          }}
        />
        {canProject && (
          <MenuItem
            label={t("new_project")}
            icon="folder.badge.plus"
            data={{ "data-action": "new-project" }}
            onSelect={() => {
              setOpen(false);
              newProjectForm(app.client).show();
            }}
          />
        )}
      </Menu>
    </>
  );
}

/** The form, while it is open (`newSessionForm(client).show(preset)`). */
export function NewSessionDialog() {
  const app = useApp();
  const preset = useStateValue(newSessionForm(app.client).state);
  if (preset === null) return null;
  return <NewSessionFormView preset={preset} onClose={() => newSessionForm(app.client).hide()} />;
}

/**
 * «Nueva sesión»: the folder, the agent (only the installed ones; «Más agentes…» opens Settings › Agents) with its
 * model, and the name (which follows the folder until it is typed). The agent and the model are the project's, or the
 * engine's defaults, until others are chosen, and only what was chosen is sent (`agentForm.ts`). The session takes its
 * agent's permission mode, and changes it inside. Inside a project the folder is its root or one in it;
 * from the top level (with the engine, when there is more than one) the folder decides the project: the one whose
 * root holds it. The engine keeps sessions per project, so a folder in none offers «Nuevo proyecto…» with it, which
 * comes back here with everything as it was and the project drafted: «Crear» then makes the project with this session as
 * its main one, in one `project.create`. An engine with no project yet is never a dead end. On an engine without
 * connection it offers nothing of it (no name, folder, agent, «Más agentes…» nor «Nuevo proyecto…»): the engine
 * picker, its explanation (the `engine.offlineExplanation` slot) and «Crear» off; what was written stays, and comes
 * back when the engine connects.
 */
function NewSessionFormView({ preset, onClose }: { preset: NewSessionPreset; onClose(): void }) {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const canCall = useCanCall();
  const navigation = useNavigation();
  const problemText = useActionProblemText();
  const engines = useMemo(() => sessionFormEngines(state, canCall), [state, canCall]);
  const selectedProject = navigation.selected === null ? undefined : state.session(navigation.selected)?.projectId;
  // What the draft's project was picked from (the form's preset, or the engine chosen in its picker), to pick it again
  // when the engine's projects arrive (it had not connected yet).
  const [origin, setOrigin] = useState<ProjectOrigin>(() => ({ preset, selected: navigation.selected, selectedProject }));
  const [draft, setDraft] = useState<NewSessionDraft | null>(() => initialDraft(engines, preset, navigation.selected, selectedProject));
  // The name follows the folder until the person types one (the Mac's `onChange(of: selectedDirectory)`).
  const [nameTyped, setNameTyped] = useState(preset.name !== undefined || preset.resume?.name !== undefined);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // What an earlier try in a drafted project already created (its picture refused), so «Crear» goes on from there.
  const [progress, setProgress] = useState<ProjectProgress>({});
  const [ids] = useState(() => new CreationId());
  // The user chose the folder (and so the project, or none), or «Nuevo proyecto…» drafted one: from then on the
  // engine's projects no longer move it.
  const [projectTouched, setProjectTouched] = useState(preset.newProject !== undefined);
  // The name, the last field, takes the focus: the only one that is typed.
  const nameField = useRef<HTMLInputElement>(null);
  const folderTrust = useFolderTrustQuestion();

  const engine = draft === null ? undefined : engines.find((e) => e.engineId === draft.engineId);
  const online = engine?.isConnected === true;
  const change = useCallback(
    (changes: Partial<NewSessionDraft>) => {
      setError(null);
      setDraft((current) => {
        if (current === null) return current;
        const engineId = changes.engineId ?? current.engineId;
        return changedDraft(current, changes, nameTyped, engines.find((e) => e.engineId === engineId)?.state.projects);
      });
    },
    [engines, nameTyped],
  );
  // The project whose agent and model the session takes: the folder's, or the one drafted for it.
  const projectAgent = draft === null ? undefined : draft.projectId === null ? draft.newProject : engine?.state.projects.get(draft.projectId);
  const agentPick = useAgentPick(draft === null ? undefined : engine, draft?.selection ?? NO_AGENT_CHOICE, projectAgent);

  // An engine that had not connected when the form opened (or was chosen) gave no project: when its projects arrive,
  // the form takes the one it would have started on, until the user chooses a folder.
  const projectIds = online ? [...engine.state.projects.keys()].join("\n") : "";
  useEffect(() => {
    if (draft === null || projectTouched || draft.projectId !== null || projectIds === "") return;
    const next = initialDraft(engines, { ...origin.preset, engineId: draft.engineId }, origin.selected, origin.selectedProject);
    if (next !== null && next.projectId !== null) change({ projectId: next.projectId, subfolder: next.subfolder, selection: draft.selection });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectIds, draft?.engineId, draft?.projectId, projectTouched]);

  const browsing = useFolderBrowsing(engine, "session", (path) => chooseFolder(path));

  if (draft === null || engine === undefined) {
    return (
      <Dialog open className="koe-new-session" title={t("new_session")} cancel={{ onAction: onClose, label: t("close") }}>
        <p className="koe-form-note">{t("new_session_no_engine")}</p>
      </Dialog>
    );
  }

  const blocker = createBlocker(draft, agentPick.form);
  const ready = online && !busy && canCreate(draft) && blocker === null && !agentPick.loading;
  const own = engine.kind === "own";
  const project = draft.projectId === null ? undefined : engine.state.projects.get(draft.projectId);
  const root = project?.rootDirectory;
  const picker = preset.inProject !== true;
  const canNewProject = projectEngines(state, canCall).some((e) => e.engineId === engine.engineId);

  /** «Más agentes…»: Settings › Agents of this engine, where the agents not installed are, with how to install them. */
  const toAgentSettings = () => {
    onClose();
    app.navigation.openSettings("agent", draft.engineId);
  };

  /** «Nuevo proyecto…» with the folder chosen: that form, which comes back here with the new project and this form as it was. */
  const toNewProject = () => {
    onClose();
    newProjectForm(app.client).show({
      engineId: draft.engineId,
      folder: draft.subfolder.trim(),
      forSession: { engineId: draft.engineId, resume: resumeOf(draft, nameTyped) },
    });
  };

  const chooseEngine = (engineId: string) => {
    const picked: ProjectOrigin = { preset: { engineId }, selected: null, selectedProject: undefined };
    const next = initialDraft(engines, picked.preset, picked.selected, picked.selectedProject);
    if (next === null) return;
    // The new engine's project is the form's pick again, also when it has not connected yet.
    setOrigin(picked);
    setProjectTouched(false);
    change({ engineId: next.engineId, projectId: next.projectId, subfolder: "" });
  };

  /**
   * A folder chosen (absolute): inside a project, one in its root; from the top level, the project that holds it, or
   * none (the form then offers «Nuevo proyecto…» with it).
   */
  const chooseFolder = (path: string) => {
    if (!picker) {
      if (root === undefined) return;
      const inside = relativeTo(root, path);
      if (inside === null) setError(t("new_session_folder_outside", project?.name ?? root));
      else change({ subfolder: inside });
      return;
    }
    setProjectTouched(true);
    const found = path.trim() === "" ? undefined : folderProject(engine.state, path);
    change(found ?? { projectId: null, subfolder: path.trim() });
  };

  const pickFolder = async () => {
    try {
      const chosen = await folderPickerOf(app.client).pick({ title: t("select_folder"), ...(folder === "" ? {} : { start: folder }) });
      if (chosen !== null) chooseFolder(chosen);
    } catch {
      setError(t("folder_picker_failed"));
    }
  };

  const submit = async () => {
    if (!ready) return;
    setBusy(true);
    setError(null);
    const creation = await createSession(app.dispatcher, draft, folderTrust.trust, agentPick.form.sent, progress, ids);
    setBusy(false);
    if (creation.kind === "done") {
      onClose();
      app.navigation.select(creation.ref);
      return;
    }
    if (creation.step === "image") {
      // The project and its session are made: the picture is said, and «Crear» opens the session without it.
      setProgress({ ...creation.progress, image: true });
      setError(t("project_image_rejected"));
      return;
    }
    const refusal = folderRefusalKey(creation);
    setError(refusal !== null ? t(refusal) : problemText(creation.result));
  };

  // The engine's folders, in place of the form while one is chosen.
  if (browsing.dialog !== null) return browsing.dialog;

  const folder = draft.subfolder.trim() === "" ? (root ?? "") : root === undefined || isAbsolutePath(draft.subfolder) ? draft.subfolder : folderInside(root, draft.subfolder);
  // A folder chosen that is in no project of the engine, nor in the one drafted for this session.
  const loose = draft.projectId === null && draft.newProject === undefined && draft.subfolder.trim() !== "";
  const inProject =
    project !== undefined ? t("new_session_in_project", project.name) : draft.newProject !== undefined ? t("new_session_in_new_project", draft.newProject.name.trim()) : undefined;

  // The question on the drafted project's folder, right before it is made: the form comes back once it is answered.
  if (folderTrust.dialog !== null) return folderTrust.dialog;

  return (
    <Dialog
      open
      className="koe-new-session"
      title={t("new_session")}
      aria-busy={busy}
      initialFocus={nameField}
      cancelPlacement="leading"
      cancel={{ onAction: () => !busy && onClose() }}
      primary={{ label: t("create_session"), onAction: () => void submit(), disabled: !ready }}
    >
      <div className="koe-new-session-form">
        {picker && engines.length > 1 && (
          <Field label={t("engine")}>
            <Select
              data-field="engine"
              value={draft.engineId}
              disabled={busy}
              options={engines.map((e) => ({ value: e.engineId, label: e.snapshot.presentation.state === "connected" ? engineName(e, t) : engineStatusLabel(e, t) }))}
              onChange={chooseEngine}
            />
          </Field>
        )}

        {engine.snapshot.presentation.state !== "connected" && (
          <div className="koe-new-session-offline" data-offline-engine={engine.engineId}>
            <Slot id="engine.offlineExplanation" ctx={{ engineId: engine.engineId }} />
          </div>
        )}

        {online && (
          <>
            <Field label={t("new_session_folder")} note={picker ? inProject : undefined} group>
              <FolderChoice
                folder={folder}
                empty={project === undefined ? t("new_session_no_folder") : ""}
                disabled={busy}
                onChoose={own ? () => void pickFolder() : picker || root !== undefined ? () => browsing.open(folder === "" ? undefined : folder, picker ? undefined : root) : undefined}
              />
            </Field>
            {loose && (
              <div className="koe-new-session-no-project" data-field="no-project">
                <p className="koe-form-note">{t(canNewProject ? "new_session_folder_no_project" : "new_session_no_project")}</p>
                {canNewProject && (
                  <Button variant="primary" icon="folder.badge.plus" data-action="new-project" disabled={busy} onClick={toNewProject}>
                    {t("new_project_ellipsis")}
                  </Button>
                )}
              </div>
            )}

            <AgentFields pick={agentPick} selection={draft.selection} busy={busy} onSelect={(selection) => change({ selection })} onMoreAgents={toAgentSettings} />

            <Field label={t("new_session_name")}>
              <TextField
                ref={nameField}
                data-field="name"
                value={draft.name}
                disabled={busy}
                placeholder={t("session_name")}
                onChange={(name) => {
                  setNameTyped(true);
                  change({ name });
                }}
              />
            </Field>
          </>
        )}

        {error !== null && (
          <p className="koe-form-error" role="alert">
            {error}
          </p>
        )}
      </div>
    </Dialog>
  );
}

/** What «Nueva sesión» picks its project from: {@link initialDraft}'s preset and selection. */
interface ProjectOrigin {
  readonly preset: NewSessionPreset;
  readonly selected: SessionRef | null;
  readonly selectedProject: string | undefined;
}

/** The «+» in the sidebar's header, and its two forms. */
export const newSessionSlot: SlotContribution = slot("sidebar.header", {
  id: "new-session",
  order: 10,
  render: () => (
    <>
      <NewSessionButton />
      <NewSessionDialog />
      <NewProjectDialog />
    </>
  ),
});

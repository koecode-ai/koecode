/*
 * «Nuevo proyecto»: the name first, with the focus (the folder's until it is typed), the root folder (the system's
 * picker on the own engine, the engine's own folders on a remote one: `FolderField.tsx`), the project's own agent and model, which its
 * sessions start on (the engine's default agent of sessions until another is chosen, as in «Nueva sesión»: `AgentPicker.tsx`), the
 * colour (the one the engine would give, `useNextColor`) and the icon (the default symbol), drawn in it. «Crear» makes the project, which the engine
 * makes with its main session at the root, opens that session and leaves the sidebar inside the project, as the Mac's `MacProjectActions.createProject`. A
 * picture may stand for the icon («Elegir imagen…»; choosing an icon removes it; sent with `project.set_image` once the project exists; a file the engine
 * would not take is said at once and the project can still be made). Opened from «Nueva sesión» (`forSession`) it
 * makes nothing: «Continuar» goes back to that form with the project drafted, which «Crear» there makes with that
 * form's session as its main one, in one `project.create`; cancelling goes back too. A refusal is said in the
 * app's language and the form stays open; trying again does not repeat what was done. On an engine without
 * connection it offers nothing of it (no folder, name, colour, icon nor picture): the engine picker, its explanation
 * (the `engine.offlineExplanation` slot) and «Crear» off; what was written stays, and comes back when it connects.
 * Right before its `project.create` (here, or in «Nueva sesión» for a drafted project), whether the user trusts the
 * folder when the engine has no answer for it (`useFolderTrustQuestion`, in place of the form while it waits).
 */
import {
  Button,
  Dialog,
  PROJECT_ICONS,
  ProjectSymbol,
  SYSTEM_COLORS,
  Select,
  Slot,
  TextField,
  badgeColor,
  engineName,
  engineStatusLabel,
  projectIconName,
  useApp,
  useCanCall,
  useClientState,
  useStateValue,
} from "@koe/shell";
import { useTexts } from "@koe/texts";
import { CreationId } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { type CSSProperties, useMemo, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { AgentFields, useAgentPick } from "./AgentPicker";
import { Field } from "./Field";
import { useFolderTrustQuestion } from "./FolderTrustDialog";
import { type AgentSelection, NO_AGENT_CHOICE } from "./agentForm";
import { FolderChoice, useFolderBrowsing } from "./FolderField";
import { folderName } from "./folderPath";
import { folderPickerOf } from "./folderPicker";
import {
  type NewProjectDraft,
  type NewProjectPreset,
  PROJECT_COLOR_TEXT,
  type ProjectProgress,
  canCreateProject,
  createProject,
  folderRefusalKey,
  initialProjectDraft,
  newProjectForm,
  newSessionForm,
  projectFormEngines,
  sessionInNewProject,
  takenBy,
} from "./newSession";
import { useNextColor } from "./nextColor";
import { type ChosenPicture, PICTURE_TYPES, readPicture } from "./projectPicture";

/** The form, while it is open (`newProjectForm(client).show(preset)`). */
export function NewProjectDialog() {
  const app = useApp();
  const preset = useStateValue(newProjectForm(app.client).state);
  if (preset === null) return null;
  const close = () => {
    newProjectForm(app.client).hide();
    // Opened from «Nueva sesión»: back to it as it was.
    if (preset.forSession !== undefined) newSessionForm(app.client).show(preset.forSession);
  };
  return <NewProjectFormView preset={preset} onClose={close} />;
}

function NewProjectFormView({ preset, onClose }: { preset: NewProjectPreset; onClose(): void }) {
  const app = useApp();
  const { t, language } = useTexts();
  const state = useClientState();
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const engines = useMemo(() => projectFormEngines(state, canCall), [state, canCall]);
  const [draft, setDraft] = useState<NewProjectDraft | null>(() => initialProjectDraft(engines, preset));
  const [nameTyped, setNameTyped] = useState(false);
  // The colour chosen by hand: it stays, whatever the engine and the one it would give.
  const [chosenColor, setChosenColor] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // What an earlier try already created, so trying again after a refusal goes on from there.
  const [progress, setProgress] = useState<ProjectProgress>({});
  const [ids] = useState(() => new CreationId());
  const nameField = useRef<HTMLInputElement>(null);
  const pictureInput = useRef<HTMLInputElement>(null);
  const [picture, setPicture] = useState<ChosenPicture | null>(null);
  const folderTrust = useFolderTrustQuestion();
  const forSession = preset.forSession;
  // The project's own agent and model, if the person chose them: what its sessions start on.
  const [selection, setSelection] = useState<AgentSelection>(NO_AGENT_CHOICE);

  const engine = draft === null ? undefined : engines.find((e) => e.engineId === draft.engineId);
  const agentPick = useAgentPick(engine, selection);
  // The colour the engine would give, until the person chooses one.
  const nextColor = useNextColor(engine);
  const color = chosenColor ?? nextColor;

  const browsing = useFolderBrowsing(engine, "project", (folder) => change({ folder }));

  if (draft === null || engine === undefined) {
    return (
      <Dialog open className="koe-new-project" title={t("new_project")} cancel={{ onAction: onClose, label: t("close") }}>
        <p className="koe-form-note">{t("new_session_no_engine")}</p>
      </Dialog>
    );
  }

  const own = engine.kind === "own";
  const online = engine.isConnected;
  const canPicture = canCall(engine.engineId, RpcMethods.ProjectSetImage.name);
  const taken = online ? takenBy(draft, engine.state, progress.projectId) : undefined;
  const ready = online && canCreateProject(draft, engine.state, progress.projectId) && !agentPick.loading;

  const change = (changes: Partial<NewProjectDraft>) => {
    setError(null);
    // Another engine or folder is another project: nothing done for the old one is reused.
    if (changes.engineId !== undefined || changes.folder !== undefined) setProgress({});
    setDraft((current) => {
      if (current === null) return current;
      const next = { ...current, ...changes };
      return !nameTyped && changes.folder !== undefined ? { ...next, name: next.folder.trim() === "" ? "" : folderName(next.folder) } : next;
    });
  };

  const chooseEngine = (engineId: string) => {
    // Its own folders, agents and colours; what was typed and drawn stays.
    setSelection(NO_AGENT_CHOICE);
    change({ engineId, folder: "" });
  };

  const pickFolder = async () => {
    try {
      const chosen = await folderPickerOf(app.client).pick({ title: t("select_new_project_folder") });
      if (chosen !== null) change({ folder: chosen });
    } catch {
      setError(t("folder_picker_failed"));
    }
  };

  const choosePicture = async (file: File | undefined) => {
    if (file === undefined) return;
    setError(null);
    const chosen = await readPicture(file);
    if (chosen === null) {
      setError(t("project_image_rejected"));
      return;
    }
    setPicture(chosen);
  };

  const submit = async () => {
    if (busy || !ready) return;
    const { agent, model } = agentPick.form.sent;
    const project: NewProjectDraft = {
      ...draft,
      ...(color === undefined ? {} : { color }),
      ...(agent === undefined ? {} : { agent: agent.id }),
      ...(model === undefined ? {} : { model }),
      ...(picture === null ? {} : { image: picture.data }),
    };
    if (forSession !== undefined) {
      // Back to «Nueva sesión» with the project drafted: its «Crear» makes both, the session as the main one.
      newProjectForm(app.client).hide();
      newSessionForm(app.client).show(sessionInNewProject(forSession, project));
      return;
    }
    setBusy(true);
    setError(null);
    const creation = await createProject(app.dispatcher, project, folderTrust.trust, progress, undefined, ids);
    setBusy(false);
    if (creation.kind === "done") {
      setProgress({});
      newProjectForm(app.client).hide();
      app.navigation.select(creation.ref);
      app.navigation.enterProject(draft.engineId, creation.projectId);
      return;
    }
    setProgress(creation.progress);
    if (creation.step === "image") {
      // The project is made: the picture goes, it is said, and «Crear» goes on without it.
      setPicture(null);
      setError(t("project_image_rejected"));
      return;
    }
    const refusal = folderRefusalKey(creation);
    setError(refusal !== null ? t(refusal) : problemText(creation.result));
  };

  /** «Más agentes…»: Settings › Agents of this engine, where the agents not installed are, with how to install them. */
  const toAgentSettings = () => {
    newProjectForm(app.client).hide();
    app.navigation.openSettings("agent", draft.engineId);
  };

  // The engine's folders, in place of the form while one is chosen.
  if (browsing.dialog !== null) return browsing.dialog;
  // The question on the folder, right before the project is made: the form comes back once it is answered.
  if (folderTrust.dialog !== null) return folderTrust.dialog;

  return (
    <Dialog
      open
      className="koe-new-project"
      title={t("new_project")}
      aria-busy={busy}
      initialFocus={nameField}
      cancelPlacement="leading"
      cancel={{ onAction: () => !busy && onClose() }}
      primary={{ label: t(forSession === undefined ? "create" : "new_project_continue"), onAction: () => void submit(), disabled: busy || !ready }}
    >
      <div className="koe-new-session-form">
        {forSession !== undefined && (
          <p className="koe-form-note" data-field="for-session">
            {t("new_project_for_session_note")}
          </p>
        )}
        {engines.length > 1 && (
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
            <Field label={t("project_name")}>
              <TextField
                ref={nameField}
                data-field="name"
                value={draft.name}
                disabled={busy}
                placeholder={t("project_name")}
                onChange={(name) => {
                  setNameTyped(true);
                  change({ name });
                }}
              />
            </Field>

            <Field label={t("new_project_folder")} note={t("select_new_project_folder")} group>
              <FolderChoice
                folder={draft.folder}
                empty={t("select_folder")}
                disabled={busy}
                onChoose={own ? () => void pickFolder() : () => browsing.open()}
              />
            </Field>
            {taken !== undefined && (
              <p className="koe-form-error" role="alert" data-field="folder-taken">
                {t("new_project_folder_taken", taken.name)}
              </p>
            )}

            <AgentFields
              pick={agentPick}
              selection={selection}
              busy={busy}
              note={t("project_agent_note")}
              onSelect={(chosen) => {
                setError(null);
                setSelection(chosen);
              }}
              onMoreAgents={toAgentSettings}
            />

            <Field label={t("project_color")} group>
              <div className="koe-new-project-swatches" role="radiogroup" aria-label={t("project_color")}>
                {SYSTEM_COLORS.map((swatch) => (
                  <button
                    key={swatch}
                    type="button"
                    role="radio"
                    aria-checked={color === swatch}
                    aria-label={t(PROJECT_COLOR_TEXT[swatch])}
                    title={t(PROJECT_COLOR_TEXT[swatch])}
                    data-color={swatch}
                    disabled={busy}
                    className="koe-new-project-swatch"
                    style={{ backgroundColor: badgeColor(swatch) }}
                    onClick={() => {
                      setError(null);
                      setChosenColor(swatch);
                    }}
                  />
                ))}
              </div>
            </Field>

            <Field label={t("project_icon")} group>
              {/* The icon in the project's colour; with a picture, which shows instead, dimmed, and one chosen removes it. */}
              <div className="koe-new-project-icons" role="radiogroup" aria-label={t("project_icon")} data-dimmed={picture === null ? undefined : "true"} style={{ "--koe-project-color": badgeColor(color ?? "blue") } as CSSProperties}>
                {PROJECT_ICONS.map(({ name, symbol }) => (
                  <button
                    key={symbol}
                    type="button"
                    role="radio"
                    aria-checked={picture === null && draft.icon === symbol}
                    aria-label={projectIconName(name, language)}
                    data-symbol={symbol}
                    disabled={busy}
                    className="koe-new-project-icon"
                    onClick={() => {
                      setPicture(null);
                      change({ icon: symbol });
                    }}
                  >
                    <ProjectSymbol symbol={symbol} />
                  </button>
                ))}
              </div>
            </Field>

            {canPicture && (
              <Field label={t("new_project_picture")} note={t("project_picture_note")} group>
                <div className="koe-new-project-picture">
                  {picture !== null && <img className="koe-new-project-picture-preview" src={picture.preview} alt={t("new_project_picture")} data-field="picture-preview" />}
                  <Button data-action="pick-picture" disabled={busy} onClick={() => pictureInput.current?.click()}>
                    {t(picture === null ? "project_picture_select" : "project_picture_change")}
                  </Button>
                  {picture !== null && (
                    <Button variant="plain" data-action="remove-picture" disabled={busy} onClick={() => setPicture(null)}>
                      {t("project_picture_remove")}
                    </Button>
                  )}
                  <input
                    ref={pictureInput}
                    type="file"
                    hidden
                    accept={PICTURE_TYPES.join(",")}
                    aria-label={t("new_project_picture")}
                    className="koe-new-project-picture-input"
                    onChange={(event) => {
                      void choosePicture(event.target.files?.[0]);
                      event.target.value = "";
                    }}
                  />
                </div>
              </Field>
            )}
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

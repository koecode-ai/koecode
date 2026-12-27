/*
 * The process editor: the Mac's `ProjectProcessEditorSheet`. «Añadir proceso» or «Editar
 * proceso», with the name, the command, the folder and the URL. «Guardar» checks first as the Mac does (a name, a
 * command, a name no other process of the project has, case ignored) and sends nothing when it fails; otherwise it
 * sends `process.define` and closes only once the engine accepts it. A refusal shows the engine's reason in the
 * app's language and keeps what was typed.
 */
import { useActionProblemText } from "@koe/sessions";
import { Dialog, TextField } from "@koe/shell";
import { type TextKey, useText } from "@koe/texts";
import type { ProjectProcess } from "@koecode/koewire";
import { useEffect, useId, useRef, useState } from "react";
import { type ProcessDraft, processDraftErrorText } from "./ProcessDraft";
import type { ProcessCalls } from "./processCalls";

export interface ProcessEditorProps {
  readonly draft: ProcessDraft;
  /** The project's processes now, for the check of a taken name. */
  readonly processes: readonly ProjectProcess[];
  readonly calls: ProcessCalls;
  /** The engine accepted it: the editor closes. */
  onSaved(processId: string): void;
  onCancel(): void;
}

type Field = "name" | "command" | "folder" | "url";

/** The sheet's width (apple/Shared/Processes/ProjectProcessesPanel.swift). */
const EDITOR_WIDTH = 480;

const FIELDS: readonly { field: Field; label: TextKey; placeholder: TextKey; code?: boolean }[] = [
  { field: "name", label: "process_field_name", placeholder: "process_name_placeholder" },
  { field: "command", label: "process_field_command", placeholder: "process_command_placeholder", code: true },
  { field: "folder", label: "process_field_folder", placeholder: "process_folder_placeholder" },
  { field: "url", label: "process_field_url", placeholder: "process_url_placeholder" },
];

export function ProcessEditor({ draft: initial, processes, calls, onSaved, onCancel }: ProcessEditorProps) {
  const t = useText();
  const problemText = useActionProblemText();
  const [draft, setDraft] = useState(initial);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const alive = useRef(true);
  const ids = useId();
  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  const save = async () => {
    if (saving) return;
    const local = draft.validate(processes);
    if (local !== null) {
      const text = processDraftErrorText(local);
      setError(text === undefined ? null : t(text.key, ...text.args));
      return;
    }
    setError(null);
    setSaving(true);
    const result = await calls.define(draft);
    if (!alive.current) return;
    setSaving(false);
    const problem = problemText(result);
    if (problem === null) onSaved(draft.id);
    else setError(problem);
  };

  const title = t(draft.isNew ? "process_add" : "process_edit");
  // The shared sheet: Enter in a field saves, Escape cancels (`.defaultAction`, `.cancelAction`).
  return (
    <Dialog
      open
      className="koe-process-editor"
      data-process={draft.id}
      title={title}
      width={EDITOR_WIDTH}
      primary={{ label: t("save"), disabled: saving, onAction: () => void save() }}
      cancel={{ onAction: onCancel }}
    >
      <div className="koe-process-fields">
        {FIELDS.map(({ field, label, placeholder, code }) => (
          <div key={field} className="koe-process-field">
            <label htmlFor={`${ids}-${field}`}>{t(label)}</label>
            <TextField
              id={`${ids}-${field}`}
              name={field}
              value={draft[field]}
              placeholder={t(placeholder)}
              spellCheck={false}
              autoCapitalize="off"
              autoCorrect="off"
              data-code={code ? "true" : undefined}
              onChange={(text) => setDraft(draft.with({ [field]: text }))}
            />
          </div>
        ))}
      </div>
      {error !== null ? (
        <div className="koe-process-editor-error" role="alert">
          {error}
        </div>
      ) : null}
    </Dialog>
  );
}

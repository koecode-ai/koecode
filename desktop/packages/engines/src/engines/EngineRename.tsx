import { type EngineId, type EngineRegistry, NO_LOGGER, type SessionEvent } from "@koe/koewire-client";
import { useActionProblemText } from "@koe/sessions";
import { Notice, TextField, useApp, useCanCall, useEngine } from "@koe/shell";
import type { EngineView } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { type ReactNode, useState } from "react";

/** The longest name the engine takes (`engine.rename`). */
export const ENGINE_NAME_MAX = 64;

/** Whether the engine's name can be changed from here: it is connected and lets this app call it. */
export function mayRename(view: EngineView | undefined, canCall: (engineId: EngineId, method: string) => boolean): boolean {
  return view !== undefined && view.isConnected && canCall(view.engineId, RpcMethods.EngineRename.name);
}

/**
 * Keeps the registry's names and colours as the engines say them: `engine.changed` from any engine renames or
 * recolours it there at once, without reconnecting (the sidebar, the tray, Settings and the «Link device» sheet read it
 * from there).
 */
export class EngineNames {
  private readonly stop: () => void;

  constructor(registry: EngineRegistry, onEvent: (engineId: "*", handler: (engineId: EngineId, event: SessionEvent) => void) => () => void, logger = NO_LOGGER) {
    this.stop = onEvent("*", (engineId, event) => {
      if (event.kind !== "event") return;
      const message = event.frame.message;
      if (message.type !== "engine.changed") return;
      void registry.rename(engineId, message.engine.engineName).then((entry) => {
        if (entry !== null) logger("engine_renamed", { engine_id: engineId });
      }, () => { /* The registry logs failed writes. */ });
      if (message.engine.engineColor !== undefined) registry.setColor(engineId, message.engine.engineColor);
    });
  }

  dispose(): void {
    this.stop();
  }
}

export function EngineRename({ engineId, name, registry }: { engineId: EngineId; name: string; registry: EngineRegistry }): ReactNode {
  const t = useText();
  const app = useApp();
  const view = useEngine(engineId);
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  if (!mayRename(view, canCall)) return name;
  const blank = draft.trim() === "";
  const rename = async (): Promise<void> => {
    if (blank || busy) return;
    if (draft.trim() === name) return setEditing(false);
    setBusy(true);
    setProblem(null);
    const result = await app.dispatcher.request(engineId, RpcMethods.EngineRename, { name: draft.trim() });
    setBusy(false);
    if (result.kind === "done") {
      registry.rename(engineId, result.value.engine.engineName);
      setEditing(false);
    } else {
      setEditing(false);
      setProblem(problemText(result));
    }
  };

  return (
    <>
      <div className="koe-engine-rename">
          <TextField
            onFocus={event => event.currentTarget.select()}
            onBlur={() => setEditing(false)}
            onKeyDown={event => {
              if (event.nativeEvent.isComposing || !editing) return;
              if (event.key === "Escape" || event.key === "Enter") {
                event.preventDefault();
                event.stopPropagation();
                if (event.key === "Escape") setEditing(false);
                else void rename();
              }
            }}
            className="koe-engine-rename-field"
            data-field="engine-name"
            aria-label={t("engine_settings_name")}
            value={editing ? draft : name}
            maxLength={ENGINE_NAME_MAX}
            disabled={busy}
            invalid={editing && blank}
            onChange={(text) => {
              setEditing(true);
              setDraft(text);
              setProblem(null);
            }}
          />
          {editing && blank && <span role="alert">{t("engine_rename_blank")}</span>}
          {problem === null ? null : (
            <Notice tone="error" data-rename="failed">
              {problem}
            </Notice>
          )}
        </div>

    </>
  );
}

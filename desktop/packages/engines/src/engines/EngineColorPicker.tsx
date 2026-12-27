/*
 * The engine's colour, chosen by the user: «Color» under the name in «Información» of the engine's
 * page in Settings › Engines, the palette's swatches with the engine's colour marked (the Mac's `EngineColorPicker`).
 * Choosing one sends it with `engine.set_color`; the engine tells every client with `engine.changed`, which
 * `EngineNames` keeps in the registry (and the answer itself sets it, in case the event is late).
 */
import type { EngineId } from "@koe/koewire-client";
import { useActionProblemText } from "@koe/sessions";
import { ENGINE_COLORS, type EngineColorName, FormRow, type TextKey, useApp, useCanCall, useEngine } from "@koe/shell";
import type { EngineView } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { type CSSProperties, type ReactNode, useId, useState } from "react";
import { useEngineServices } from "../services";

/** The name of each colour of the palette. */
const ENGINE_COLOR_TEXTS: Readonly<Record<EngineColorName, TextKey>> = {
  blue: "engine_color_blue",
  purple: "engine_color_purple",
  teal: "engine_color_teal",
  orange: "engine_color_orange",
  pink: "engine_color_pink",
  indigo: "engine_color_indigo",
  mint: "engine_color_mint",
  brown: "engine_color_brown",
};

/** Whether the engine's colour can be chosen from here: it is connected and lets this app call it. */
export function mayChooseColor(view: EngineView | undefined, canCall: (engineId: EngineId, method: string) => boolean): boolean {
  return view !== undefined && view.isConnected && canCall(view.engineId, RpcMethods.EngineSetColor.name);
}

/** «Color»: shown only where {@link mayChooseColor}; the engine's refusal shows under the swatches. */
export function EngineColorPicker({ engineId }: { engineId: EngineId }): ReactNode {
  const t = useText();
  const group = useId();
  const app = useApp();
  const services = useEngineServices();
  const view = useEngine(engineId);
  const canCall = useCanCall();
  const problemText = useActionProblemText();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  if (!mayChooseColor(view, canCall)) return null;

  const choose = async (color: EngineColorName): Promise<void> => {
    if (busy || color === view?.color) return;
    setBusy(true);
    setProblem(null);
    const result = await app.dispatcher.request(engineId, RpcMethods.EngineSetColor, { color });
    setBusy(false);
    if (result.kind === "done") {
      const chosen = result.value.engine.engineColor;
      if (chosen !== undefined) services?.registry.setColor(engineId, chosen);
    } else {
      setProblem(problemText(result));
    }
  };

  return (
    <FormRow
      label={t("engine_color")}
      value={
        <span className="koe-engine-colors" role="radiogroup" aria-label={t("engine_color")} data-fact="color">
          {ENGINE_COLORS.map((color) => {
            const name = t(ENGINE_COLOR_TEXTS[color]);
            const chosen = view?.color === color;
            return (
              <input
                key={color}
                type="radio"
                name={group}
                checked={chosen}
                aria-label={name}
                title={name}
                className="koe-engine-color"
                data-color={color}
                aria-disabled={busy}
                style={{ "--koe-engine-tint": `var(--koe-system-${color})` } as CSSProperties}
                onChange={() => void choose(color)}
              />
            );
          })}
          {problem === null ? null : <span className="koe-engine-colors-problem">{problem}</span>}
        </span>
      }
    />
  );
}

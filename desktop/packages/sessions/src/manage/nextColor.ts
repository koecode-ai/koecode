/* The colour a new project starts on: the engine's to say (`project.list`'s `next_color`), never worked out here. */
import { useApp, useCanCall } from "@koe/shell";
import type { EngineId } from "@koe/koewire-client";
import type { EngineView } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { useEffect, useState } from "react";

/**
 * The colour `engine` would give a new project now, asked when the form opens on it and each time it connects.
 * Undefined until it answers, and while the engine says none: none is marked, and it
 * gives its own when the project is made.
 */
export function useNextColor(engine: EngineView | undefined): string | undefined {
  const app = useApp();
  const canCall = useCanCall();
  const [answer, setAnswer] = useState<{ readonly engineId: EngineId; readonly color: string | undefined } | null>(null);
  const engineId = engine?.engineId;
  const asks = engine?.isConnected === true && canCall(engine.engineId, RpcMethods.ProjectList.name);
  useEffect(() => {
    if (engineId === undefined || !asks) return;
    let current = true;
    void app.dispatcher.request(engineId, RpcMethods.ProjectList, {}).then((result) => {
      if (current && result.kind === "done") setAnswer({ engineId, color: result.value.nextColor });
    });
    return () => void (current = false);
  }, [app, engineId, asks]);
  return answer !== null && answer.engineId === engineId ? answer.color : undefined;
}

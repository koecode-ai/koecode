import { Button, Spinner, useApp } from "@koe/shell";
import type { SessionRef, ToolEntry } from "@koe/state";
import { useTexts } from "@koe/texts";
import { type ReactNode, useEffect, useState } from "react";

/**
 * The calls whose input the engine clipped in the chat (`ChatTool.input_truncated`), asked for whole (`chat.item`)
 * while `shown`: the chat then holds them whole and draws again. What it returns goes with what is shown of them: the
 * spinner while they travel, and a failure with its retry; null otherwise. Each revision is asked for once: an input
 * larger than a frame stays clipped.
 */
export function useWholeCalls(session: SessionRef, calls: readonly ToolEntry[], shown: boolean): ReactNode {
  const { t } = useTexts();
  const app = useApp();
  const [asked, setAsked] = useState<ReadonlyMap<string, "loading" | "failed" | "done">>(new Map());
  const clipped = shown ? calls.filter((call) => call.tool.inputTruncated === true) : [];
  const missing = clipped.filter((call) => !asked.has(keyOf(call)));
  const missingKeys = missing.map(keyOf).join(" ");
  useEffect(() => {
    for (const call of missing) {
      const key = keyOf(call);
      setAsked((before) => new Map(before).set(key, "loading"));
      void app.dispatcher.loadWholeItem(session, call.id).then((result) => {
        setAsked((before) => new Map(before).set(key, result.kind === "done" ? "done" : "failed"));
      });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, session, missingKeys]);
  if (clipped.some((call) => asked.get(keyOf(call)) === "failed")) {
    return (
      <div data-note="whole-call-failed">
        <span className="koe-chat-note">{t("chat_history_failed")}</span>
        <Button variant="link" size="sm" className="koe-chat-link" data-action="retry-whole-call" onClick={() => setAsked(new Map())}>
          {t("retry")}
        </Button>
      </div>
    );
  }
  return missing.length > 0 || clipped.some((call) => asked.get(keyOf(call)) === "loading") ? <Spinner label={t("loading")} /> : null;
}

const keyOf = (call: ToolEntry): string => `${call.id}/${call.rev}`;

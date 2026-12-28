import { useText } from "@koe/texts";
import { useApp, useStateValue } from "../hooks";
import { Button } from "../ui/Button";
import { Dialog } from "../ui/Dialog";
import { QUIT_CHOICE_TEXTS } from "../quit";

/**
 * The question of quitting, shown when the engine of this computer can be stopped: «Salir» (the
 * sessions go on) is the default action, Cancel is left of it, and «Salir y detener las sesiones» stands apart at
 * the leading edge. Enter quits, Escape cancels.
 */
export function QuitDialog() {
  const app = useApp();
  const t = useText();
  const prompt = useStateValue(app.quitPrompt);
  if (prompt === null) return null;
  const stopping = prompt === "stopping";
  const choices = typeof prompt === "string" ? (["quit"] as const) : prompt;
  const others = choices.filter((choice) => choice !== "quit");
  return (
    <Dialog
      open
      className="koe-quit"
      role="alertdialog"
      title={prompt === "failed" ? t("quit_stop_failed") : stopping ? t("quit_and_stop_sessions") : t("quit_confirm_title")}
      primary={choices.includes("quit") ? { label: t(QUIT_CHOICE_TEXTS.quit), onAction: () => void app.answerQuit("quit") } : undefined}
      cancel={stopping ? undefined : { onAction: () => void app.answerQuit(null) }}
      footerStart={others.map((choice) => (
        <Button key={choice} data-choice={choice} onClick={() => void app.answerQuit(choice)}>
          {t(QUIT_CHOICE_TEXTS[choice])}
        </Button>
      ))}
    >
      {stopping ? <p role="status">{t("plan_control_busy")}</p> : prompt !== "failed" && (
        <p className="koe-quit-message">{t("quit_engine_message")}</p>
      )}
    </Dialog>
  );
}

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
  const choices = useStateValue(app.quitPrompt);
  if (choices === null) return null;
  const others = choices.filter((choice) => choice !== "quit");
  return (
    <Dialog
      open
      className="koe-quit"
      role="alertdialog"
      title={t("quit_confirm_title")}
      primary={choices.includes("quit") ? { label: t(QUIT_CHOICE_TEXTS.quit), onAction: () => void app.answerQuit("quit") } : undefined}
      cancel={{ onAction: () => void app.answerQuit(null) }}
      footerStart={others.map((choice) => (
        <Button key={choice} data-choice={choice} onClick={() => void app.answerQuit(choice)}>
          {t(QUIT_CHOICE_TEXTS[choice])}
        </Button>
      ))}
    >
      <p className="koe-quit-message">{t("quit_engine_message")}</p>
    </Dialog>
  );
}

/*
 * The notice of engines out of view (the Mac's alert in ContentView): one dialog,
 * over the window, whenever engines are hidden that the app had not told of (`HiddenEnginesNotice`). «OK» dismisses it
 * for good; the engines stay in Settings › Engines, «Needs Pro».
 */
import { Dialog, useStateValue } from "@koe/shell";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { useHiddenEnginesNotice } from "./bound";
import type { HiddenEnginesNotice } from "./HiddenEnginesNotice";

export function HiddenEnginesDialog(): ReactNode {
  const notice = useHiddenEnginesNotice();
  return notice === null ? null : <Notice notice={notice} />;
}

function Notice({ notice }: { notice: HiddenEnginesNotice }): ReactNode {
  const t = useText();
  const shown = useStateValue(notice.notice);
  if (!shown) return null;
  return (
    <Dialog
      open
      role="alertdialog"
      title={t("engines_hidden_title")}
      className="koe-hidden-engines"
      primary={{ label: t("ok"), onAction: () => notice.dismiss() }}
    >
      {t("engines_hidden_message_computer")}
    </Dialog>
  );
}

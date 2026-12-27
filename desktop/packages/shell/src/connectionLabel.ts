import type { Presentation } from "@koe/state";
import { type Translate, connectionTexts, noticeDetail, noticeTitles } from "@koe/texts";

export function connectionLabel(name: string, value: Presentation, t: Translate): string {
  if (value.state === "connected") return t("engine_status_label", name, t("engine_state_connected"));
  const status = value.state === "failed"
    ? connectionTexts(t).failure(t(noticeTitles[value.key]), noticeDetail(t, value.detail))
    : t(noticeTitles[value.state]);
  return t("engine_status_label", name, status);
}

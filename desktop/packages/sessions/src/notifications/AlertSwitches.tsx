import { useState } from "react";
import { FormGroup, FormRow, Switch, slot, useApp, useCanCall, useClientState } from "@koe/shell";
import { useText } from "@koe/texts";
import { type AlertSwitchesNote, alertSwitchesView, changeAlertSwitch } from "./alertSettings";

const NOTES = {
  "no-engine": "notifications_switches_no_engine",
  "not-allowed": "notifications_switches_not_allowed",
} as const satisfies Record<NonNullable<AlertSwitchesNote>, string>;

/** The id of the contribution to `settings.notifications`. */
export const ALERT_SWITCHES_ID = "sessions.alert-switches";

const ROWS = [
  { which: "needsYou", setting: "needs-you", label: "notice_waiting", detail: "notice_waiting_info" },
  { which: "planFinished", setting: "plan-finished", label: "notice_plan", detail: "notice_plan_info" },
  { which: "koeMessage", setting: "koe-message", label: "notice_koe", detail: "notice_koe_info" },
  { which: "turnEnded", setting: "turn-ended", label: "notice_turn", detail: "notice_turn_info" },
] as const;

export function AlertSwitches() {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const canCall = useCanCall();
  const [failed, setFailed] = useState(false);
  const view = alertSwitchesView(state, canCall);
  return (
    <FormGroup title={t("notice_events")} icon="sparkles" data-section="alert-switches" footer={(view.note || failed) && <>
      {view.note && <div data-note={view.note}>{t(NOTES[view.note])}</div>}
      {failed && <div role="alert">{t("notice_failed")}</div>}
    </>}>
      {ROWS.map((row) => {
        const value = view[row.which];
        return (
          <FormRow key={row.which} data-setting={`notifications-${row.setting}`} label={t(row.label)} detail={t(row.detail)}>
            <Switch
              aria-label={t(row.label)}
              checked={value?.on ?? (row.which !== "turnEnded")}
              disabled={!view.canChange || value === undefined}
              onChange={(on) => void changeAlertSwitch(app, row.which, on).then(() => setFailed(false), () => setFailed(true))}
            />
          </FormRow>
        );
      })}
    </FormGroup>
  );
}

export const alertSwitchesSlot = slot("settings.notifications", { id: ALERT_SWITCHES_ID, order: 10, render: () => <AlertSwitches /> });

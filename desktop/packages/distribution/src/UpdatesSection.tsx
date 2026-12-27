import { Button, type FeatureStore, FormGroup, FormRow, Notice, Switch, useStateValue } from "@koe/shell";
import { useText } from "@koe/texts";
import { useEffect, useState } from "react";
import { type UpdateFlow, autoUpdateCheck, setAutoUpdateCheck, updateFlow, updateStateText } from "./updates";

export function useAppVersion(flow: UpdateFlow): string | null {
  const status = useStateValue(flow.status);
  useEffect(() => { void flow.load(); }, [flow]);
  return status?.version ?? null;
}

export function VersionFacts({ version }: { version: string | null }) {
  const t = useText();
  return (
    <FormGroup className="koe-distribution-versions">
      <FormRow label={t("app_version_label")} value={<span data-version="app">{version ?? t("version_unknown")}</span>} />
    </FormGroup>
  );
}

const BUSY = new Set(["unknown", "checking", "downloading", "installing", "restarting"]);

export interface UpdatesSectionProps {
  /** Where «Buscar actualizaciones automáticamente» is kept: the feature's store. */
  readonly store: Pick<FeatureStore, "get" | "set" | "onSave">;
  readonly flow?: UpdateFlow;
}

export function UpdatesSection({ store, flow = updateFlow() }: UpdatesSectionProps) {
  const t = useText();
  const version = useAppVersion(flow);
  const status = useStateValue(flow.status);
  const state = useStateValue(flow.state);
  const [auto, setAuto] = useState(() => autoUpdateCheck(store));
  const [saveFailed, setSaveFailed] = useState(false);
  useEffect(() => store.onSave?.((saved) => {
    if (!saved) setAuto(autoUpdateCheck(store));
    setSaveFailed(!saved);
  }), [store]);
  const text = updateStateText(state, t);
  const offered = status?.enabled === true && state.kind !== "off";
  const failed = state.kind === "error";
  return (
    <div className="koe-distribution-updates koe-distribution-stack" data-update-state={state.kind}>
      <FormGroup
        footer={
          text !== "" && !failed ? (
            <span role="status" data-update-text={state.kind}>
              {text}{state.kind === "off" ? ` ${t("update_manual")}` : ""}
            </span>
          ) : undefined
        }
      >
        <FormRow label={t("about_version")} value={<span data-version="app">{version ?? t("version_unknown")}</span>} />
        <FormRow data-setting="auto-update-check" label={t("auto_update_check")}>
          <Switch
            disabled={!offered}
            checked={offered && auto}
            onChange={(enabled) => {
              setAutoUpdateCheck(store, enabled);
              setAuto(enabled);
            }}
          />
        </FormRow>
        <div className="koe-distribution-actions">
          {state.kind === "available" ? (
            <Button variant="primary" data-action="install-update" onClick={() => void flow.install()}>{t("update_install_button")}</Button>
          ) : (
            <Button data-action="check-updates" disabled={!offered || BUSY.has(state.kind)} onClick={() => void flow.check()}>{t("update_check_button")}</Button>
          )}
        </div>
      </FormGroup>
      {saveFailed && <Notice tone="error">{t("voice_settings_save_failed")}</Notice>}
      {failed && (
        <Notice tone="error" data-update-text={state.kind}>
          {text}
        </Notice>
      )}
    </div>
  );
}

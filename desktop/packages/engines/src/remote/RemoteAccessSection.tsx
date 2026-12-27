import { Button, Dialog, FormGroup, FormRow, Select, Switch, TextField } from "@koe/shell";
import { useEngineText } from "@koe/sessions";
import { connectionSettingsTexts, relayKinds, type TextKey, useText } from "@koe/texts";
import type { RemoteState } from "@koecode/koewire";
import { useEffect, useState } from "react";
import type { Controls } from "../engine/Connections";
import "./remoteAccess.css";

export function remoteStateText(state: RemoteState): TextKey {
  switch (state) {
    case "off":
      return "remote_access_state_off";
    case "starting":
      return "remote_access_state_starting";
    case "running":
      return "remote_access_state_running";
    default:
      return "remote_access_state_failed";
  }
}

export function RemoteAccessSection({ state, request }: Controls) {
  const t = useText();
  const engineText = useEngineText();
  const labels = connectionSettingsTexts(t);
  const remote = state.remote!;
  const relay = remote.relay;
  const enabled = remote.enabled && relay?.kind !== "none";
  const [draft, setDraft] = useState<string | null>(null);
  const [invalid, setInvalid] = useState(false);
  useEffect(() => {
    setDraft(null);
  }, [relay?.kind, relay?.url, state.can.relay]);
  const save = () => {
    const url = draft?.trim() ?? "";
    try {
      const parsed = new URL(url);
      if (!/^https:\/\//i.test(url) || parsed.username || parsed.password || url.length > 2048) return setInvalid(true);
    } catch {
      return setInvalid(true);
    }
    setDraft(null);
    request({ kind: "relay", relay: { kind: "own", url } });
  };
  return (
    <div className="koe-remote-access" data-remote-access-state={remote.state} data-enabled={enabled}>
      <FormGroup>
        <FormRow data-setting="remote-access" label={t("engines_remote_access")} detail={t("engine_card_far_hint")}>
          <Switch checked={enabled} disabled={!state.can.remote || (relay?.kind === "none" && !state.can.relay)} onChange={enabled => request({ kind: "remote", enabled })} />
        </FormRow>
        {enabled && <>
        {remote.state !== "running" && <FormRow label={t("remote_access_state_label")} value={<span data-fact="state">{t(remoteStateText(remote.state))}</span>} />}
        {remote.reason && <div className="koe-remote-access-line" data-fact="reason">{engineText(remote.reason)}</div>}
        {relay && <FormRow label={labels.relay} detail={remote.relayFixed ? labels.fixedRelay : t("engine_card_relay_hint")}>
          <Select aria-label={labels.relay} disabled={!state.can.relay} value={relay.kind}
            options={RELAY_OPTIONS.map(value => ({ value, label: t(value === "koecode" ? "app_name" : relayKinds[value]) }))}
            onChange={kind => {
              if (kind === "own") { setInvalid(false); setDraft(""); }
              else if (relay.kind !== kind) request({ kind: "relay", relay: { kind } });
            }} />
        </FormRow>}
        {relay?.kind === "own" && <FormRow label={labels.relayURL} detail={relay.url}>
          <Button aria-label={t("edit")} disabled={!state.can.relay} onClick={() => { setInvalid(false); setDraft(relay.url ?? ""); }}>{t("edit")}</Button>
        </FormRow>}
        <div className="koe-remote-access-actions">
          <Button data-action="rotate" disabled={!state.can.rotate} onClick={() => request({ kind: "rotate" })}>{t("remote_access_rotate")}…</Button>
        </div>
        </>}
      </FormGroup>
      {draft !== null && state.can.relay && <Dialog open title={labels.relayURL} primary={{ label: t("save"), onAction: save }} cancel={{ onAction: () => setDraft(null) }}>
        <TextField aria-label={labels.relayURL} value={draft} type="url" onChange={value => { setInvalid(false); setDraft(value); }} />
        {invalid && <div role="alert">{labels.errors.url}</div>}
      </Dialog>}
    </div>
  );
}

const RELAY_OPTIONS = ["koecode", "own"] as const;

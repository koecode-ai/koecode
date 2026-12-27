import { Button, Dialog, FormGroup, FormRow, TextField, Switch } from "@koe/shell";
import type { Controls } from "../engine/Connections";
import { listenerStates, useText } from "@koe/texts";
import type { LocalNetworkStatus } from "@koecode/koewire";
import { type ReactNode, useState } from "react";
import "../engine/engineSettings.css";

/** What Windows is about to ask, in the app's words, before the engine listens on the network for the first time. */
export function WindowsFirewallNotice({ onConfirm, onCancel }: { onConfirm(): void; onCancel(): void }): ReactNode {
  const t = useText();
  return (
    <Dialog open title={t("local_network_windows_title")} data-confirm="local-network-windows" primary={{ label: t("local_network_turn_on"), onAction: onConfirm }} cancel={{ onAction: onCancel }}>
      <p>{t("local_network_footer")}</p>
      <p>{t("local_network_windows_message")}</p>
      <p>{t("local_network_windows_cancel")}</p>
    </Dialog>
  );
}

/** The line under the switch when the setting is on and the port does not listen, or null. */
export function localNetworkPortText(status: LocalNetworkStatus): "local_network_port_taken" | "local_network_no_port" | null {
  if (!status.enabled) return null;
  switch (status.tcp.state) {
    case "awaiting_port":
      return "local_network_port_taken";
    case "none":
      return "local_network_no_port";
    default:
      return null;
  }
}

export function LocalNetworkPart({ state, request }: Controls) {
  const t = useText();
  const status = state.direct!;
  const port = localNetworkPortText(status);
  return (
    <div className="koe-engine-settings-part" data-group="local-network" data-enabled={status.enabled} data-tcp={status.tcp.state}>
      <FormGroup>
        <FormRow data-setting="local-network" label={t("engine_card_near")} detail={t("engine_card_near_hint")}>
          <Switch checked={status.enabled} disabled={!state.can.direct} onChange={enabled => request({ kind: "direct", enabled })} />
        </FormRow>
        {status.enabled && <>
          {port && <FormRow label={t("status")} value={t(listenerStates[status.tcp.state as keyof typeof listenerStates] ?? "local_network_unknown")} />}
          {port === "local_network_port_taken" && <div className="koe-engine-settings-line">{t(port, status.tcp.address ?? "")}</div>}
          <FormRow label={t("pairing_details_addresses")} detail={t("engine_card_addresses")} value={
            <div>{status.addresses?.map(({ host, port }, i) => <div key={i}><code>{host.includes(":") ? `[${host}]:${port}` : `${host}:${port}`}</code></div>)}</div>
          } />
          <AdditionalAddress key={status.additionalAddress} state={state} request={request} />
        </>}
      </FormGroup>
    </div>
  );
}

function AdditionalAddress({ state, request }: Controls) {
  const t = useText();
  const saved = state.direct?.additionalAddress ?? "";
  const [draft, setDraft] = useState(saved);
  const [editing, setEditing] = useState(false);
  if (!editing) return (
    <FormRow label={t("engine_card_extra")} detail={saved || t("engine_card_extra_hint")} value={
      <Button data-action="edit-address" disabled={!state.can.address} onClick={() => setEditing(true)}>
        {t(saved ? "engine_card_window_change" : "engine_card_window_add")}
      </Button>
    } />
  );
  return (
    <div className="koe-engine-address-editor">
      <label>{t("engine_card_extra")}
        <TextField autoFocus disabled={!state.can.address} value={draft} onChange={setDraft} />
      </label>
      <small>{t("engine_card_extra_hint")}</small>
      {draft !== saved && saved && <small>{saved}</small>}
      <div className="koe-engine-actions">
        <Button onClick={() => { setDraft(saved); setEditing(false); }}>{t("cancel")}</Button>
        <Button variant="primary" data-action="save-address" disabled={!state.can.address || draft.trim() === saved}
          onClick={() => request({ kind: "address", additionalAddress: draft.trim() })}>{t("save")}</Button>
      </div>
    </div>
  );
}

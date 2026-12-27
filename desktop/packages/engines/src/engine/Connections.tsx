import type { TransportKind as Route } from "@koe/koewire-client";
import { Button, Dialog, FormFooter, FormSection, Notice, Spinner, useApp, useStateValue } from "@koe/shell";
import type { ConnectionEdit, ConnectionSettings, ConnectionSettingsState, SettingsFailure } from "@koe/state";
import { connectionSettingsTexts, useText, type Translate } from "@koe/texts";
import { useEffect, useState } from "react";
import { LocalNetworkPart, WindowsFirewallNotice } from "../localNetwork/LocalNetwork";
import { RemoteAccessSection } from "../remote/RemoteAccessSection";

export interface Controls {
  state: ConnectionSettingsState;
  request(edit: ConnectionEdit): void;
}

// Only the intended configuration matters here. Waiting for a device is not a disabled tunnel.
function localOnly({ direct, remote }: ConnectionSettingsState, edit?: ConnectionEdit) {
  const local = edit?.kind === "direct" ? edit.enabled : direct?.enabled;
  const tunnel = edit?.kind === "remote" ? edit.enabled : remote?.enabled;
  const relay = edit?.kind === "relay" ? edit.relay : remote?.relay;
  return !local && (!tunnel || relay?.kind === "none");
}

function failureMessage(t: Translate, edit: ConnectionEdit, failure: SettingsFailure) {
  const { errors } = connectionSettingsTexts(t);
  if (failure.kind !== "rejected") return errors.lost;
  switch (edit.kind) {
    case "address": return failure.code === "invalid_params" ? errors.address : t("local_network_set_failed");
    case "direct": return t("local_network_set_failed");
    case "remote": return t("remote_access_set_failed");
    case "relay": return failure.code === "invalid_params" && edit.relay.kind === "own" ? errors.url : errors.relay;
    case "rotate": return t("remote_access_rotate_failed");
  }
}


export function cutsRoute(route: Route, edit: ConnectionEdit) {
  return (edit.kind === "direct" && !edit.enabled && route === "tcp")
    || (edit.kind === "remote" && !edit.enabled && route === "forward");
}

export function Connections({ settings, route = "unix", os }: { settings: ConnectionSettings; route?: Route; os?: string }) {
  const t = useText();
  const labels = connectionSettingsTexts(t);
  const platform = useApp().windowChrome.os;
  const windows = route === "unix" ? platform === "windows" : os === "windows";
  const state = useStateValue(settings.state);
  const { online, direct, remote, directRead, remoteRead, pending, can } = state;
  const [confirmation, confirm] = useState<ConnectionEdit | null>(null);
  const [result, setResult] = useState<{ edit: ConnectionEdit; failure: SettingsFailure | null } | null>(null);
  const apply = async (edit: ConnectionEdit) => {
    confirm(null);
    setResult(null);
    const failure = await settings.edit(edit);
    setResult({ edit, failure });
  };
  const request = (edit: ConnectionEdit) => {
    const closes = (edit.kind === "direct" || edit.kind === "remote") && !edit.enabled;
    if (edit.kind === "rotate" || edit.kind === "relay" || cutsRoute(route, edit) || (windows && edit.kind === "direct" && edit.enabled)
      || (closes && localOnly(settings.state.value, edit))) confirm(edit);
    else void apply(edit);
  };
  const ready = directRead === "ready" && remoteRead === "ready";
  // A stale value on the other path must never bypass the local-only confirmation.
  const controls = ready ? state : { ...state, can: { ...can, direct: false, remote: false, relay: false } };
  useEffect(() => {
    if (!online || !ready) confirm(null);
  }, [online, ready]);
  const failed = directRead === "failed" || remoteRead === "failed";
  const rotate = confirmation?.kind === "rotate";
  const relay = confirmation?.kind === "relay";
  const last = confirmation && localOnly(state, confirmation);
  const near = confirmation?.kind === "direct";
  const title = rotate ? t("remote_access_rotate_confirm_title") : relay ? t("engine_card_ask")
    : last ? t("engine_card_last") : t(near ? "engine_card_cut_near" : "engine_card_cut_far");
  const message = rotate ? t("remote_access_rotate_confirm_message") : relay ? t("engine_card_handover")
    : last ? t(route === "unix" ? "engine_card_local" : "engine_card_away")
    : t(near ? "engine_card_lose_near" : "engine_card_lose_far");
  return (
    <FormSection title={t("engine_card_accept")} icon="wifi" data-part="connections">
      {online && failed && <Notice tone="warning" actions={<Button disabled={!!pending} onClick={() => settings.reload()}>{t("retry")}</Button>}>{labels.errors.read}</Notice>}
      {online && (directRead === "loading" || remoteRead === "loading") && <Spinner />}
      {direct && <LocalNetworkPart state={controls} request={request} />}
      {remote && <RemoteAccessSection state={controls} request={request} />}
      {route !== "unix" && <FormFooter>{t("engine_card_scope")}</FormFooter>}
      {result?.failure && <Notice tone="error" role="alert" data-failure="set" actions={
        <Button size="sm" data-action="dismiss-failure" onClick={() => setResult(null)}>{t("close")}</Button>
      }>{failureMessage(t, result.edit, result.failure)}</Notice>}
      {result?.edit.kind === "rotate" && !result.failure && <div role="status">{t("remote_access_rotated")}</div>}
      {confirmation && controls.can[confirmation.kind] && (
        confirmation.kind === "direct" && confirmation.enabled
          ? <WindowsFirewallNotice onConfirm={() => void apply(confirmation)} onCancel={() => confirm(null)} />
          : <Dialog open title={title}
              data-confirm={rotate ? "rotate" : relay ? "relay" : last ? "local-only" : "cut"}
              primary={{ label: rotate ? t("remote_access_rotate_confirm") : t(relay ? "engine_card_change" : "engine_card_disable"), onAction: () => void apply(confirmation) }}
              cancel={{ onAction: () => confirm(null) }}>
              {message}
            </Dialog>
      )}
    </FormSection>
  );
}

/*
 * Settings › Engines › «Dispositivos vinculados»: the devices the own engine trusts (`device.list`), which of them is
 * connected and when each was last seen, unpairing one or all (`device.revoke`), and the entry to
 * «Vincular dispositivo». The sidebar's foot has the devices indicator, as on the Mac: with no device it opens
 * «Vincular dispositivo», with some it takes to Devices.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type App, Button, Dialog, FormGroup, Icon, Notice, Spinner, StatusDot, useApp, useAppContext, useStateValue } from "@koe/shell";
import { type Translate, useText } from "@koe/texts";
import { type PairedDevice } from "@koecode/koewire";
import { type ReactNode, useCallback, useEffect, useId, useState } from "react";
import { LinkDeviceSheetHost, linkDeviceFor, openLinkDevice } from "./LinkDeviceSheet";
import {
  type DeviceConnectionState,
  type DevicesView,
  PairedDevicesModel,
  type PairedDevicesOptions,
  clientKindText,
  connectionState,
  deviceRouteText,
  indicatorOpensPairing,
  revokeFailureText,
} from "./PairedDevices";
import { ownEngineCalls } from "./PairingWindow";
import "./devices.css";

const models = new WeakMap<App, PairedDevicesModel>();

/** The px size of a device row's `iphone` symbol (the Mac's body-size `Image(systemName:)`). */
const DEVICE_ICON_SIZE = 14;
/** The px size of the sidebar indicator's `iphone` and `plus.circle` symbols (`DeviceConnectionIndicator.swift`). */
const INDICATOR_ICON_SIZE = 14;

/**
 * The app's one model of paired devices, on its own engine through its dispatcher. Built on first use; `options` only
 * count on that first call (a test sets its poll before mounting anything). A device linked from «Vincular
 * dispositivo» is asked for at once, without waiting for the poll.
 */
export function pairedDevicesFor(app: App, options: PairedDevicesOptions = {}): PairedDevicesModel {
  let model = models.get(app);
  if (model === undefined) {
    const created = new PairedDevicesModel(ownEngineCalls(app.dispatcher), { logger: app.log, ...options });
    linkDeviceFor(app).model.phase.subscribe((phase) => {
      if (phase.kind === "paired") void created.refresh();
    });
    models.set(app, created);
    model = created;
  }
  return model;
}

/** The model while the calling view is shown: it polls `device.list` while any view holds it. */
export function useHeldDevices(): { model: PairedDevicesModel; view: DevicesView } {
  const model = pairedDevicesFor(useApp());
  const view = useStateValue(model.view);
  useEffect(() => model.hold(), [model]);
  return { model, view };
}

/** What is about to be unpaired, waiting for the user's confirmation. */
type Unpairing = { readonly kind: "one"; readonly device: PairedDevice } | { readonly kind: "all"; readonly count: number };

export function DevicesSection(): ReactNode {
  const t = useText();
  const { model, view } = useHeldDevices();
  const [unpairing, setUnpairing] = useState<Unpairing | null>(null);
  const loaded = view.load === "loaded";

  const confirm = (): void => {
    const asked = unpairing;
    setUnpairing(null);
    if (asked === null) return;
    void (asked.kind === "one" ? model.revoke(asked.device.deviceId) : model.revokeAll());
  };

  return (
    <div className="koe-devices">
      {view.failure === null ? null : (
        <Notice
          tone="error"
          title={t("engine_device_revoke_failed_title")}
          actions={
            <Button size="sm" data-action="dismiss-failure" onClick={() => model.dismissFailure()}>
              {t("close")}
            </Button>
          }
        >
          {t(revokeFailureText(view.failure))}
        </Notice>
      )}
      {/* «Control remoto iOS»: the devices, then «Vincular dispositivo» and «Desvincular todos» as its last row. */}
      <FormGroup title={t("devices_section")} icon="iphone" data-devices="list">
        <DeviceList view={view} onUnpair={(device) => setUnpairing({ kind: "one", device })} />
        <div className="koe-devices-actions">
          <Button icon="link.badge.plus" data-action="link-device" onClick={() => openLinkDevice()}>
            {t("pair_device")}
          </Button>
          {loaded && view.devices.length > 0 ? (
            <Button icon="link.badge.minus" data-action="unpair-all" disabled={view.revoking} onClick={() => setUnpairing({ kind: "all", count: view.devices.length })}>
              {t("unpair_all")}…
            </Button>
          ) : null}
        </div>
      </FormGroup>
      {unpairing === null ? null : <UnpairDialog unpairing={unpairing} onCancel={() => setUnpairing(null)} onConfirm={confirm} />}
      <LinkDeviceSheetHost />
    </div>
  );
}

/**
 * Format the last connection in the current locale. */
function useDate(): (ms: number) => string {
  const { language } = useAppContext();
  return useCallback((ms: number) => new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(ms), [language]);
}

/** A line of the group in place of the list: loading, no engine, nothing paired… */
function Message({ load, busy, children }: { load?: string; busy?: boolean; children: ReactNode }): ReactNode {
  return (
    <div className="koe-devices-message" data-load={load} role={busy ? "status" : undefined} aria-busy={busy ? true : undefined}>
      {children}
    </div>
  );
}

/**
 * The paired devices, a row each (apple/macOS/Views/Settings/DevicesSettingsView.swift): a dot (green while
 * connected), the `iphone` symbol, the name with its state, its kind and last connection in caption secondary text, the
 * way a connected one reaches the engine folded under «Detalles», and «Desvincular».
 */
function DeviceList({ view, onUnpair }: { view: DevicesView; onUnpair(device: PairedDevice): void }): ReactNode {
  const t = useText();
  const date = useDate();
  switch (view.load) {
    case "loading":
      return (
        <Message busy>
          {t("devices_loading")}
        </Message>
      );
    case "no_engine":
      return <Message load="no_engine">{t("devices_no_engine")}</Message>;
    case "failed":
      return <Message load="failed">{t("devices_list_failed")}</Message>;
    case "loaded":
      break;
  }
  if (view.devices.length === 0) return <Message load="empty">{t("devices_none_paired")}</Message>;
  return (
    <>
      {view.devices.map((device) => {
        const kind = clientKindText(device.client);
        return (
          <div key={device.deviceId} className="koe-device-row" role="group" aria-label={device.name} data-device-id={device.deviceId} data-connected={device.connected}>
            <StatusDot state={device.connected ? "running" : "stopped"} />
            <Icon name="iphone" size={DEVICE_ICON_SIZE} className="koe-device-icon" />
            <div className="koe-device-main">
              <span className="koe-device-title">
                <span className="koe-device-name">{device.name}</span>
              </span>
              <span className="koe-device-detail">
                <span className="koe-device-state" data-state={device.connected ? "connected" : "disconnected"}>
                  {device.connected ? t("connected") : device.lastSeenAt ? date(device.lastSeenAt) : t("engine_offline")}
                </span>
                {kind === null ? null : <span className="koe-device-kind">{t(kind)}</span>}
              </span>
              <DeviceRouteDetails device={device} />
            </div>
            <Button size="sm" data-action="unpair" disabled={view.revoking} onClick={() => onUnpair(device)}>
              {t("unpair")}…
            </Button>
          </div>
        );
      })}
    </>
  );
}

/**
 * A connected device's «Detalles», folded: the way it reaches the engine («Red local», «Acceso remoto, directo» or
 * «Acceso remoto, por relé»). Nothing for a device that is not connected or whose way the engine does not say.
 */
function DeviceRouteDetails({ device }: { device: PairedDevice }): ReactNode {
  const t = useText();
  const [open, setOpen] = useState(false);
  const contentId = useId();
  const route = deviceRouteText(device);
  if (route === null) return null;
  return (
    <div className="koe-device-route">
      <Button
        variant="plain"
        size="sm"
        className="koe-device-route-button"
        data-action="details"
        icon={open ? "chevron.down" : "chevron.right"}
        aria-expanded={open}
        aria-controls={contentId}
        onClick={() => setOpen(!open)}
      >
        {t("remote_access_details")}
      </Button>
      <div id={contentId} className="koe-device-route-content" hidden={!open}>
        <span data-fact="route" data-route={device.route}>
          {t(route)}
        </span>
      </div>
    </div>
  );
}

function UnpairDialog({ unpairing, onCancel, onConfirm }: { unpairing: Unpairing; onCancel(): void; onConfirm(): void }): ReactNode {
  const t = useText();
  const title = unpairing.kind === "one" ? t("unpair_device") : t("unpair_all");
  const message = unpairing.kind === "one" ? t("devices_unpair_message", unpairing.device.name) : t("devices_unpair_all_message", unpairing.count);
  return (
    <Dialog
      open
      title={title}
      data-unpair={unpairing.kind}
      primary={{ label: unpairing.kind === "one" ? t("unpair") : t("unpair_all"), destructive: true, onAction: onConfirm }}
      cancel={{ onAction: onCancel }}
    >
      {message}
    </Dialog>
  );
}

/** The text of the indicator in a state. */
export function indicatorText(state: DeviceConnectionState, t: Translate): string {
  switch (state.kind) {
    case "not_paired":
      return t("pair_device");
    case "disconnected":
      return t("no_device_connected");
    case "connecting":
      return t("connecting");
    case "connected":
      return state.name;
    case "connected_multiple":
      return t("devices_connected", state.count);
  }
}

/**
 * The sidebar's devices indicator: the Mac's `DeviceConnectionIndicator`. With no device paired it opens «Vincular
 * dispositivo»; otherwise it takes to Settings › Engines.
 */
export function DeviceIndicator(): ReactNode {
  const app = useApp();
  const { view } = useHeldDevices();
  const onClick = (): void => {
    if (indicatorOpensPairing(view)) openLinkDevice();
    else app.navigation.openEnginePage(OWN_ENGINE_ID);
  };
  return (
    <>
      <DeviceIndicatorRow state={connectionState(view)} onClick={onClick} />
      <LinkDeviceSheetHost />
    </>
  );
}

/**
 * The indicator's row in a state, the Mac's `DeviceConnectionIndicator` (apple/Shared/Views/DeviceConnectionIndicator.swift
 * 35-115): the phone, the text and the trailing mark in the state's colour, on its background. Not paired: blue
 * «Vincular dispositivo» with ⊕ on blue at 5 %; none connected: grey «Sin conexión» with a dim dot and no background;
 * connecting: orange with a spinner on orange at 10 %; connected: the device's name or the count in green with a
 * green dot on green at 10 %.
 */
export function DeviceIndicatorRow({ state, onClick }: { state: DeviceConnectionState; onClick(): void }): ReactNode {
  const t = useText();
  const text = indicatorText(state, t);
  let trailing: ReactNode;
  switch (state.kind) {
    case "not_paired":
      trailing = <Icon name="plus.circle" size={INDICATOR_ICON_SIZE} className="koe-device-indicator-plus" />;
      break;
    case "connecting":
      trailing = <Spinner className="koe-device-indicator-spinner" />;
      break;
    default:
      trailing = <span className="koe-device-indicator-dot" aria-hidden="true" />;
  }
  return (
    <button type="button" className="koe-device-indicator" data-state={state.kind} title={text} aria-label={t("devices_indicator_label", text)} onClick={onClick}>
      <Icon name="iphone" size={INDICATOR_ICON_SIZE} />
      <span className="koe-device-indicator-text">{text}</span>
      {trailing}
    </button>
  );
}

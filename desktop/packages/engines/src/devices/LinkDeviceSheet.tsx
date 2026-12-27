/** All sheets share the engine’s window. Only the engine can issue a direct PIN. */
import { type CallError, type ReadonlyState, StateValue } from "@koe/koewire-client";
import { copyText } from "@koe/platform";
import { type App, Button, Dialog, FormGroup, FormRow, Icon, Notice, Spinner, useApp, useStateValue } from "@koe/shell";
import { type TextKey, useText } from "@koe/texts";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { encode } from "uqr";
import { type OpenPairingWindow, PairingWindowModel, type PairingWindowOptions, ownEngineCalls } from "./PairingWindow";
import "./devices.css";

/** How long «Copiar el enlace» says the code was copied. */
const COPIED_MS = 2_000;

/** The app's one pairing window and where «Copiar el enlace» puts the link. */
export interface LinkDevice {
  readonly model: PairingWindowModel;
  copy(text: string): Promise<void>;
}

export interface LinkDeviceOptions extends PairingWindowOptions {
  /** Where «Copiar el enlace» puts the link: the system's clipboard unless said (the tests' double). */
  readonly copy?: (text: string) => Promise<void>;
}

const linkDevices = new WeakMap<App, LinkDevice>();

/**
 * The app's one pairing window, on its own engine through its dispatcher. Built on first use; `options` only count on
 * that first call (a test sets its clock and its poll before mounting anything).
 */
export function linkDeviceFor(app: App, options: LinkDeviceOptions = {}): LinkDevice {
  let linkDevice = linkDevices.get(app);
  if (linkDevice === undefined) {
    const model = new PairingWindowModel(ownEngineCalls(app.dispatcher, app.context.onEvent), { logger: app.log, ...options });
    linkDevice = { model, copy: options.copy ?? ((text) => copyText(text)) };
    linkDevices.set(app, linkDevice);
  }
  return linkDevice;
}

const open = new StateValue(false);

/** Whether the «Vincular dispositivo» sheet is open. */
export const linkDeviceOpen: ReadonlyState<boolean> = open;

/** Opens «Vincular dispositivo» (from Settings, the sidebar indicator, the welcome). */
export function openLinkDevice(): void {
  open.set(true);
}

export function closeLinkDevice(): void {
  open.set(false);
}

/** The hosts mounted now, oldest first: only the first one paints the sheet. */
const hosts = new StateValue<readonly symbol[]>([]);

/**
 * Paints the sheet while it is open. One is mounted wherever an entry is in sight; where two are (two sections of
 * the same Settings category), only the first mounted paints it.
 */
export function LinkDeviceSheetHost(): ReactNode {
  const isOpen = useStateValue(open);
  const mounted = useStateValue(hosts);
  const [token] = useState(() => Symbol("link-device-host"));
  useEffect(() => {
    hosts.set([...hosts.value, token]);
    return () => hosts.set(hosts.value.filter((host) => host !== token));
  }, [token]);
  return isOpen && mounted[0] === token ? <LinkDeviceSheet onClose={closeLinkDevice} /> : null;
}

/** Holds the shared window until dismiss. Enter never replaces a code. */
export function LinkDeviceSheet({ onClose }: { onClose(): void }): ReactNode {
  const t = useText();
  const linkDevice = linkDeviceFor(useApp());
  const { model } = linkDevice;
  const phase = useStateValue(model.phase);
  const off = phase.kind === "failed" && phase.error.code === "unavailable";
  useEffect(() => model.hold(), [model]);

  const renew =
    model.canRenew ? (
      <Button variant="link" data-action="renew" onClick={() => model.renew()}>
        {phase.kind === "failed" ? t("retry") : t("pairing_new_code")}
      </Button>
    ) : undefined;
  return (
    <Dialog
      open
      title={t(off ? "engine_card_window_off" : "engine_card_window_title")}
      className="koe-link-device"
      data-phase={phase.kind}
      titleHidden={phase.kind === "paired"}
      primary={phase.kind === "paired" ? { label: t("done"), onAction: onClose } : undefined}
      cancel={{ buttonless: phase.kind === "paired", onAction: onClose }}
      footerStart={phase.kind === "open" ? undefined : renew}
    >
      <div className="koe-link-device-body">
        {(() => {
          switch (phase.kind) {
            case "idle":
            case "opening":
              return <Status text={t("link_device_opening")} busy />;
            case "no_engine":
              return <Status text={t("link_device_no_engine")} />;
            case "open":
              return <OpenWindow window={phase.window} linkDevice={linkDevice} renew={renew} />;
            case "expired":
              return (
                <div className="koe-link-device-status" role="status">
                  <p>{t("pairing_code_expired")}</p>
                  <p className="koe-link-device-hint">{t("link_device_expired_hint")}</p>
                </div>
              );
            case "failed":
              return off ? <Status text={t("engine_card_window_off_help")} /> : <Failed error={phase.error} />;
            case "paired":
              return (
                <div className="koe-link-device-status" role="status" data-paired>
                  <p className="koe-link-device-paired">
                    <Icon name="checkmark.circle.fill" size={64} />
                    <span>{t("link_device_paired", phase.deviceName)}</span>
                  </p>
                  <p className="koe-link-device-hint">{t("link_device_paired_message")}</p>
                </div>
              );
          }
        })()}
      </div>
    </Dialog>
  );
}

function Status({ text, busy = false }: { text: string; busy?: boolean }): ReactNode {
  return (
    <p className="koe-link-device-status koe-link-device-line" role="status" aria-busy={busy}>
      {busy ? <Spinner /> : null}
      <span>{text}</span>
    </p>
  );
}

function Failed({ error }: { error: CallError }): ReactNode {
  const t = useText();
  return (
    <Notice tone="warning" role="alert" className="koe-link-device-failure" title={t("engine_pairing_failed_title")}>
      {t(failureText(error))}
    </Notice>
  );
}

/** The localized reason of a window that did not open. */
export function failureText(error: CallError): TextKey {
  if (error.kind === "timeout") return "link_device_error_timeout";
  if (error.kind === "remote" && error.code === "rate_limited") return "pairing_error_rate_limited";
  return "link_device_error_generic";
}

function OpenWindow({ window, linkDevice, renew }: { window: OpenPairingWindow; linkDevice: LinkDevice; renew: ReactNode }): ReactNode {
  const t = useText();
  return (
    <>
      <p className="koe-link-device-caption">{t("engine_card_window_qr")}</p>
      {window.relayState === "starting" ? (
        <div className="koe-link-device-qr"><Status text={t("link_device_relay_starting")} busy /></div>
      ) : <PairingQr text={window.link} label={t("engine_card_window_qr")} />}
      <div className="koe-link-device-meta">
        <Countdown model={linkDevice.model} expiresAt={window.expiresAt} />
        {renew}
      </div>
      {window.relayState === "failed" && <Notice tone="warning" title={t("link_device_relay_failed")} />}
      {window.relayState === "off" && <Notice tone="info" title={t("engine_card_window_local")}>{t("engine_card_window_local_help")}</Notice>}
      <FormGroup title={t("engine_card_window_another")}>
        {window.relayState !== "starting" && <FormRow label={t("engine_card_window_copy")} detail={t("engine_card_window_copy_hint")}
          value={<CopyCode key={window.link} link={window.link} copy={(text) => linkDevice.copy(text)} />} />}
        {window.pin && <FormRow label={t("pairing_use_pin")} detail={t("engine_card_window_pin_help")}
          value={<PinDigits pin={window.pin} />} />}
      </FormGroup>
    </>
  );
}

/** The QR of `text`, one square per dark module, sharp at any size, black on white in both themes. */
export function PairingQr({ text, label }: { text: string; label: string }): ReactNode {
  const qr = useMemo(() => encode(text, { ecc: "M", border: 2 }), [text]);
  const path = useMemo(() => {
    let d = "";
    qr.data.forEach((row, y) =>
      row.forEach((dark, x) => {
        if (dark) d += `M${x} ${y}h1v1h-1z`;
      }),
    );
    return d;
  }, [qr]);
  return (
    <div className="koe-link-device-qr">
      <svg role="img" aria-label={label} viewBox={`0 0 ${qr.size} ${qr.size}`} shapeRendering="crispEdges" data-size={qr.size}>
        <path d={path} fill="currentColor" />
      </svg>
    </div>
  );
}

/**
 * «Copiar el enlace»: puts the window's link on the clipboard (the QR encodes the same link) and
 * says so for a moment.
 */
function CopyCode({ link, copy }: { link: string; copy(text: string): Promise<void> }): ReactNode {
  const t = useText();
  // The link shown as copied: «Nuevo código» gives another one, which is not.
  const [failed, setFailed] = useState(false);
  const [copied, setCopied] = useState<string | null>(null);
  useEffect(() => {
    if (copied === null) return;
    const timer = setTimeout(() => setCopied(null), COPIED_MS);
    return () => clearTimeout(timer);
  }, [copied]);
  const onCopy = (): void => {
    setFailed(false);
    copy(link).then(
      () => setCopied(link),
      () => { setCopied(null); setFailed(true); },
    );
  };
  const done = copied === link;
  return (
    <>
      <Button data-action="copy-code" onClick={onCopy} {...(done ? { icon: "checkmark" as const } : {})}>
        {done ? t("pairing_link_copied") : t("edit_copy")}
      </Button>
      {failed && <span role="alert">{t("engine_card_window_copy_fail")}</span>}
    </>
  );
}

function PinDigits({ pin }: { pin: string }): ReactNode {
  const t = useText();
  return (
    <div className="koe-link-device-pin" role="group" aria-label={t("link_device_pin_label", pin)} data-pin={pin}>
      {[...pin].map((digit, i) => (
        <span key={i} aria-hidden="true">
          {digit}
        </span>
      ))}
    </div>
  );
}

/** `m:ss`, rounded up. */
export function countdownText(ms: number): string {
  const total = Math.ceil(Math.max(0, ms) / 1_000);
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, "0")}`;
}

function Countdown({ model, expiresAt }: { model: PairingWindowModel; expiresAt: number }): ReactNode {
  const t = useText();
  const [, setNow] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => setNow((n) => n + 1), 1_000);
    return () => clearInterval(timer);
  }, [expiresAt]);
  return (
    <p className="koe-link-device-countdown" data-expires-at={expiresAt}>
      {t("pairing_code_expires_in", countdownText(model.remainingMs() ?? 0))}
    </p>
  );
}

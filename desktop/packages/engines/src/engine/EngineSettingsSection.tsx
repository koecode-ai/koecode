import { type EngineId } from "@koe/koewire-client";
import { Button, Dialog, FormGroup, FormRow, Notice, StatusDot, useApp, useAppContext, useCanCall, useEngine } from "@koe/shell";
import type { EngineView } from "@koe/state";
import { type TextKey, type Translate, useText } from "@koe/texts";
import {
  type AlertStatusResult,
  type AlertTestResult,
  type EngineInfoResult,
  type EngineUpdateApplyResult,
  type EngineUpdateStatusResult,
  type RpcMethod,
  RpcMethods,
} from "@koecode/koewire";
import { type ReactNode, useCallback, useEffect, useState } from "react";
import { shortFingerprint } from "../engines/EngineList";
import { EngineColorPicker } from "../engines/EngineColorPicker";
import {
  type CallFailure,
  type KeyText,
  type Load,
  callFailureText,
  osText,
  pushResultText,
  restartOutcomeText,
  rollbackReasonText,
  updateDisabledText,
  updateErrorText,
  updateOutcomeText,
} from "./EngineSettings";
import "./engineSettings.css";

const NO_PARAMS = Object.freeze({});

/**
 * One call to the engine while `enabled` (it is connected and the app may call it): asked again when the engine
 * connects again and on `reload()`. A reload keeps the last answer in sight until the new one arrives; an answer
 * that arrives after the view moved on is dropped.
 */
function useEngineRequest<R>(engineId: EngineId, method: RpcMethod<object, R>, enabled: boolean): { load: Load<R> | null; reload(): void } {
  const app = useApp();
  const [load, setLoad] = useState<Load<R> | null>(null);
  const [nonce, setNonce] = useState(0);
  useEffect(() => {
    if (!enabled) {
      setLoad(null);
      return;
    }
    let live = true;
    setLoad((seen) => (seen?.kind === "loaded" ? seen : { kind: "loading" }));
    void app.dispatcher.request(engineId, method, NO_PARAMS).then((result) => {
      if (live) setLoad(result.kind === "done" ? { kind: "loaded", value: result.value } : { kind: "failed", failure: result });
    });
    return () => {
      live = false;
    };
  }, [app, engineId, method, enabled, nonce]);
  const reload = useCallback(() => setNonce((n) => n + 1), []);
  return { load, reload };
}

export function useDate(): (ms: number) => string {
  const { language } = useAppContext();
  return useCallback((ms: number) => new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(ms), [language]);
}

/** A text key with its arguments, as the helpers of `EngineSettings` give them. */
function say(t: Translate, text: KeyText): string {
  return t(text.key, ...text.args);
}

/** «Información»: the engine's facts, asked of it (`engine.info`) while it is connected. */
interface CardProps {
  engineId: EngineId;
  name: ReactNode;
  pin?: string;
  children: ReactNode;
}

export function EngineInfo(props: CardProps): ReactNode {
  const { engineId } = props;
  const view = useEngine(engineId);
  const canCall = useCanCall();
  const connected = view?.isConnected === true;
  const info = useEngineRequest<EngineInfoResult>(engineId, RpcMethods.EngineInfo, connected && canCall(engineId, RpcMethods.EngineInfo.name));
  return <EngineFacts {...props} view={view} info={info.load} />;
}

/** Device notification test, where the app may call `alert.status` (the own engine). */
export function EngineAlertsPart({ engineId }: { engineId: EngineId }): ReactNode {
  const canCall = useCanCall();
  const connected = useEngine(engineId)?.isConnected === true;
  return connected && canCall(engineId, RpcMethods.AlertStatus.name) && canCall(engineId, RpcMethods.AlertTest.name)
    ? <PushAlertsPart engineId={engineId} /> : null;
}

/** A fact of a group: a label/value row whose value carries its `data-fact` hook (and any other attribute). */
function Fact({ label, fact, children, ...data }: { label: string; fact: string; children: ReactNode; [hook: `data-${string}`]: string | boolean | undefined }): ReactNode {
  return (
    <FormRow
      label={label}
      value={
        <span data-fact={fact} {...data}>
          {children}
        </span>
      }
    />
  );
}

/** A line of a group that is not a label/value row (a message, the buttons), padded as a row. */
function Line({ children, className, ...rest }: { children: ReactNode; className?: string; [attribute: `${"data" | "aria"}-${string}`]: string | boolean | undefined; role?: string }): ReactNode {
  return (
    <div {...rest} className={className === undefined ? "koe-engine-settings-line" : `koe-engine-settings-line ${className}`}>
      {children}
    </div>
  );
}

// ------------------------------------------------------------------------------------------------------ facts

/** The engine's facts as label/value rows (the Mac's `LabeledContent`s), with its state's detail under them. */
function EngineFacts({ view, engineId, info, name, pin, children }: CardProps & { view: EngineView | undefined; info: Load<EngineInfoResult> | null }): ReactNode {
  const t = useText();
  const host = view?.host;
  const engine = info?.kind === "loaded" ? info.value.engine : host?.kind === "connected" ? host.info.engine : undefined;
  const path = view?.snapshot.history?.path;
  const remote = pin !== undefined;
  const fingerprint = pin ?? (info?.kind === "loaded" ? info.value.fingerprint : undefined);
  const via = path?.transport === "forward" ? path.peer === "relay" ? "engine_card_relay"
    : path.peer === "direct" ? "engine_card_direct" : "engines_remote_access" : "engine_card_direct";
  const os = engine === undefined ? null : osText(engine.os);
  const notes = [host?.kind === "connected" ? null : t("engine_settings_offline")].filter((note) => note !== null);
  return (
    <FormGroup
      title={t("engine")}
      icon="cpu"
      data-group="facts"
      footer={
        notes.length === 0
          ? null
          : notes.map((note) => (
              <div key={note}>
                {note}
              </div>
            ))
      }
    >
      <Fact label={t("engine_settings_name")} fact="name">
        {name}
      </Fact>
      <EngineColorPicker engineId={engineId} />
      {engine === undefined ? null : (
        <>
          <FormRow label={t(remote ? "engine_page_connection" : "status")} value={
            <span className="koe-engine-state" data-state="connected"><StatusDot tint="green" />
              {t(remote ? via : "remote_access_state_running")}
            </span>
          } />
          <EngineVersion engineId={engineId} remote={remote} version={engine.engineVersion}
            system={t("engine_settings_system_value", os === null ? engine.os : t(os), engine.arch)} />
        </>
      )}
      {fingerprint && /^[a-f0-9]{64}$/i.test(fingerprint) && <FormRow label={t("engines_add_fingerprint")} detail={t("engine_card_pin")}
        value={<code className="koe-engine-fingerprint">{shortFingerprint(fingerprint)}</code>} />}
      {children}
    </FormGroup>
  );
}

// ---------------------------------------------------------------------------------------------------- updates

/** What «Actualizar ahora» gave: its outcome, or why it failed. */
type Applied = { readonly kind: "done"; readonly result: EngineUpdateApplyResult } | { readonly kind: "failed"; readonly failure: CallFailure };

function EngineVersion({ engineId, remote, version, system }: { engineId: EngineId; remote: boolean; version: string; system: string }): ReactNode {
  const t = useText();
  const app = useApp();
  const canCall = useCanCall();
  const date = useDate();
  const connected = useEngine(engineId)?.isConnected === true;
  const mayRead = remote && canCall(engineId, RpcMethods.EngineUpdateStatus.name);
  const status = useEngineRequest<EngineUpdateStatusResult>(engineId, RpcMethods.EngineUpdateStatus, connected && mayRead);
  const [applying, setApplying] = useState(false);
  const [applied, setApplied] = useState<Applied | null>(null);
  const platform = <span data-fact="system">{system}</span>;
  const current = <span data-fact="version">{version}</span>;
  if (!mayRead || status.load === null) return <FormRow label={t("engine_version_label")} detail={platform} value={current} />;
  let action: ReactNode = null;

  const apply = async (): Promise<void> => {
    setApplying(true);
    setApplied(null);
    const result = await app.dispatcher.request(engineId, RpcMethods.EngineUpdateApply, {});
    setApplied(result.kind === "done" ? { kind: "done", result: result.value } : { kind: "failed", failure: result });
    setApplying(false);
    status.reload();
  };

  let rows: ReactNode;
  let notes: ReactNode = null;
  let warnings: ReactNode = null;
  const load = status.load;
  if (load.kind === "loading") {
    rows = (
      <Line role="status" aria-busy>
        {t("engine_update_loading")}
      </Line>
    );
  } else if (load.kind === "failed") {
    rows = <Line data-update="failed">{t(callFailureText(load.failure))}</Line>;
  } else if (load.value.disabled !== undefined) {
    rows = (
      <Line data-update="disabled" data-disabled={load.value.disabled}>
        {t(updateDisabledText(load.value.disabled))}
      </Line>
    );
  } else {
    const s = load.value;
    rows = s.available && <div data-fact="available">{t("update_available", s.available)}</div>;
    if (s.available && canCall(engineId, RpcMethods.EngineUpdateApply.name)) {
      action = <Button data-action="update-now" disabled={!connected || applying || s.applying === true} onClick={() => void apply()}>
        {t("update")}
      </Button>;
    }
    const said = [
      s.held === true && s.available !== undefined ? t("engine_update_held", s.available) : null,
      s.applying === true ? t("engine_update_applying") : null,
      s.waitingIdle === true ? t("engine_update_waiting_idle") : null,
      s.restartRequested === true ? t("engine_update_restart_requested") : null,
    ].filter((note) => note !== null);
    notes =
      said.length === 0
        ? null
        : said.map((note) => (
            <div key={note}>
              {note}
            </div>
          ));
    warnings = (
      <>
        {s.lastError === undefined ? null : (
          <Notice tone="warning" data-update="last-error" data-kind={s.lastError.kind}>
            {t("engine_update_last_error", date(s.lastError.at), t(updateErrorText(s.lastError.kind)))}
          </Notice>
        )}
        {s.lastRollback === undefined ? null : (
          <Notice tone="warning" data-update="rollback" data-reason={s.lastRollback.reason}>
            {t("engine_update_rollback", s.lastRollback.version, s.lastRollback.restoredTo, date(s.lastRollback.at), t(rollbackReasonText(s.lastRollback.reason)))}
          </Notice>
        )}
      </>
    );
  }

  return (
    <div data-group="updates" data-update={load.kind === "loaded" && load.value.disabled === undefined ? "on" : undefined}>
      <FormRow label={t("engine_version_label")} detail={<>{platform}{rows}{notes}</>}
        value={<div className="koe-engine-actions">{current}{action}</div>} />
      {warnings}
      {applied === null ? null : applied.kind === "done" ? (
        <Notice tone="success" role="status" data-outcome={applied.result.outcome}>
          {say(t, updateOutcomeText(applied.result))}
        </Notice>
      ) : (
        <Notice tone="error" data-outcome="failed">
          {t("engine_update_failed", t(callFailureText(applied.failure)))}
        </Notice>
      )}
    </div>
  );
}

// ---------------------------------------------------------------------------------------------------- restart

type Restarted = { readonly kind: "done"; readonly key: TextKey } | { readonly kind: "failed"; readonly failure: CallFailure };

/**
 * «Reiniciar el motor» for the page's «Acciones»: a bordered button with `arrow.clockwise`, as on the Mac
 * (EngineSettingsSection.swift), offered while the engine is connected and the app may call
 * `engine.restart_when_idle`; and what follows it, its confirmation and outcome, under the actions. `said`: there is
 * an outcome to keep in sight, even once the button has gone (the engine is restarting, not connected).
 */
export function useEngineRestart(engineId: EngineId): { button: ReactNode; aftermath: ReactNode; said: boolean } {
  const t = useText();
  const app = useApp();
  const canCall = useCanCall();
  const connected = useEngine(engineId)?.isConnected === true;
  const [confirming, setConfirming] = useState(false);
  const [restarting, setRestarting] = useState(false);
  const [restarted, setRestarted] = useState<Restarted | null>(null);
  const mayRestart = connected && canCall(engineId, RpcMethods.EngineRestartWhenIdle.name);

  const restart = async (): Promise<void> => {
    setConfirming(false);
    setRestarting(true);
    setRestarted(null);
    const result = await app.dispatcher.request(engineId, RpcMethods.EngineRestartWhenIdle, { force: true });
    setRestarted(result.kind === "done" ? { kind: "done", key: restartOutcomeText(result.value) } : { kind: "failed", failure: result });
    setRestarting(false);
  };

  const button = mayRestart ? (
    <Button icon="arrow.clockwise" data-action="restart" disabled={restarting} onClick={() => setConfirming(true)}>
      {t("engine_card_restart")}
    </Button>
  ) : null;
  const aftermath = (
    <>
      {restarted === null ? null : restarted.kind === "done" ? (
        <Notice tone="success" role="status" data-restart="done">
          {t(restarted.key)}
        </Notice>
      ) : (
        <Notice tone="error" data-restart="failed">
          {t("engine_restart_failed", t(callFailureText(restarted.failure)))}
        </Notice>
      )}
      <Dialog
        open={confirming}
        title={t("engine_restart_confirm_title")}
        data-dialog="restart-engine"
        primary={{ label: t("engine_restart_confirm_button"), destructive: true, onAction: () => void restart() }}
        cancel={{ onAction: () => setConfirming(false) }}
      >
        {t("engine_restart_confirm_message")}
      </Dialog>
    </>
  );
  return { button, aftermath, said: restarted !== null };
}

// ------------------------------------------------------------------------------------ alerts on devices

function PushAlertsPart({ engineId }: { engineId: EngineId }): ReactNode {
  const t = useText();
  const app = useApp();
  const { load } = useEngineRequest<AlertStatusResult>(engineId, RpcMethods.AlertStatus, true);
  const [testing, setTesting] = useState(false);
  const [tested, setTested] = useState<AlertTestResult | null>(null);
  if (load?.kind !== "loaded" || !load.value.relay || !load.value.devices.length) return null;

  const test = async (): Promise<void> => {
    setTesting(true);
    setTested(null);
    const result = await app.dispatcher.request(engineId, RpcMethods.AlertTest, {});
    setTested(result.kind === "done" ? result.value : { pushDeliveries: [], reason: "failed" });
    setTesting(false);
  };

  return (
    <div data-group="push-alerts">
      <FormRow label={t("push_alerts_check")} detail={t("push_alerts_detail")}>
        <Button size="sm" data-action="test-alert" disabled={testing} onClick={() => void test()}>
          {t("notice_try")}
        </Button>
      </FormRow>
      {tested && <div role="status" data-alerts-outcome="tested">
        {load.value.devices.map((device) => {
          const result = tested.pushDeliveries.find((item) => item.deviceId === device.deviceId)?.result;
          return <FormRow key={device.deviceId} className="koe-push-delivery" data-sent={result === "sent"}
            label={device.name?.trim() || t("push_alerts_unnamed")}
            value={<span className="koe-push-delivery-result">{t(pushResultText(result, tested.reason, device.provider !== undefined))}</span>} />;
        })}
      </div>}
    </div>
  );
}

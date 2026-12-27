import { type TextKey, type Translate, useText } from "@koe/texts";
import { useEffect, useState } from "react";
import { useApp } from "../hooks";
import type { OwnEngineError, OwnEngineStatus } from "../ownEngine";
import { FormRow } from "../ui/Form";
import { Notice } from "../ui/Notice";

/** The text of each reason the engine of this computer failed. */
const OWN_ENGINE_ERROR_TEXTS: Readonly<Record<OwnEngineError["kind"], TextKey>> = {
  socket_too_long: "own_engine_error_socket_too_long",
  no_data_dir: "own_engine_error_no_data_dir",
  unsupported_system: "own_engine_error_unsupported_system",
  not_running: "own_engine_error_not_running",
  binary_missing: "own_engine_error_binary_missing",
  launch_failed: "own_engine_error_launch_failed",
  exited: "own_engine_error_exited",
  timeout: "own_engine_error_timeout",
  unknown: "own_engine_error_unknown",
};

/** The text of the supervisor's status: adopted, started by the app, starting, or the error with its reason. */
export function ownEngineStatusText(status: OwnEngineStatus | null, t: Translate): string {
  switch (status?.state) {
    case undefined:
      return t("own_engine_unknown");
    case "starting":
      return t("engine_state_starting");
    case "adopted":
      return t("own_engine_adopted");
    case "started":
      return t("own_engine_started");
    case "error":
      return `${t("engine_state_failed")}: ${t(OWN_ENGINE_ERROR_TEXTS[status.reason.kind])}`;
  }
}

/** The supervisor's status of the engine of this computer, as it changes (null until it says). */
export function useOwnEngineStatus(): OwnEngineStatus | null {
  const app = useApp();
  const [status, setStatus] = useState<OwnEngineStatus | null>(null);

  useEffect(() => {
    const supervisor = app.supervisor;
    if (supervisor === undefined) return;
    let live = true;
    const stop = supervisor.onChange((next) => setStatus(next));
    void supervisor.status().then((now) => {
      if (live) setStatus((seen) => seen ?? now);
    });
    return () => {
      live = false;
      stop();
    };
  }, [app]);
  return status;
}

/**
 * «Cómo funciona el motor» in the own engine's «Información técnica»: started by the app, already running outside it, or failed.
 */
export function OwnEngineStatusRow() {
  const t = useText();
  const status = useOwnEngineStatus();
  return (
    <FormRow
      data-part="own-engine"
      label={t("own_engine_how_it_runs")}
      value={<span data-own-engine-state={status?.state ?? "unknown"}>{ownEngineStatusText(status, t)}</span>}
    />
  );
}

/**
 * Settings › Engines, on the page of the engine of this computer: only what the user can act on, a failure of the
 * engine with the system's reason, as an error notice. How it runs is in «Información técnica» ({@link OwnEngineStatusRow}).
 */
export function OwnEngineSection() {
  const t = useText();
  const status = useOwnEngineStatus();
  if (status?.state !== "error") return null;
  return (
    <Notice tone="error" data-own-engine-error="">
      {ownEngineStatusText(status, t)}
      {status.reason.message !== "" && <div>{status.reason.message}</div>}
    </Notice>
  );
}

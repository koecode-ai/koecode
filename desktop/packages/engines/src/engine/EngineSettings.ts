/*
 * What Settings › Advanced › «Motor» says about one engine, as text keys: its system, its updates (why they are off,
 * the last failure, the last rollback, what «Actualizar ahora» did), its restart, and the own engine's alerts to devices that are not connected (through KoeCode's push relay).
 * Every text comes from the value the engine gave, never from whether the engine is the own one.
 */
import type { ActionResult } from "@koe/state";
import type { TextArguments, TextKey } from "@koe/texts";
import type {
  EngineRestartWhenIdleResult,
  EngineUpdateApplyResult,
  EngineUpdateDisabled,
  EngineUpdateErrorKind,
  EngineUpdateRollbackReason,
} from "@koecode/koewire";

/** A call that did not give its answer: the dispatcher's endings other than `done`. */
export type CallFailure = Exclude<ActionResult<unknown>, { readonly kind: "done" }>;

/** A call to an engine as a screen shows it: on its way, answered, or failed. */
export type Load<T> = { readonly kind: "loading" } | { readonly kind: "loaded"; readonly value: T } | { readonly kind: "failed"; readonly failure: CallFailure };

/** Why the engine's updater is off, by the value of `disabled`; a value the app does not know has a generic text. */
export function updateDisabledText(disabled: EngineUpdateDisabled): TextKey {
  switch (disabled) {
    case "managed_by_app":
      return "engine_update_disabled_managed_by_app";
    case "dev_build":
      return "engine_update_disabled_dev_build";
    case "not_configured":
      return "engine_update_disabled_not_configured";
    default:
      return "engine_update_disabled_unknown";
  }
}

/** The channel's name, for the two the engine has; null for another (shown as the engine gives it). */
export function channelText(channel: string): TextKey | null {
  switch (channel) {
    case "stable":
      return "engine_update_channel_stable";
    case "beta":
      return "engine_update_channel_beta";
    default:
      return null;
  }
}

/** What failed in the last check or update. */
export function updateErrorText(kind: EngineUpdateErrorKind): TextKey {
  switch (kind) {
    case "fetch":
    case "download":
      return "engine_update_error_download";
    case "bad_signature":
    case "bad_manifest":
    case "wrong_channel":
    case "size":
    case "hash":
      return "engine_update_error_verify";
    case "no_platform":
      return "engine_update_error_no_platform";
    case "not_writable":
      return "engine_update_error_not_writable";
    case "preflight":
    case "install":
      return "engine_update_error_install";
    default:
      return "engine_update_error_other";
  }
}

/** Why the last update was rolled back. */
export function rollbackReasonText(reason: EngineUpdateRollbackReason): TextKey {
  switch (reason) {
    case "deadline":
      return "engine_update_rollback_deadline";
    case "crash_loop":
      return "engine_update_rollback_crash_loop";
    default:
      return "engine_update_rollback_other";
  }
}

/** What «Actualizar ahora» did (`engine.update_apply`'s `outcome`), with the versions to fill in. */
export function updateOutcomeText(result: EngineUpdateApplyResult): KeyText {
  switch (result.outcome) {
    case "up_to_date":
      return keyText("engine_update_outcome_up_to_date", result.installed);
    case "scheduled":
      return keyText("engine_update_outcome_scheduled", result.available ?? result.installed);
    case "now":
      return keyText("engine_update_outcome_now", result.available ?? result.installed);
    default:
      return keyText("engine_update_outcome_other");
  }
}

/** What «Reiniciar el motor» did (`engine.restart_when_idle`'s `outcome`). */
export function restartOutcomeText(result: EngineRestartWhenIdleResult): TextKey {
  return result.outcome === "scheduled" ? "engine_restart_outcome_scheduled" : "engine_restart_outcome_now";
}

/** Why a call of this section failed. `unavailable` from the engine is its updater being off. */
export function callFailureText(failure: CallFailure): TextKey {
  switch (failure.kind) {
    case "not_connected":
      return "engine_not_connected_reason";
    case "unavailable":
      return "engine_settings_error_unavailable";
    case "failed": {
      const { error } = failure;
      if (error.kind === "timeout") return "link_device_error_timeout";
      if (error.kind === "disconnected") return "engine_not_connected_reason";
      if (error.kind === "remote") {
        switch (error.code) {
          case "unauthorized":
            return "engine_settings_error_unavailable";
          case "unavailable":
            return "engine_update_error_updater_off";
          case "conflict":
            return "engine_update_error_conflict";
          case "invalid_params":
            return "organization_error_invalid_params";
        }
      }
      return "engine_settings_error_generic";
    }
  }
}

/** The system's name for the `os` an engine gives; null for one the app does not know (shown as given). */
export function osText(os: string): TextKey | null {
  switch (os) {
    case "darwin":
      return "engine_os_darwin";
    case "linux":
      return "account_platform_linux";
    case "windows":
      return "account_platform_windows";
    default:
      return null;
  }
}

/** A text key with the arguments to fill in. */
export interface KeyText {
  readonly key: TextKey;
  readonly args: TextArguments[TextKey];
}

/** A key with its arguments, checked against the ones its text declares. */
function keyText<K extends TextKey>(key: K, ...args: TextArguments[K]): KeyText {
  return { key, args };
}

/** Match the test to every linked device, including those without a delivery. */
export function pushResultText(result: string | undefined, reason: string | undefined, registered: boolean): TextKey {
  if (!result && !registered && reason !== "no_relay") return "push_alerts_test_no_devices";
  switch (result ?? reason) {
    case "sent": return "push_alerts_sent";
    case "no_permit": return "push_alerts_result_no_permit";
    case "invalid_permit": return "push_alerts_result_invalid_permit";
    case "not_entitled": return "push_alerts_result_not_entitled";
    case "unreachable": return "push_alerts_result_unreachable";
    case "unregistered": return "push_alerts_result_unregistered";
    case "rejected": return "push_alerts_result_refused";
    case "no_relay": return "push_alerts_test_no_relay";
    case "no_devices": return "push_alerts_test_no_devices";
    case "pending": return "push_alerts_test_pending";
    case "queue_full": return "push_alerts_test_busy";
    default: return "push_alerts_result_other";
  }
}

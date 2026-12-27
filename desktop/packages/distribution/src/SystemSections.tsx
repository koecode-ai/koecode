import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { FormGroup, FormRow, Notice, Select, Switch, type TextKey, useAppContext, useAppIfAny, useEngine, useStateValue } from "@koe/shell";
import { useText } from "@koe/texts";
import { type ReactElement, useCallback, useEffect, useState } from "react";
import { Distribution, type DistributionApi, type SleepPrevention } from "./distribution";
import { sleepPreventionOf } from "./sleepPrevention";
import { useSystemSetting } from "./systemSetting";

/** A switch of a grouped form: its row, and the notice of a change the system refused (null without one). */
export interface SettingParts {
  readonly row: ReactElement;
  readonly failure: ReactElement | null;
}

/** «Mantener el motor con la sesión cerrada», and whether this system has it at all. */
export interface KeepEngineParts extends SettingParts {
  /** False once the core says the system has no linger (Windows, macOS): the row is then left out. */
  readonly applies: boolean;
}

/** The error notice of a change the system refused: the app's text, with what the system said as its tooltip. */
function failureNotice(error: string | null, text: string): ReactElement | null {
  if (error === null) return null;
  return (
    <Notice tone="error">
      <span title={error}>{text}</span>
    </Notice>
  );
}

/**
 * «Mantener el motor con la sesión cerrada» as a row and its failure, for a group that holds other rows too (the
 * section of how the engine runs): the user's linger, so the engine's unit (and its sessions) outlive the desktop
 * session. Off unless the system has it on; without systemd it cannot be changed, and the row's detail says why.
 */
export function useKeepEngine(api: DistributionApi): KeepEngineParts {
  const t = useText();
  const read = useCallback(() => api.linger(), [api]);
  const write = useCallback((enabled: boolean) => api.setLinger(enabled), [api]);
  const setting = useSystemSetting(read, write);
  const linger = setting.state;
  const unavailable = linger?.unavailable;
  const note =
    unavailable === "no_systemd"
      ? t("keep_engine_unavailable_no_systemd")
      : unavailable === undefined
        ? t("keep_engine_running_description")
        : t("keep_engine_unavailable_other");
  return {
    row: (
      <FormRow data-setting="keep-engine" data-unavailable={unavailable} label={t("keep_engine_running")} detail={note}>
        <Switch
          checked={linger?.enabled ?? false}
          disabled={linger === null || unavailable !== undefined || setting.busy}
          onChange={(enabled) => setting.set(enabled)}
        />
      </FormRow>
    ),
    failure: failureNotice(setting.error, t("keep_engine_failed")),
    applies: linger !== null && unavailable !== "unsupported_system",
  };
}

/** «Mantener el motor con la sesión cerrada» on its own: a group with its row, and the failure under it. */
export function KeepEngineToggle({ api = Distribution.current }: { api?: DistributionApi }) {
  const keep = useKeepEngine(api);
  return (
    <>
      <FormGroup>{keep.row}</FormGroup>
      {keep.failure}
    </>
  );
}

const SLEEP_TITLES: Readonly<Record<SleepPrevention, TextKey>> = {
  never: "sleep_prevention_never",
  idle_only: "sleep_prevention_idle_only",
  always: "sleep_prevention_always",
};

const SLEEP_DESCRIPTIONS: Readonly<Record<SleepPrevention, TextKey>> = {
  never: "sleep_prevention_never_description",
  idle_only: "sleep_prevention_idle_only_description",
  always: "sleep_prevention_linux_always",
};

/**
 * «Prevenir suspensión»: the modes this system can hold (a mode it cannot is not offered), the one in
 * force described under it, and the error of a mode the system refused.
 */
function useSleepPrevention(): SettingParts {
  const t = useText();
  const laptop = useEngine(OWN_ENGINE_ID)?.state.machine === "laptop";
  const setting = sleepPreventionOf(useAppContext());
  const { mode, error } = useStateValue(setting.state);
  const [modes, setModes] = useState<readonly SleepPrevention[] | null>(null);
  useEffect(() => {
    let live = true;
    void setting.modes().then((each) => {
      if (live) setModes(each);
    });
    return () => {
      live = false;
    };
  }, [setting]);
  const offered = modes ?? [mode];
  const detail = mode === "always" && !laptop ? "sleep_prevention_desktop_description" : SLEEP_DESCRIPTIONS[mode];
  return {
    row: (
      <FormRow data-setting="prevent-sleep" data-modes={modes?.join(" ")} label={t("sleep_prevention")} detail={t(detail)}>
        <Select<SleepPrevention>
          aria-label={t("sleep_prevention")}
          value={mode}
          disabled={modes === null || modes.length < 2}
          options={offered.map((each) => ({ value: each, label: t(SLEEP_TITLES[each]) }))}
          onChange={(chosen) => void setting.choose(chosen)}
        />
      </FormRow>
    ),
    failure: failureNotice(error, t("sleep_prevention_failed")),
  };
}

/**
 * Settings › General › «Sistema»: «Iniciar con el sistema» and «Prevenir suspensión» (the Mac's System group).
 */
export function SystemSection({ api = Distribution.current }: { api?: DistributionApi }) {
  const sleep = useSleepPrevention();
  return (
    <>
      <StartAtLoginSection api={api} extra={sleep.row} />
      {sleep.failure}
    </>
  );
}

/**
 * Whether the window runs on macOS, where the desktop app is a developer's build beside the Mac's own app: what only
 * an installed Linux app does (autostart, systemd, the .deb and AppImage updates) is not shown there at all.
 * False outside an app (a section rendered alone, as in its tests).
 */
export function useOnMacos(): boolean {
  return useAppIfAny()?.windowChrome.os === "macos";
}

/**
 * Settings › General › «Iniciar con el sistema»: the startup entry in XDG autostart or the Windows Run key. On
 * macOS the row is not shown: only `extra` is.
 */
export function StartAtLoginSection({ api = Distribution.current, extra }: { api?: DistributionApi; extra?: ReactElement }) {
  const t = useText();
  const read = useCallback(() => api.autostart(), [api]);
  const write = useCallback((enabled: boolean) => api.setAutostart(enabled), [api]);
  const setting = useSystemSetting(read, write);
  const autostart = setting.state;
  const available = autostart?.available === true;
  if (useOnMacos()) return extra === undefined ? null : <FormGroup>{extra}</FormGroup>;
  return (
    <>
      <FormGroup>
        {extra}
        <FormRow
          data-setting="start-at-login"
          data-available={autostart === null ? undefined : String(available)}
          label={t("start_at_login")}
          detail={autostart !== null && !available ? t("start_at_login_unavailable") : t("start_at_login_description")}
        >
          <Switch checked={autostart?.enabled ?? false} disabled={!available || setting.busy} onChange={(enabled) => setting.set(enabled)} />
        </FormRow>
      </FormGroup>
      {failureNotice(setting.error, t("start_at_login_failed"))}
    </>
  );
}

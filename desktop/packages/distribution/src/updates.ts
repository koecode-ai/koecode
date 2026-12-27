import { type ConnectionLogger, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { FeatureStore } from "@koe/shell";
import type { TextKey, Translate } from "@koe/texts";
import { DISTRIBUTION_PLUGIN, type DistributionIpc, tauriIpc } from "./distribution";

/*
 * The app's updates (docs/updates.md). The crate (crates/koe-distribution) runs Tauri's updater: it looks for a
 * new version in the build's `latest.json`, downloads the package of this system, checks its signature with the
 * build's key, installs it and restarts the app into it. This file is the flow the window follows: looking at the
 * app's start (when «Buscar actualizaciones automáticamente» is on, as it is by default) and on demand, offering the
 * version found, downloading it when accepted, and saying what went wrong. Nothing is ever retried by itself.
 */

/** The event of a download's progress. */
export const UPDATE_PROGRESS_EVENT = "koe-distribution:update-progress";

/** The key of «Buscar actualizaciones automáticamente» in the feature's store. */
export const AUTO_UPDATE_CHECK_KEY = "auto_update_check";

/**
 * Why the app offers no updates: not a Linux package (a development build), no key or no endpoint in the build,
 * a normal build configured with http, or Tauri's updater could not start.
 */
export type UpdatesOff = "not_packaged" | "no_key" | "no_endpoint" | "insecure_config" | "updater_failed";

/** What went wrong with an update. */
export type UpdateError = "signature" | "network" | "no_build" | "permission_denied" | "failed";

/** The app's updates as the crate tells them. */
export interface UpdatesStatus {
  readonly enabled: boolean;
  readonly off?: UpdatesOff;
  /** The app's version; null when it cannot be read. */
  readonly version: string | null;
  /** A test build (the package tests' local server). */
  readonly test: boolean;
  readonly installed: "deb" | "app_image" | "nsis" | "not_packaged";
}

export type CheckOutcome =
  | { readonly outcome: "up_to_date" }
  | { readonly outcome: "available"; readonly version: string; readonly current: string; readonly notes?: string }
  | { readonly outcome: "off"; readonly off: UpdatesOff }
  | { readonly outcome: "error"; readonly error: UpdateError; readonly detail?: string };

export type InstallOutcome =
  /** The package is on this computer, its signature checked. */
  | { readonly outcome: "downloaded" }
  | { readonly outcome: "restarting" }
  | { readonly outcome: "nothing_to_install" }
  | { readonly outcome: "busy" }
  | { readonly outcome: "error"; readonly error: UpdateError; readonly detail?: string };

export interface UpdateProgress {
  readonly downloaded: number;
  readonly total: number | null;
}

/** What the crate does for the updates. The real one is {@link TauriUpdater}; the tests give their own. */
export interface UpdaterApi {
  status(): Promise<UpdatesStatus>;
  check(): Promise<CheckOutcome>;
  /** Downloads the version the last check found, unless it is here already. */
  download(): Promise<InstallOutcome>;
  /** Installs the version downloaded; the app closes and starts again in it. */
  install(): Promise<InstallOutcome>;
  /** Hears the download's progress. The function returned stops it. */
  onProgress(listener: (progress: UpdateProgress) => void): () => void;
}

// --------------------------------------------------------------------------------------- reading the crate

function record(value: unknown): Readonly<Record<string, unknown>> {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
}

function oneOf<T extends string>(value: unknown, values: readonly T[]): T | undefined {
  return typeof value === "string" && (values as readonly string[]).includes(value) ? (value as T) : undefined;
}

function text(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function count(value: unknown): number | null {
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null;
}

const OFF_REASONS = ["not_packaged", "no_key", "no_endpoint", "insecure_config", "updater_failed"] as const;
const ERRORS = ["signature", "network", "no_build", "permission_denied", "failed"] as const;

function detailOf(value: unknown): { detail?: string } {
  const detail = text(value);
  return detail === undefined ? {} : { detail };
}

/** The status the crate sent; what cannot be read offers no updates. */
export function updatesStatusOf(value: unknown): UpdatesStatus {
  const fields = record(value);
  const installed = oneOf(fields["installed"], ["deb", "app_image", "nsis", "not_packaged"] as const) ?? "not_packaged";
  const enabled = fields["enabled"] === true;
  const off = enabled ? undefined : (oneOf(fields["off"], OFF_REASONS) ?? "not_packaged");
  return {
    enabled,
    ...(off === undefined ? {} : { off }),
    version: text(fields["version"]) ?? null,
    test: fields["build"] === "test",
    installed,
  };
}

/** What a check found; what cannot be read is a failure. */
export function checkOutcomeOf(value: unknown): CheckOutcome {
  const fields = record(value);
  switch (fields["outcome"]) {
    case "up_to_date":
      return { outcome: "up_to_date" };
    case "available": {
      const version = text(fields["version"]);
      if (version === undefined) break;
      const notes = text(fields["notes"]);
      return { outcome: "available", version, current: text(fields["current"]) ?? "", ...(notes === undefined ? {} : { notes }) };
    }
    case "off":
      return { outcome: "off", off: oneOf(fields["off"], OFF_REASONS) ?? "not_packaged" };
    case "error":
      return { outcome: "error", error: oneOf(fields["error"], ERRORS) ?? "failed", ...detailOf(fields["detail"]) };
  }
  return { outcome: "error", error: "failed", detail: `unexpected answer: ${JSON.stringify(value)}` };
}

/** How installing ended; what cannot be read is a failure. */
export function installOutcomeOf(value: unknown): InstallOutcome {
  const fields = record(value);
  switch (fields["outcome"]) {
    case "downloaded":
    case "restarting":
    case "nothing_to_install":
    case "busy":
      return { outcome: fields["outcome"] };
    case "error":
      return { outcome: "error", error: oneOf(fields["error"], ERRORS) ?? "failed", ...detailOf(fields["detail"]) };
  }
  return { outcome: "error", error: "failed", detail: `unexpected answer: ${JSON.stringify(value)}` };
}

export function updateProgressOf(value: unknown): UpdateProgress {
  const fields = record(value);
  return { downloaded: count(fields["downloaded"]) ?? 0, total: count(fields["total"]) };
}

function message(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** The crate's update commands (`plugin:koe-distribution|update_…`) and its progress event. */
export class TauriUpdater implements UpdaterApi {
  private readonly ipc: DistributionIpc;

  constructor(ipc: DistributionIpc = tauriIpc) {
    this.ipc = ipc;
  }

  private call(command: string): Promise<unknown> {
    return this.ipc.invoke(`plugin:${DISTRIBUTION_PLUGIN}|${command}`);
  }

  async status(): Promise<UpdatesStatus> {
    try {
      return updatesStatusOf(await this.call("update_status"));
    } catch {
      // Without the core (a page outside the app) there is nothing to update.
      return { enabled: false, off: "not_packaged", version: null, test: false, installed: "not_packaged" };
    }
  }

  async check(): Promise<CheckOutcome> {
    try {
      return checkOutcomeOf(await this.call("update_check"));
    } catch (e) {
      return { outcome: "error", error: "failed", detail: message(e) };
    }
  }

  download(): Promise<InstallOutcome> {
    return this.step("update_download");
  }

  install(): Promise<InstallOutcome> {
    return this.step("update_install");
  }

  private async step(command: string): Promise<InstallOutcome> {
    try {
      return installOutcomeOf(await this.call(command));
    } catch (e) {
      return { outcome: "error", error: "failed", detail: message(e) };
    }
  }

  onProgress(listener: (progress: UpdateProgress) => void): () => void {
    let stopped = false;
    const unlisten = this.ipc.listen(UPDATE_PROGRESS_EVENT, (payload) => {
      if (!stopped) listener(updateProgressOf(payload));
    });
    unlisten.catch(() => {});
    return () => {
      stopped = true;
      void unlisten.then((stop) => stop()).catch(() => {});
    };
  }
}

// ------------------------------------------------------------------------------------------------ the flow

/** Where the app's updates are, for the window. */
export type UpdateState =
  /** Whether the app offers updates is not known yet. */
  | { readonly kind: "unknown" }
  | { readonly kind: "off"; readonly reason: UpdatesOff }
  /** It offers them; nobody looked yet. */
  | { readonly kind: "idle" }
  | { readonly kind: "checking" }
  | { readonly kind: "up_to_date" }
  /** `version` is offered: {@link UpdateFlow.install} installs it. */
  | { readonly kind: "available"; readonly version: string; readonly notes?: string }
  | { readonly kind: "downloading"; readonly version: string; readonly downloaded: number; readonly total: number | null }
  | { readonly kind: "installing"; readonly version: string }
  /** Installed: the app is restarting into `version`. */
  | { readonly kind: "restarting"; readonly version: string }
  /** Nothing was installed. `version`: the one that was being installed. */
  | { readonly kind: "error"; readonly error: UpdateError; readonly detail?: string; readonly version?: string };

const BUSY: ReadonlySet<UpdateState["kind"]> = new Set(["checking", "downloading", "installing", "restarting"]);

/**
 * The window's flow of the updates. It looks for a new version at the app's start ({@link start}, when
 * «Buscar actualizaciones automáticamente» is on) and when asked ({@link check}); never by itself again, also
 * after an error: the user asks again. A version found is offered ({@link UpdateState} `available`) and only
 * installed when accepted ({@link install}).
 */
export class UpdateFlow {
  private readonly current = new StateValue<UpdateState>({ kind: "unknown" });
  private readonly statusValue = new StateValue<UpdatesStatus | null>(null);
  private reading: Promise<UpdatesStatus> | null = null;
  private readonly api: UpdaterApi;
  private readonly log: ConnectionLogger;

  /** Where the updates are. */
  readonly state: ReadonlyState<UpdateState> = this.current;
  /** Whether the app offers updates, and its version; null until read. */
  readonly status: ReadonlyState<UpdatesStatus | null> = this.statusValue;
  /** Whether the app may close to install what was downloaded: the unsaved files' question. */
  mayClose: () => Promise<boolean> = () => Promise.resolve(true);

  constructor(api: UpdaterApi, log: ConnectionLogger = () => {}) {
    this.api = api;
    this.log = log;
  }

  /** Reads whether the app offers updates (once). */
  load(): Promise<UpdatesStatus> {
    this.reading ??= this.api.status().then((status) => {
      this.statusValue.set(status);
      if (this.current.value.kind === "unknown") {
        this.current.set(status.enabled ? { kind: "idle" } : { kind: "off", reason: status.off ?? "not_packaged" });
      }
      if (!status.enabled) this.log("updates_off", { reason: status.off ?? "not_packaged" });
      return status;
    });
    return this.reading;
  }

  /** At the app's start: reads the status and, with `autoCheck`, looks for a new version once. */
  async start(autoCheck: boolean): Promise<void> {
    const status = await this.load();
    if (status.enabled && autoCheck) await this.check();
  }

  /** Looks for a new version (on demand). Nothing while another check or an install runs, or with updates off. */
  async check(): Promise<UpdateState> {
    const status = await this.load();
    if (!status.enabled || BUSY.has(this.current.value.kind)) return this.current.value;
    this.current.set({ kind: "checking" });
    const outcome = await this.api.check();
    switch (outcome.outcome) {
      case "up_to_date":
        this.current.set({ kind: "up_to_date" });
        break;
      case "available":
        this.log("update_available", { version: outcome.version, current: outcome.current });
        this.current.set({ kind: "available", version: outcome.version, ...(outcome.notes === undefined ? {} : { notes: outcome.notes }) });
        break;
      case "off":
        this.current.set({ kind: "off", reason: outcome.off });
        break;
      case "error":
        this.log("update_check_failed", { error: outcome.error, ...(outcome.detail === undefined ? {} : { detail: outcome.detail }) });
        this.current.set({ kind: "error", error: outcome.error, ...(outcome.detail === undefined ? {} : { detail: outcome.detail }) });
        break;
    }
    return this.current.value;
  }

  /**
   * Installs the version offered: downloads it, checks its signature and, if the app may close ({@link mayClose}),
   * installs it and restarts the app. If not, the version stays offered.
   */
  async install(): Promise<UpdateState> {
    const offered = this.current.value;
    if (offered.kind !== "available") return offered;
    const version = offered.version;
    this.current.set({ kind: "downloading", version, downloaded: 0, total: null });
    const stop = this.api.onProgress((progress) => {
      const now = this.current.value;
      if (now.kind !== "downloading" || now.version !== version) return;
      this.current.set({ kind: "downloading", version, downloaded: progress.downloaded, total: progress.total });
    });
    let outcome: InstallOutcome;
    try {
      outcome = await this.api.download();
    } finally {
      stop();
    }
    if (outcome.outcome === "downloaded") {
      if (!(await this.mayClose())) {
        this.current.set(offered);
        return offered;
      }
      this.current.set({ kind: "installing", version });
      outcome = await this.api.install();
    }
    switch (outcome.outcome) {
      case "restarting":
        this.log("update_installed", { version });
        this.current.set({ kind: "restarting", version });
        break;
      case "error":
        this.log("update_install_failed", { version, error: outcome.error, ...(outcome.detail === undefined ? {} : { detail: outcome.detail }) });
        this.current.set({ kind: "error", error: outcome.error, version, ...(outcome.detail === undefined ? {} : { detail: outcome.detail }) });
        break;
      case "downloaded":
      case "nothing_to_install":
        // The crate no longer has it (it restarted): look again.
        this.current.set({ kind: "idle" });
        break;
      case "busy":
        break;
    }
    return this.current.value;
  }
}

// ----------------------------------------------------------------------------------------- the app's one

/**
 * The crate the updates talk to, and the app's flow over it. The tests put their own {@link Updates.current} in
 * place (and `flow` back to undefined) before composing the app.
 */
export const Updates: { current: UpdaterApi; flow: UpdateFlow | undefined } = { current: new TauriUpdater(), flow: undefined };

/** The app's flow of the updates, over {@link Updates.current}. */
export function updateFlow(log?: ConnectionLogger): UpdateFlow {
  Updates.flow ??= new UpdateFlow(Updates.current, log);
  return Updates.flow;
}

/** «Buscar actualizaciones automáticamente»: on unless the user turned it off. */
export function autoUpdateCheck(store: Pick<FeatureStore, "get">): boolean {
  return store.get<boolean>(AUTO_UPDATE_CHECK_KEY) !== false;
}

export function setAutoUpdateCheck(store: Pick<FeatureStore, "set">, enabled: boolean): void {
  store.set(AUTO_UPDATE_CHECK_KEY, enabled);
}

// ------------------------------------------------------------------------------------------------- texts

function percent(downloaded: number, total: number | null): number | null {
  return total === null || total <= 0 ? null : Math.min(100, Math.floor((downloaded * 100) / total));
}

const OFF_TEXTS: Readonly<Record<UpdatesOff, TextKey>> = {
  not_packaged: "update_off_not_packaged",
  no_key: "update_off_no_key",
  no_endpoint: "update_off_no_endpoint",
  insecure_config: "update_off_insecure_config",
  updater_failed: "update_off_updater_failed",
};

const ERROR_TEXTS: Readonly<Record<UpdateError, TextKey>> = {
  signature: "update_error_signature",
  network: "update_error_network",
  no_build: "update_error_no_build",
  permission_denied: "update_error_permission_denied",
  failed: "update_error_failed",
};

/** What the window says of the updates: the state's text, localized («» while nothing is to be said). */
export function updateStateText(state: UpdateState, t: Translate): string {
  switch (state.kind) {
    case "unknown":
    case "idle":
      return "";
    case "off":
      return t(OFF_TEXTS[state.reason]);
    case "checking":
      return t("update_checking");
    case "up_to_date":
      return t("update_up_to_date");
    case "available":
      return t("update_available", state.version);
    case "downloading": {
      const done = percent(state.downloaded, state.total);
      return done === null ? t("update_downloading", state.version) : t("update_downloading_percent", state.version, done);
    }
    case "installing":
      return t("update_installing", state.version);
    case "restarting":
      return t("update_restarting", state.version);
    case "error":
      return t(ERROR_TEXTS[state.error]);
  }
}

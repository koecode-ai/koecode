/*
 * The flow of the app's updates: looking at the start (when on) and on demand, offering the version found,
 * downloading and installing it only when accepted, and saying what went wrong, never trying again by itself.
 */
import { TEXT_TABLES, type TextKey, createTexts } from "@koe/texts";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  type CheckOutcome,
  type DistributionIpc,
  type InstallOutcome,
  TauriUpdater,
  type UpdateProgress,
  type UpdaterApi,
  type UpdateState,
  UpdateFlow,
  type UpdatesStatus,
  Updates,
  autoUpdateCheck,
  checkOutcomeOf,
  installOutcomeOf,
  setAutoUpdateCheck,
  updateFlow,
  updateProgressOf,
  updateStateText,
  updatesStatusOf,
} from "../src/index";

const ENABLED: UpdatesStatus = { enabled: true, version: "1.0.0", test: true, installed: "app_image" };

/** A crate that answers as told, and counts what it was asked. */
class FakeUpdater implements UpdaterApi {
  statusAnswer: UpdatesStatus = ENABLED;
  checks: CheckOutcome[] = [];
  downloads: InstallOutcome[] = [];
  installs: InstallOutcome[] = [];
  checkCalls = 0;
  downloadCalls = 0;
  installCalls = 0;
  /** What the download sends while it runs, before answering. */
  progress: UpdateProgress[] = [];
  private listeners = new Set<(progress: UpdateProgress) => void>();
  /** When set, the download waits for it. */
  gate: Promise<void> | null = null;

  status(): Promise<UpdatesStatus> {
    return Promise.resolve(this.statusAnswer);
  }

  async check(): Promise<CheckOutcome> {
    this.checkCalls++;
    await Promise.resolve();
    return this.checks.shift() ?? { outcome: "up_to_date" };
  }

  async download(): Promise<InstallOutcome> {
    this.downloadCalls++;
    for (const progress of this.progress) for (const listener of this.listeners) listener(progress);
    if (this.gate !== null) await this.gate;
    return this.downloads.shift() ?? { outcome: "downloaded" };
  }

  async install(): Promise<InstallOutcome> {
    this.installCalls++;
    return this.installs.shift() ?? { outcome: "restarting" };
  }

  onProgress(listener: (progress: UpdateProgress) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  get listening(): number {
    return this.listeners.size;
  }
}

function record(flow: UpdateFlow): UpdateState[] {
  const seen: UpdateState[] = [];
  flow.state.subscribe((state) => seen.push(state));
  return seen;
}

afterEach(() => {
  vi.useRealTimers();
});

describe("looking for a new version", () => {
  it("at the start, when «Buscar actualizaciones automáticamente» is on: checking, then up to date", async () => {
    const api = new FakeUpdater();
    const flow = new UpdateFlow(api);
    const seen = record(flow);
    await flow.start(true);
    expect(seen.map((s) => s.kind)).toEqual(["idle", "checking", "up_to_date"]);
    expect(api.checkCalls).toBe(1);
    expect(flow.status.value).toEqual(ENABLED);
  });

  it("with it off, nothing is looked for until asked", async () => {
    const api = new FakeUpdater();
    api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0" }];
    const flow = new UpdateFlow(api);
    await flow.start(false);
    expect(flow.state.value).toEqual({ kind: "idle" });
    expect(api.checkCalls).toBe(0);
    expect(await flow.check()).toEqual({ kind: "available", version: "1.1.0" });
    expect(api.checkCalls).toBe(1);
  });

  it("offers a newer version, with its notes, and installs nothing until accepted", async () => {
    const api = new FakeUpdater();
    api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0", notes: "Fixes" }];
    const flow = new UpdateFlow(api);
    await flow.start(true);
    expect(flow.state.value).toEqual({ kind: "available", version: "1.1.0", notes: "Fixes" });
    expect(api.installCalls).toBe(0);
  });

  it("the same or an older version: up to date (the crate does not offer it)", async () => {
    const api = new FakeUpdater();
    api.checks = [{ outcome: "up_to_date" }];
    const flow = new UpdateFlow(api);
    expect(await flow.check()).toEqual({ kind: "up_to_date" });
    expect(api.installCalls).toBe(0);
  });

  it("one check at a time: asking again while it runs asks the crate once", async () => {
    const api = new FakeUpdater();
    const flow = new UpdateFlow(api);
    await flow.load();
    const first = flow.check();
    const second = flow.check();
    await Promise.all([first, second]);
    expect(api.checkCalls).toBe(1);
  });

  it("with updates off it never asks the crate, and says why", async () => {
    const api = new FakeUpdater();
    api.statusAnswer = { enabled: false, off: "no_key", version: "1.0.0", test: false, installed: "deb" };
    const flow = new UpdateFlow(api);
    await flow.start(true);
    expect(await flow.check()).toEqual({ kind: "off", reason: "no_key" });
    expect(api.checkCalls).toBe(0);
  });
});

describe("errors", () => {
  it("no network or the server down: a localized error, and the automatic check does not insist", async () => {
    vi.useFakeTimers();
    const api = new FakeUpdater();
    api.checks = [{ outcome: "error", error: "network", detail: "connection refused" }];
    const logged: string[] = [];
    const flow = new UpdateFlow(api, (event) => logged.push(event));
    await flow.start(true);
    expect(flow.state.value).toEqual({ kind: "error", error: "network", detail: "connection refused" });
    await vi.advanceTimersByTimeAsync(24 * 60 * 60 * 1000);
    expect(api.checkCalls).toBe(1);
    expect(logged).toContain("update_check_failed");
    // The user asks again.
    expect(await flow.check()).toEqual({ kind: "up_to_date" });
    expect(api.checkCalls).toBe(2);
  });

  it("no build for this system in the manifest: said, nothing downloaded", async () => {
    const api = new FakeUpdater();
    api.checks = [{ outcome: "error", error: "no_build" }];
    const flow = new UpdateFlow(api);
    await flow.start(true);
    expect(flow.state.value).toEqual({ kind: "error", error: "no_build" });
    expect(api.installCalls).toBe(0);
  });

  it("a bad signature or a refused administrator's password: nothing installed, the error said, the app goes on", async () => {
    for (const error of ["signature", "permission_denied", "network"] as const) {
      const api = new FakeUpdater();
      api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0" }];
      api.installs = [{ outcome: "error", error, detail: "x" }];
      const flow = new UpdateFlow(api);
      await flow.start(true);
      expect(await flow.install()).toEqual({ kind: "error", error, detail: "x", version: "1.1.0" });
      expect(api.listening).toBe(0);
      // It may be looked for again on demand.
      api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0" }];
      expect((await flow.check()).kind).toBe("available");
    }
  });
});

describe("installing", () => {
  it("downloading with its progress, installing, then restarting into the new version", async () => {
    const api = new FakeUpdater();
    api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0" }];
    api.progress = [
      { downloaded: 0, total: 1000 },
      { downloaded: 500, total: 1000 },
    ];
    const flow = new UpdateFlow(api);
    await flow.start(true);
    const seen = record(flow);
    expect(await flow.install()).toEqual({ kind: "restarting", version: "1.1.0" });
    expect(seen).toEqual([
      { kind: "downloading", version: "1.1.0", downloaded: 0, total: null },
      { kind: "downloading", version: "1.1.0", downloaded: 0, total: 1000 },
      { kind: "downloading", version: "1.1.0", downloaded: 500, total: 1000 },
      { kind: "installing", version: "1.1.0" },
      { kind: "restarting", version: "1.1.0" },
    ]);
    expect(api.installCalls).toBe(1);
    expect(api.listening).toBe(0);
  });

  it("installs only a version offered, once, and does not check while it installs", async () => {
    const api = new FakeUpdater();
    const flow = new UpdateFlow(api);
    await flow.start(true);
    expect(await flow.install()).toEqual({ kind: "up_to_date" });
    expect(api.installCalls).toBe(0);

    api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0" }];
    await flow.check();
    let open = (): void => {};
    api.gate = new Promise((resolve) => (open = resolve));
    const installing = flow.install();
    expect(flow.state.value.kind).toBe("downloading");
    expect((await flow.check()).kind).toBe("downloading");
    expect((await flow.install()).kind).toBe("downloading");
    expect(api.checkCalls).toBe(2);
    open();
    await installing;
    expect(api.installCalls).toBe(1);
  });

  it("when the crate has nothing to install any more, it goes back to idle", async () => {
    const api = new FakeUpdater();
    api.checks = [{ outcome: "available", version: "1.1.0", current: "1.0.0" }];
    api.downloads = [{ outcome: "nothing_to_install" }];
    const flow = new UpdateFlow(api);
    await flow.start(true);
    expect(await flow.install()).toEqual({ kind: "idle" });
  });
});

describe("unsaved files", () => {
  it("are asked about once the package is here; staying leaves the version offered, and only going on installs it", async () => {
    const api = new FakeUpdater();
    const available: CheckOutcome = { outcome: "available", version: "1.1.0", current: "1.0.0", notes: "n" };
    api.checks = [available];
    const flow = new UpdateFlow(api);
    await flow.start(true);
    const answers = [false, true];
    const asked: number[] = [];
    flow.mayClose = async () => {
      asked.push(api.downloadCalls);
      return answers.shift() ?? false;
    };
    expect(await flow.install()).toEqual({ kind: "available", version: "1.1.0", notes: "n" });
    expect(api.installCalls).toBe(0);
    expect(await flow.install()).toEqual({ kind: "restarting", version: "1.1.0" });
    expect(api.installCalls).toBe(1);
    expect(asked, "after each download").toEqual([1, 2]);
  });
});

describe("reading the crate", () => {
  it("reads the status; what cannot be read offers no updates", () => {
    expect(updatesStatusOf({ enabled: true, version: "1.0.0", build: "production", installed: "deb" })).toEqual({ enabled: true, version: "1.0.0", test: false, installed: "deb" });
    expect(updatesStatusOf({ enabled: false, off: "insecure_config", version: "1.0.0", build: "test", installed: "app_image" })).toEqual({
      enabled: false,
      off: "insecure_config",
      version: "1.0.0",
      test: true,
      installed: "app_image",
    });
    expect(updatesStatusOf(null)).toEqual({ enabled: false, off: "not_packaged", version: null, test: false, installed: "not_packaged" });
    expect(updatesStatusOf({ enabled: false, off: "weird" }).off).toBe("not_packaged");
  });

  it("reads the outcomes of a check and of an install; anything else is a failure", () => {
    expect(checkOutcomeOf({ outcome: "up_to_date" })).toEqual({ outcome: "up_to_date" });
    expect(checkOutcomeOf({ outcome: "available", version: "2.0.0", current: "1.0.0" })).toEqual({ outcome: "available", version: "2.0.0", current: "1.0.0" });
    expect(checkOutcomeOf({ outcome: "off", off: "no_key" })).toEqual({ outcome: "off", off: "no_key" });
    expect(checkOutcomeOf({ outcome: "error", error: "signature", detail: "d" })).toEqual({ outcome: "error", error: "signature", detail: "d" });
    expect(checkOutcomeOf({ outcome: "error", error: "?" })).toEqual({ outcome: "error", error: "failed" });
    expect(checkOutcomeOf({ outcome: "available" }).outcome).toBe("error");
    expect(checkOutcomeOf(3).outcome).toBe("error");
    expect(installOutcomeOf({ outcome: "restarting" })).toEqual({ outcome: "restarting" });
    expect(installOutcomeOf({ outcome: "busy" })).toEqual({ outcome: "busy" });
    expect(installOutcomeOf({ outcome: "error", error: "permission_denied", detail: "d" })).toEqual({ outcome: "error", error: "permission_denied", detail: "d" });
    expect(installOutcomeOf(undefined)).toMatchObject({ outcome: "error", error: "failed" });
    expect(updateProgressOf({ downloaded: 10 })).toEqual({ downloaded: 10, total: null });
    expect(updateProgressOf({ downloaded: -1, total: 5 })).toEqual({ downloaded: 0, total: 5 });
  });

  it("calls the crate's commands and hears its progress; a failed call is an error, never an exception", async () => {
    const calls: string[] = [];
    const handlers = new Map<string, (payload: unknown) => void>();
    const answers: Record<string, unknown> = {
      "plugin:koe-distribution|update_status": { enabled: true, version: "1.0.0", build: "production", installed: "deb" },
      "plugin:koe-distribution|update_check": { outcome: "available", version: "1.1.0", current: "1.0.0" },
      "plugin:koe-distribution|update_download": { outcome: "downloaded" },
    };
    const ipc: DistributionIpc = {
      invoke: (command) => {
        calls.push(command);
        return command in answers ? Promise.resolve(answers[command]) : Promise.reject(new Error("no core"));
      },
      listen: (event, handler) => {
        handlers.set(event, handler);
        return Promise.resolve(() => handlers.delete(event));
      },
    };
    const updater = new TauriUpdater(ipc);
    expect((await updater.status()).enabled).toBe(true);
    expect(await updater.check()).toEqual({ outcome: "available", version: "1.1.0", current: "1.0.0" });
    expect(await updater.download()).toEqual({ outcome: "downloaded" });
    expect(await updater.install()).toEqual({ outcome: "error", error: "failed", detail: "no core" });
    expect(calls).toEqual(["plugin:koe-distribution|update_status", "plugin:koe-distribution|update_check", "plugin:koe-distribution|update_download", "plugin:koe-distribution|update_install"]);

    const heard: UpdateProgress[] = [];
    const stop = updater.onProgress((progress) => heard.push(progress));
    await Promise.resolve();
    handlers.get("koe-distribution:update-progress")?.({ downloaded: 3, total: 9 });
    stop();
    await Promise.resolve();
    expect(heard).toEqual([{ downloaded: 3, total: 9 }]);
    expect(handlers.size).toBe(0);

    // Outside the app (no core): no updates.
    const outside = new TauriUpdater({ invoke: () => Promise.reject(new Error("no core")), listen: () => Promise.reject(new Error("no core")) });
    expect(await outside.status()).toMatchObject({ enabled: false, off: "not_packaged" });
  });
});

describe("«Buscar actualizaciones automáticamente»", () => {
  it("is on unless turned off, and kept in the feature's store", () => {
    const values = new Map<string, unknown>();
    const store = { get: <T,>(key: string) => values.get(key) as T | undefined, set: (key: string, value: unknown) => void values.set(key, value) };
    expect(autoUpdateCheck(store)).toBe(true);
    setAutoUpdateCheck(store as never, false);
    expect(autoUpdateCheck(store)).toBe(false);
    setAutoUpdateCheck(store as never, true);
    expect(autoUpdateCheck(store)).toBe(true);
  });

  it("the app's flow is one, over Updates.current", () => {
    const real = Updates.current;
    try {
      Updates.current = new FakeUpdater();
      Updates.flow = undefined;
      expect(updateFlow()).toBe(updateFlow());
    } finally {
      Updates.current = real;
      Updates.flow = undefined;
    }
  });
});

describe("what the window says", () => {
  const states: UpdateState[] = [
    { kind: "off", reason: "not_packaged" },
    { kind: "off", reason: "no_key" },
    { kind: "off", reason: "no_endpoint" },
    { kind: "off", reason: "insecure_config" },
    { kind: "off", reason: "updater_failed" },
    { kind: "checking" },
    { kind: "up_to_date" },
    { kind: "available", version: "1.1.0" },
    { kind: "downloading", version: "1.1.0", downloaded: 0, total: null },
    { kind: "downloading", version: "1.1.0", downloaded: 512, total: 1024 },
    { kind: "installing", version: "1.1.0" },
    { kind: "restarting", version: "1.1.0" },
    { kind: "error", error: "signature" },
    { kind: "error", error: "network" },
    { kind: "error", error: "no_build" },
    { kind: "error", error: "permission_denied" },
    { kind: "error", error: "failed" },
  ];

  it("has a text in English and in Spanish for every state", () => {
    for (const language of ["en", "es"] as const) {
      const keys = new Set(Object.keys(TEXT_TABLES[language]));
      const used: string[] = [];
      const record = (key: TextKey, ..._args: readonly unknown[]): string => (used.push(key), key);
      for (const state of states) {
        const text = updateStateText(state, record);
        expect(text).not.toBe("");
      }
      for (const key of used) expect(keys.has(key), `${key} in ${language}`).toBe(true);
    }
    expect(updateStateText({ kind: "idle" }, (key: TextKey, ..._args: readonly unknown[]): string => key)).toBe("");
  });

  it("in Spanish", () => {
    const { t } = createTexts("es");
    expect(updateStateText({ kind: "up_to_date" }, t)).toBe("KoeCode está al día.");
    expect(updateStateText({ kind: "available", version: "1.1.0" }, t)).toBe("Hay una versión nueva: KoeCode 1.1.0.");
    expect(updateStateText({ kind: "downloading", version: "1.1.0", downloaded: 512, total: 1024 }, t)).toBe("Descargando KoeCode 1.1.0… 50 %");
    expect(updateStateText({ kind: "error", error: "signature" }, t)).toBe("No se ha instalado la actualización: su firma no es válida.");
    expect(updateStateText({ kind: "off", reason: "no_key" }, t)).toBe("Esta versión no tiene clave para comprobar las actualizaciones, así que no las busca.");
  });
});

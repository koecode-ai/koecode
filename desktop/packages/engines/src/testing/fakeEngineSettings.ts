/*
 * An engine's updates, restart and alerts to the devices that are not connected on the fake engine, with fixed answers
 * a test sets: `engine.update_status`, `engine.update_apply`, `engine.restart_when_idle`, `alert.status` and
 * `alert.test`. Every call is recorded. Nothing here ships in the app.
 */
import { type FakeDomain, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import {
  type AlertStatusResult,
  type AlertTestResult,
  type EngineRestartWhenIdleParams,
  type EngineRestartWhenIdleResult,
  type EngineUpdateApplyParams,
  type EngineUpdateApplyResult,
  type EngineUpdateStatusResult,
  RpcMethods,
} from "@koecode/koewire";

export interface FakeEngineSettingsOptions {
  /** `engine.update_status`'s answer: an embedded engine's (`disabled: managed_by_app`) unless said. */
  readonly updateStatus?: EngineUpdateStatusResult | FakeRpcError;
  /** `engine.update_apply`'s answer (`scheduled` to the status's `available` unless said). */
  readonly updateApply?: EngineUpdateApplyResult | FakeRpcError;
  /** `engine.restart_when_idle`'s answer (`now` unless said). */
  readonly restart?: EngineRestartWhenIdleResult | FakeRpcError;
  /** `alert.status`'s answer (with the relay and no device unless said). */
  readonly alerts?: AlertStatusResult | FakeRpcError;
  /** `alert.test`'s answer (nothing sent, `no_devices`, unless said). */
  readonly alertsTest?: AlertTestResult | FakeRpcError;
}

export const MANAGED_BY_APP: EngineUpdateStatusResult = Object.freeze({ installed: "0.4.0", channel: "stable", disabled: "managed_by_app" });

export class FakeEngineSettings implements FakeDomain {
  readonly id = "engine-settings";
  readonly methods: Record<string, FakeMethodHandler>;

  updateStatus: EngineUpdateStatusResult | FakeRpcError;
  updateApply: EngineUpdateApplyResult | FakeRpcError | null;
  restart: EngineRestartWhenIdleResult | FakeRpcError;
  alerts: AlertStatusResult | FakeRpcError;
  alertsTest: AlertTestResult | FakeRpcError;

  /** What each call received, in order. */
  readonly updateStatusCalls: number[] = [];
  readonly applies: EngineUpdateApplyParams[] = [];
  readonly restarts: EngineRestartWhenIdleParams[] = [];
  readonly alertsStatusCalls: number[] = [];
  tests = 0;

  constructor(o: FakeEngineSettingsOptions = {}) {
    this.updateStatus = o.updateStatus ?? MANAGED_BY_APP;
    this.updateApply = o.updateApply ?? null;
    this.restart = o.restart ?? { outcome: "now" };
    this.alerts = o.alerts ?? { relay: true, devices: [] };
    this.alertsTest = o.alertsTest ?? { pushDeliveries: [], reason: "no_devices" };
    this.methods = {
      [RpcMethods.EngineUpdateStatus.name]: fakeMethod(RpcMethods.EngineUpdateStatus, () => {
        this.updateStatusCalls.push(Date.now());
        return this.updateStatus;
      }),
      [RpcMethods.EngineUpdateApply.name]: fakeMethod(RpcMethods.EngineUpdateApply, (params) => {
        this.applies.push(params);
        if (this.updateApply !== null) return this.updateApply;
        const status = this.updateStatus;
        if (status instanceof FakeRpcError) return status;
        if (status.disabled !== undefined) return new FakeRpcError("unavailable", "the engine's updater is off");
        if (status.available === undefined) return { outcome: "up_to_date", installed: status.installed };
        return { outcome: params.force === true ? "now" : "scheduled", installed: status.installed, available: status.available };
      }),
      [RpcMethods.EngineRestartWhenIdle.name]: fakeMethod(RpcMethods.EngineRestartWhenIdle, (params) => {
        this.restarts.push(params);
        return this.restart;
      }),
      [RpcMethods.AlertStatus.name]: fakeMethod(RpcMethods.AlertStatus, () => {
        this.alertsStatusCalls.push(Date.now());
        return this.alerts;
      }),
      [RpcMethods.AlertTest.name]: fakeMethod(RpcMethods.AlertTest, () => {
        this.tests += 1;
        return this.alertsTest;
      }),
    };
  }
}

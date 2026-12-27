import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import { type ActionProblem, actionProblem, type ActionResult, type ClientState, type SessionRef } from "@koe/state";
import { type PlanFolderOverlap, type PlanSummary, type RpcMethod, RpcMethods } from "@koecode/koewire";
import { HeldListLoader, type ListCalls, type ListClient, alsoOn } from "../common/HeldListLoader";
import { ENGINE_POWER, enginePowers } from "./EnginePower";
import { type PlanDetail, type PlanRef, planDetails } from "./PlanDetail";
import { type PlanControl, holdsFolders, isOpen, openByUrgency } from "./PlanFacts";
import { type PlanScopeRef, planLists } from "./PlanList";

/** The calls the tab makes: the app's {@link ClientDispatcher}. */
export interface PlanCalls extends ListCalls {
  request<P, R>(engineId: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
}

/** What the Plan tab shows of a project's plans. */
export interface PlanView {
  /** The project, once the session says it. */
  readonly projectId: string | undefined;
  /** Whether `plan.list` has come. */
  readonly loaded: boolean;
  /** Every plan, newest first. */
  readonly plans: readonly PlanSummary[];
  /** The open ones, the one most in need of the user first: the cards. */
  readonly open: readonly PlanSummary[];
  /** The rest: the menu of closed plans. */
  readonly closed: readonly PlanSummary[];
  /** The plan shown: the one chosen, or the open one most in need of the user, or the newest. */
  readonly selected: PlanSummary | undefined;
  /** The whole plan shown, once `plan.get` has come. */
  readonly detail: PlanDetail | undefined;
  /** Every plan the app holds whole, by its id: the one shown and those the tab's badge counts. */
  readonly details: ReadonlyMap<string, PlanDetail>;
  /** The engine's machine runs on battery (only asked while a launched plan is shown). */
  readonly onBattery: boolean;
  /** The engine is connected: without it the tab shows the last it had, without actions. */
  readonly connected: boolean;
}

/** An action of the tab the engine did not do, with what explains it best. */
export interface PlanProblem {
  readonly problem: ActionProblem;
  /** A launch refused while another plan holds the same folders: that plan (the Mac's blocking reason). */
  readonly blocking?: PlanFolderOverlap;
}

/** A control waiting for the engine's answer (launch and integrate show it). */
export interface PlanBusy {
  readonly planId: string;
  readonly control: PlanControl;
}

const selections = new WeakMap<object, Map<string, StateValue<string | null>>>();

/**
 * The plan chosen in a project's Plan tab, per engine and project, for as long as the app runs (the Mac's
 * `selection` binding): it outlives the tab, and whoever opens the tab on a plan (a chip, a notification)
 * sets it first. Null follows the open plan most in need of the user. `owner` is the app's client.
 */
export function planSelection(owner: object, engineId: string, projectId: string): StateValue<string | null> {
  let byProject = selections.get(owner);
  if (byProject === undefined) {
    byProject = new Map();
    selections.set(owner, byProject);
  }
  const key = `${engineId}/${projectId}`;
  let selection = byProject.get(key);
  if (selection === undefined) {
    selection = new StateValue<string | null>(null);
    byProject.set(key, selection);
  }
  return selection;
}

const CONTROL_METHODS: Readonly<Record<PlanControl, RpcMethod<{ planId: string }, unknown>>> = {
  start: RpcMethods.PlanStart,
  pause: RpcMethods.PlanPause,
  resume: RpcMethods.PlanResume,
  abort: RpcMethods.PlanAbort,
  integrate: RpcMethods.PlanIntegrate,
};

/** How the engine refuses to integrate a plan with changes no review covers: it integrates nothing until the person accepts it. */
const UNREVIEWED_REFUSAL = "plan_error_unreviewed";

/** The method behind a control of the header. */
export function controlMethod(control: PlanControl): RpcMethod<{ planId: string }, unknown> {
  return CONTROL_METHODS[control];
}

/**
 * The Plan tab of a session's project (the Mac's `PlanTabView` with `EnginePlanSource`): the project's plans
 * (`plan.list`), the one shown in full (`plan.get`), the engine's power while a launched plan is shown, and
 * the plan's controls. Everything comes from the engine and changes with its events; an action changes
 * nothing here until its `plan.upsert` arrives, so a refused one leaves the plan as it was.
 */
export class PlanTabModel {
  readonly view: ReadonlyState<PlanView>;
  /** The last action that was not done, until it is dismissed or another one is done. */
  readonly problem = new StateValue<PlanProblem | null>(null);
  /** Launch or integrate waiting for the engine. */
  readonly busy = new StateValue<PlanBusy | null>(null);
  /** The plan asked to be integrated that has changes no review covers, until the person accepts it or leaves it. */
  readonly unreviewed = new StateValue<string | null>(null);

  private readonly viewValue: StateValue<PlanView>;
  private readonly selection: StateValue<string | null>;
  private readonly lists: HeldListLoader<PlanScopeRef>;
  private readonly details: HeldListLoader<PlanRef>;
  private readonly power: HeldListLoader<typeof ENGINE_POWER>;
  private readonly stops: (() => void)[] = [];
  private readonly client: ListClient;
  private readonly calls: PlanCalls;
  private readonly ref: SessionRef;

  constructor(client: ListClient, calls: PlanCalls, ref: SessionRef, owner: object = client) {
    this.client = client;
    this.calls = calls;
    this.ref = ref;
    const projectId = client.state.value.session(ref)?.projectId;
    // A session's project does not change; the tab is not offered without one.
    this.selection = planSelection(owner, ref.engineId, projectId ?? "");
    this.viewValue = new StateValue(this.compute(client.state.value));
    this.view = this.viewValue;
    const update = () => this.viewValue.set(this.compute(this.client.state.value));
    this.stops.push(client.state.subscribe(update), this.selection.subscribe(update));

    const report = (result: ActionResult<void>) => this.report(result);
    this.lists = new HeldListLoader(client, calls, ref.engineId, planLists, report);
    this.lists.follow((state) => {
      const project = state.session(ref)?.projectId;
      return project === undefined ? null : { projectId: project };
    });
    // The plan and the power follow the selection too: their loaders hear it as a change of the state.
    const following = alsoOn(client, this.selection);
    this.details = new HeldListLoader(following, calls, ref.engineId, planDetails, report);
    this.details.follow((state) => {
      const selected = this.compute(state).selected;
      return selected === undefined ? null : { planId: selected.id };
    });
    // The battery only matters to a launched plan: asked while one is shown.
    this.power = new HeldListLoader(following, calls, ref.engineId, enginePowers);
    this.power.follow((state) => {
      const selected = this.compute(state).selected;
      return selected !== undefined && holdsFolders(selected.status) ? ENGINE_POWER : null;
    });
  }

  dispose(): void {
    for (const stop of this.stops) stop();
    this.lists.dispose();
    this.details.dispose();
    this.power.dispose();
  }

  /** Whether the last load of the plans failed («Reintentar»). */
  get loadFailed(): ReadonlyState<boolean> {
    return this.lists.failed;
  }

  retryLoad(): void {
    const projectId = this.view.value.projectId;
    if (projectId !== undefined) void this.lists.retry({ projectId });
  }

  /** Shows `planId` (a card, the menu of closed plans). */
  select(planId: string): void {
    this.selection.set(planId);
  }

  dismissProblem(): void {
    this.problem.set(null);
  }

  /**
   * A control of the header. Launch and integrate are {@link busy} until the engine answers. A plan with changes no
   * review covers is integrated only with `acceptUnreviewed`: without it, it is asked for ({@link unreviewed}).
   */
  async control(planId: string, control: PlanControl, o: { readonly acceptUnreviewed?: boolean } = {}): Promise<ActionResult<unknown>> {
    const waits = control === "start" || control === "integrate";
    if (waits) this.busy.set({ planId, control });
    try {
      const result =
        control === "integrate"
          ? await this.calls.request(this.ref.engineId, RpcMethods.PlanIntegrate, o.acceptUnreviewed === true ? { planId, acceptUnreviewed: true } : { planId })
          : await this.calls.request(this.ref.engineId, controlMethod(control), { planId });
      if (control === "integrate") {
        const refused = result.kind === "failed" && result.error.error?.detail?.code === UNREVIEWED_REFUSAL;
        this.unreviewed.set(refused ? planId : null);
        if (refused) return result;
      }
      this.report(result, control === "start" ? this.blockingOverlap(planId) : undefined);
      return result;
    } finally {
      if (waits && this.busy.value?.planId === planId) this.busy.set(null);
    }
  }

  /** The person leaves the plan without integrating it. */
  dismissUnreviewed(): void {
    this.unreviewed.set(null);
  }

  archive(planId: string): Promise<ActionResult<unknown>> {
    return this.perform(RpcMethods.PlanArchive, { planId });
  }

  /** Deletes the plan; the tab then follows the open plan most in need of the user. */
  async delete(planId: string): Promise<ActionResult<unknown>> {
    const result = await this.perform(RpcMethods.PlanDelete, { planId });
    if (result.kind === "done" && this.selection.value === planId) this.selection.set(null);
    return result;
  }

  private async perform<P, R>(method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>> {
    const result = await this.calls.request(this.ref.engineId, method, params);
    this.report(result);
    return result;
  }

  private report(result: ActionResult<unknown>, blocking?: PlanFolderOverlap): void {
    const problem = actionProblem(result);
    if (problem === null) return;
    // A launch refused for its folders says which plan holds them, unless the engine said why itself.
    const explained = blocking !== undefined && problem.kind === "failed" && problem.code === "conflict" && problem.detail === undefined;
    this.problem.set(explained ? { problem, blocking } : { problem });
  }

  /** A plan that holds folders this one works in: it keeps it from launching. */
  private blockingOverlap(planId: string): PlanFolderOverlap | undefined {
    const detail = this.client.state.value.held(this.ref.engineId, planDetails, { planId });
    return detail?.overlaps.find((overlap) => holdsFolders(overlap.status));
  }

  private compute(state: ClientState): PlanView {
    const engine = state.engine(this.ref.engineId);
    const projectId = state.session(this.ref)?.projectId;
    const list = projectId === undefined ? undefined : state.held(this.ref.engineId, planLists, { projectId });
    const plans = list?.plans ?? [];
    const open = openByUrgency(plans);
    const closed = plans.filter((plan) => !isOpen(plan.status));
    const chosen = this.selection.value;
    const selected = plans.find((plan) => plan.id === chosen) ?? open[0] ?? plans[0];
    const details = new Map(
      plans.flatMap((plan): [string, PlanDetail][] => {
        const held = state.held(this.ref.engineId, planDetails, { planId: plan.id });
        return held === undefined || held.removed ? [] : [[plan.id, held]];
      }),
    );
    const power = state.held(this.ref.engineId, enginePowers, ENGINE_POWER);
    return {
      projectId,
      loaded: list !== undefined,
      plans,
      open,
      closed,
      selected,
      detail: selected === undefined ? undefined : details.get(selected.id),
      details,
      onBattery: power?.onBattery ?? false,
      connected: engine?.isConnected ?? false,
    };
  }
}


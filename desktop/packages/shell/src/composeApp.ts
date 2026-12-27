import { type EngineId, ProtocolRegistry, type ReadonlyState, StateValue } from "@koe/koewire-client";
import { HeldListRegistry } from "@koe/state";
import {
  type Feature,
  type MenuItem,
  type NotificationTarget,
  type OnboardingStep,
  type SessionTabId,
  SESSION_TABS,
  type SettingsCategory,
  SETTINGS_CATEGORIES,
  type SettingsSection,
  SLOT_IDS,
  type SlotContribution,
  type SlotId,
  type TabContribution,
  VIEW_IDS,
  type ViewId,
  type ViewOverride,
} from "./feature";

/** The app could not be composed: an id registered twice, or an id that does not exist. The message names it. */
export class CompositionError extends Error {
  override name = "CompositionError";
}

/**
 * Every registry of the app, built from its features by {@link composeApp}. Read-only: nothing is
 * registered after the app starts.
 */
export interface Composition {
  readonly features: readonly Feature[];
  /** Capabilities and device methods: `protocol.describe(client)` for every `hello`, `protocol.deviceRpc.answer`. */
  readonly protocol: ProtocolRegistry;
  readonly heldLists: HeldListRegistry;
  /** The registered tabs, in the order of {@link SESSION_TABS}. */
  readonly tabs: readonly TabContribution[];
  tab(id: SessionTabId): TabContribution | undefined;
  /** The contributions of a slot, in their order. */
  slot(id: SlotId): readonly SlotContribution[];
  view(id: ViewId): ViewOverride | undefined;
  /** Every section, by category (the Mac's order), then by its order. */
  readonly settingsSections: readonly SettingsSection[];
  /** The categories that have sections, in the Mac's order. */
  readonly settingsCategories: readonly SettingsCategory[];
  readonly onboardingSteps: readonly OnboardingStep[];
  notificationTarget(id: string): NotificationTarget | undefined;
  readonly notificationTargets: readonly NotificationTarget[];
  readonly helpMenu: readonly MenuItem[];
  /** The names of the engines the app's state does not list (`Feature.unlistedEngineNames`); none unless a feature gives them. */
  readonly unlistedEngineNames: ReadonlyState<ReadonlyMap<EngineId, string>>;
}

const NO_NAMES: ReadonlyState<ReadonlyMap<EngineId, string>> = new StateValue<ReadonlyMap<EngineId, string>>(new Map());


/** Notes each id of one registry with the feature that brought it; a second one is the error. */
class Ids {
  private readonly owners = new Map<string, string>();
  private readonly what: string;

  constructor(what: string) {
    this.what = what;
  }

  add(id: string, feature: string): void {
    const owner = this.owners.get(id);
    if (owner !== undefined) {
      throw new CompositionError(`${this.what} registered twice: ${id} (features ${owner} and ${feature})`);
    }
    this.owners.set(id, feature);
  }
}

function byOrder<T extends { readonly order: number }>(items: readonly T[]): T[] {
  // Stable: two with the same order stay as their features come.
  return [...items].sort((a, b) => a.order - b.order);
}

/**
 * Builds every registry from `features` (the list of `app/src/features.ts`, or a test's). It fails naming
 * the id when two features register the same thing: a feature id, a device method, a tab, the id of
 * a contribution within one slot, a view replaced twice, a Settings section, an onboarding step, a
 * notification target, a Help item or a kind of held list. The tests compose the app with this same function.
 */
export function composeApp(features: readonly Feature[]): Composition {
  const featureIds = new Ids("feature");
  for (const feature of features) featureIds.add(feature.id, feature.id);

  const methodIds = new Ids("device method");
  const listIds = new Ids("held list");
  const tabIds = new Ids("tab");
  const slotIds = new Map<SlotId, Ids>(SLOT_IDS.map((id) => [id, new Ids(`slot contribution in ${id}`)]));
  const viewIds = new Ids("view override");
  const sectionIds = new Ids("settings section");
  const stepIds = new Ids("onboarding step");
  const targetIds = new Ids("notification target");
  const menuIds = new Ids("help menu item");

  const tabs = new Map<SessionTabId, TabContribution>();
  const slots = new Map<SlotId, SlotContribution[]>();
  const views = new Map<ViewId, ViewOverride>();
  const sections: SettingsSection[] = [];
  const steps: OnboardingStep[] = [];
  const targets = new Map<string, NotificationTarget>();
  const menu: MenuItem[] = [];

  for (const feature of features) {
    const from = feature.id;
    for (const handler of feature.deviceMethods ?? []) methodIds.add(handler.method, from);
    for (const kind of feature.heldLists ?? []) listIds.add(kind.id, from);
    for (const tab of feature.tabs ?? []) {
      if (!SESSION_TABS.includes(tab.id)) throw new CompositionError(`unknown tab: ${String(tab.id)} (feature ${from})`);
      tabIds.add(tab.id, from);
      tabs.set(tab.id, tab);
    }
    for (const contribution of feature.slots ?? []) {
      const ids = slotIds.get(contribution.slot);
      if (ids === undefined) throw new CompositionError(`unknown slot: ${String(contribution.slot)} (feature ${from})`);
      ids.add(contribution.id, from);
      slots.set(contribution.slot, [...(slots.get(contribution.slot) ?? []), contribution]);
    }
    for (const override of feature.views ?? []) {
      if (!VIEW_IDS.includes(override.view)) throw new CompositionError(`unknown view: ${String(override.view)} (feature ${from})`);
      viewIds.add(override.view, from);
      views.set(override.view, override);
    }
    for (const section of feature.settingsSections ?? []) {
      if (!SETTINGS_CATEGORIES.includes(section.category)) {
        throw new CompositionError(`unknown settings category: ${String(section.category)} (section ${section.id}, feature ${from})`);
      }
      sectionIds.add(section.id, from);
      sections.push(section);
    }
    for (const step of feature.onboardingSteps ?? []) {
      stepIds.add(step.id, from);
      steps.push(step);
    }
    for (const target of feature.notificationTargets ?? []) {
      targetIds.add(target.id, from);
      targets.set(target.id, target);
    }
    for (const item of feature.helpMenu ?? []) {
      menuIds.add(item.id, from);
      menu.push(item);
    }
  }

  const protocol = new ProtocolRegistry(
    features.map((feature) => ({
      id: feature.id,
      ...(feature.capabilities === undefined ? {} : { capabilities: feature.capabilities }),
      ...(feature.deviceCapabilities === undefined ? {} : { deviceCapabilities: feature.deviceCapabilities }),
      ...(feature.deviceMethods === undefined ? {} : { deviceMethods: feature.deviceMethods }),
    })),
  );
  const heldLists = new HeldListRegistry(features.flatMap((feature) => feature.heldLists ?? []));

  const orderedSlots = new Map([...slots].map(([id, contributions]) => [id, Object.freeze(byOrder(contributions))] as const));
  const orderedSections = SETTINGS_CATEGORIES.flatMap((category) => byOrder(sections.filter((section) => section.category === category)));
  const none: readonly SlotContribution[] = Object.freeze([]);

  return Object.freeze<Composition>({
    features: Object.freeze([...features]),
    protocol,
    heldLists,
    tabs: Object.freeze(SESSION_TABS.flatMap((id) => tabs.get(id) ?? [])),
    tab: (id) => tabs.get(id),
    slot: (id) => orderedSlots.get(id) ?? none,
    view: (id) => views.get(id),
    settingsSections: Object.freeze(orderedSections),
    settingsCategories: Object.freeze(SETTINGS_CATEGORIES.filter((category) => sections.some((section) => section.category === category))),
    onboardingSteps: Object.freeze(byOrder(steps)),
    notificationTarget: (id) => targets.get(id),
    notificationTargets: Object.freeze([...targets.values()]),
    helpMenu: Object.freeze(byOrder(menu)),
    unlistedEngineNames: features.find((feature) => feature.unlistedEngineNames !== undefined)?.unlistedEngineNames ?? NO_NAMES,
  });
}

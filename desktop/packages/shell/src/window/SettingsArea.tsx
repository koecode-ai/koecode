import { type EngineId, OWN_ENGINE_ID } from "@koe/koewire-client";
import { useText } from "@koe/texts";
import { type ReactNode, useEffect } from "react";
import type { Composition } from "../composeApp";
import { SETTINGS_GROUPS, SETTINGS_CATEGORY_ICONS, SETTINGS_CATEGORY_TITLES, type SettingsCategory, type SettingsSection, settingsSectionIcon } from "../feature";
import { useApp, useClientState, useNavigation, useStateValue } from "../hooks";
import { enginePage, settingsSection } from "../navigation";
import { FormGroup, FormRow, FormSection } from "../ui/Form";
import { ListRow } from "../ui/ListRow";
import { Select } from "../ui/Select";
import { SettingsPage } from "../ui/SettingsPage";
import { SidebarFooter, engineName } from "./Sidebar";
import { ContributionGuard } from "./Slot";

/** The category `section` of the stack shows: itself if it has sections, or the first that has. */
export function shownCategory(composition: Composition, section: SettingsCategory): SettingsCategory {
  const categories = composition.settingsCategories;
  return categories.includes(section) ? section : (categories[0] ?? section);
}

/** The category shown: the stack's section, or the one its page belongs to. */
function useCategory(): SettingsCategory {
  const app = useApp();
  const navigation = useNavigation();
  return shownCategory(app.composition, settingsSection(navigation) ?? navigation.lastSection);
}

/**
 * The sidebar while in Settings: «Ajustes» as its header (the way back is the island's, window/SettingsIsland.tsx),
 * then the categories that have sections, in the Mac's order, each with its symbol
 * (apple/macOS/Views/Components/SettingsCategoryRow.swift). It is the root of Settings: choosing a category
 * changes the one shown in place, without stacking, and the page of an engine keeps its section marked.
 */
export function SettingsSidebar() {
  const app = useApp();
  const t = useText();
  const current = useCategory();
  return (
    <nav className="koe-sidebar" aria-label={t("settings")} data-settings-sidebar="">
      <header className="koe-sidebar-header" data-in-settings="true">
        <span className="koe-sidebar-title">{t("settings")}</span>
      </header>
      <div className="koe-sidebar-groups">
        {SETTINGS_GROUPS.map((group) => (
          <div className="koe-settings-group" key={group[0]}>
            {group.map((category) => app.composition.settingsCategories.includes(category) && (
              <ListRow
                key={category}
                icon={SETTINGS_CATEGORY_ICONS[category]}
                title={t(SETTINGS_CATEGORY_TITLES[category])}
                data-category={category}
                selected={category === current}
                onSelect={() => app.navigation.showSection(category)}
              />
            ))}
          </div>
        ))}
      </div>
      {/* The foot stays, as the Mac's: the devices and «Ajustes», highlighted here. */}
      <SidebarFooter />
    </nav>
  );
}

/** The engine the engine sections are about: the one picked, while it is still in the registry; otherwise the own one. */
function useSettingsEngine(): EngineId {
  const navigation = useNavigation();
  const state = useClientState();
  const picked = navigation.settingsEngineId ?? OWN_ENGINE_ID;
  return state.engine(picked) !== undefined ? picked : OWN_ENGINE_ID;
}

/** Settings share the chosen engine, including across Agents and MCP. */
function EnginePicker({ engineId }: { engineId: EngineId }) {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const hidden = useStateValue(app.hiddenEngines);
  const options = state.engines.map((engine) => ({
    value: engine.engineId,
    label: engine.isConnected ? engineName(engine, t) : `${engineName(engine, t)} · ${t("engine_offline")}`,
    disabled: !engine.isConnected,
  }));
  for (const engine of hidden) options.push({ value: engine.id, label: `${engine.name} · ${t("engines_state_needs_pro")}`, disabled: true });
  if (options.length < 2) return null;
  return (
    <Select
      data-settings-engine=""
      size="sm"
      icon="cpu"
      aria-label={t("settings_engine_picker")}
      title={t("settings_engine_picker")}
      options={options}
      value={engineId}
      onChange={(picked) => app.navigation.setSettingsEngine(picked === OWN_ENGINE_ID ? null : picked)}
    />
  );
}

/** A section: the header of a grouped form's section, its symbol and title, over what the section renders. */
function Section({ section, engineId }: { section: SettingsSection; engineId?: EngineId }) {
  const app = useApp();
  const t = useText();
  // A section named as its pane (Servidores MCP) does not say it again under the pane's header.
  const repeated = t(section.title) === t(SETTINGS_CATEGORY_TITLES[section.category]);
  return (
    <FormSection
      title={t(section.title)}
      icon={settingsSectionIcon(section)}
      headerHidden={section.titledGroups === true || repeated}
      data-section={section.id}
      data-scope={section.scope}
    >
      <ContributionGuard what={`settings:${section.id}`} log={app.log}>
        <SectionContent render={() => section.render(engineId === undefined ? {} : { engineId })} />
      </ContributionGuard>
    </FormSection>
  );
}

export function SettingsContent() {
  const app = useApp();
  const t = useText();
  const multiple = useClientState().engines.length + useStateValue(app.hiddenEngines).length > 1;
  const navigation = useNavigation();
  const category = useCategory();
  const engineId = useSettingsEngine();
  const sections = app.composition.settingsSections.filter((section) => section.category === category);
  const firstEngineSection = sections.find((section) => section.scope === "engine");

  // The engine picked left the registry: back to the default.
  const picked = navigation.settingsEngineId;
  useEffect(() => {
    if (picked !== null && picked !== engineId) app.navigation.setSettingsEngine(null);
  }, [app, picked, engineId]);

  // The sections in their order; the common picker heads the engine ones, just before the first of them.
  return (
    <main className="koe-window-settings" data-category={category} data-engine={firstEngineSection === undefined ? undefined : engineId}>
      <SettingsPage>
        {firstEngineSection && multiple && enginePage(navigation) === undefined && (
          <FormGroup title={t("engine")} icon="cpu">
            <FormRow label={t("settings_view_engine")}><EnginePicker engineId={engineId} /></FormRow>
          </FormGroup>
        )}
        {sections.map((section) =>
          section.scope === "engine" ? (
            <Section key={`${section.id}/${engineId}`} section={section} engineId={engineId} />
          ) : (
            <Section key={section.id} section={section} />
          ),
        )}
      </SettingsPage>
    </main>
  );
}

function SectionContent({ render }: { render: () => ReactNode }): ReactNode {
  return render();
}

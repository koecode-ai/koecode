/*
 * @koe/distribution: how the installed desktop app lives on Linux. Its crate (crates/koe-distribution) starts the
 * engine of this computer as a systemd user unit; this package says how it runs in Settings, restarts an older
 * engine into the one the app carries, talks to the crate for linger and the autostart entry, and follows the
 * app's updates (src/updates.ts, docs/updates.md). Its settings (updates, linger, starting with the system) go in
 * Settings by the registry, and «Guía de KoeCode», «Novedades», «Acerca de», «Licencias» and «Buscar
 * actualizaciones…» in the Help menu, with the guide's pages (guide/) and the release notes (whatsnew/). The
 * third-party license list «Licencias» shows is licenses/third-party-licenses.json, which scripts/licenses.ts writes
 * with the copyright file of the packages; the packaging files (the .desktop entry, that copyright file) are in
 * linux/.
 */
import type { ConnectionLogger } from "@koe/koewire-client";
import {
  type AppContext,
  type Feature,
  GUIDE_TARGET_ID,
  FormGroup,
  FormRow,
  IconButton,
  type NotificationTarget,
  type MenuItem,
  OWN_ENGINE_SECTION_ID,
  SHELL_STORE_ID,
  type SettingsSection,
  WELCOME_COMPLETED_KEY,
  slot,
  useAppContext,
} from "@koe/shell";
import type { DesktopOs } from "@koe/state";
import { openUrl } from "@koe/platform";
import { useText, useTexts } from "@koe/texts";
import { mountDistributionDialogs, openGuideAt, showDialog } from "./dialogs";
import { homeGuideLinksSlot, homeVoiceSlot } from "./HomeGuide";
import { Distribution } from "./distribution";
import { isGuidePage } from "./guide";
import { restartOlderOwnEngine } from "./engineRestart";
import { EngineServiceSection } from "./EngineServiceSection";
import { sleepPreventionOf } from "./sleepPrevention";
import { SystemSection } from "./SystemSections";
import { UpdatesSection } from "./UpdatesSection";
import { autoUpdateCheck, updateFlow } from "./updates";
import { presentLatest, presentReleases, presentWhatsNewAtLaunch } from "./whatsNew";
import "./distribution.css";

export {
  type Autostart,
  type Change,
  DISTRIBUTION_PLUGIN,
  Distribution,
  type DistributionApi,
  type DistributionIpc,
  ENGINE_SERVICE_EVENT,
  type EngineMode,
  type EngineService,
  type Linger,
  type LingerUnavailable,
  type ProcessReason,
  TauriDistribution,
  type UnitChange,
  autostartOf,
  engineServiceOf,
  lingerOf,
} from "./distribution";
export { compareVersions, isEngineOlderThan } from "./engineVersions";
export {
  GUIDE_KOE,
  GUIDE_LANGUAGES,
  GUIDE_PAGES,
  GUIDE_QUICKSTART,
  GUIDE_VOICE,
  type GuideEntry,
  type GuideIllustration,
  type GuidePage,
  type GuideSection,
  guideEntry,
  guideIllustration,
  guideLanguage,
  guideLinkTarget,
  guidePage,
  guidePageBody,
  guideSections,
  isGuidePage,
  selectGuidePage,
} from "./guide";
export { GuideView, WhatsNewView } from "./GuideView";
export {
  MAX_RELEASES_SHOWN,
  WHATS_NEW_RELEASES,
  WHATS_NEW_SEEN_KEY,
  type WhatsNewRelease,
  type WhatsNewShown,
  latestRelease,
  presentLatest,
  presentReleases,
  presentWhatsNewAtLaunch,
  releaseNotes,
  releasesOf,
  releasesToShow,
  whatsNewShown,
} from "./whatsNew";
export { restartOlderOwnEngine } from "./engineRestart";
export { EngineServiceSection } from "./EngineServiceSection";
export {
  AboutView,
  type AboutViewProps,
  type DistributionDialog,
  DistributionDialogs,
  distributionDialog,
  mountDistributionDialogs,
  openGuideAt,
  showDialog,
} from "./dialogs";
export { type LicenseEntry, type LicenseList, type LicenseLoader, type LicenseOrigin, type LicenseText, loadLicenses } from "./licenses";
export { LicensesView, type LicensesViewProps } from "./LicensesView";
export { KeepEngineToggle, StartAtLoginSection } from "./SystemSections";
export { type SystemSetting, useSystemSetting } from "./systemSetting";
export { UpdatesSection, type UpdatesSectionProps, VersionFacts, useAppVersion } from "./UpdatesSection";
export {
  AUTO_UPDATE_CHECK_KEY,
  type CheckOutcome,
  type InstallOutcome,
  TauriUpdater,
  UPDATE_PROGRESS_EVENT,
  type UpdateError,
  UpdateFlow,
  type UpdateProgress,
  type UpdaterApi,
  Updates,
  type UpdatesOff,
  type UpdatesStatus,
  type UpdateState,
  autoUpdateCheck,
  checkOutcomeOf,
  installOutcomeOf,
  setAutoUpdateCheck,
  updateFlow,
  updateProgressOf,
  updateStateText,
  updatesStatusOf,
} from "./updates";

/** The id of «Cómo funciona el motor» on the own engine's page, right after {@link OWN_ENGINE_SECTION_ID}. */
export const ENGINE_SERVICE_SECTION_ID = "distribution.engine-service";

/** The id of the section «Actualizaciones» in Settings › Help. */
export const UPDATES_SECTION_ID = "distribution.updates";

/** The id of the section «Iniciar con el sistema» in Settings › General. */
export const START_AT_LOGIN_SECTION_ID = "distribution.start-at-login";

/** The feature's id, and its store's (where «Buscar actualizaciones automáticamente» is kept). */
export const DISTRIBUTION_FEATURE_ID = "distribution";

/** «Actualizaciones» with the feature's store. */
function AppUpdatesSection() {
  const app = useAppContext();
  return <UpdatesSection store={app.store(DISTRIBUTION_FEATURE_ID)} />;
}

const settingsSections: readonly SettingsSection[] = [
  {
    id: START_AT_LOGIN_SECTION_ID,
    category: "general",
    order: 100,
    // The Mac's System group of General (apple/macOS/Views/Settings/GeneralSettingsView.swift): «Iniciar con el
    // sistema» and «Evitar el reposo».
    title: "system",
    icon: "desktopcomputer",
    scope: "app",
    render: () => <SystemSection />,
  },
  {
    id: UPDATES_SECTION_ID,
    category: "help",
    order: 200,
    title: "app_name",
    icon: "info.circle",
    scope: "app",
    render: () => <AppUpdatesSection />,
  },
  {
    id: "distribution.help",
    category: "help",
    order: 300,
    title: "help",
    icon: "questionmark.circle",
    scope: "app",
    render: () => <HelpLinks />,
  },
];

/** «Guía de KoeCode»: F1, and ⌘? on macOS (the Mac's). */
export function guideShortcut(os: DesktopOs) {
  return os === "macos"
    ? { accelerator: "Cmd+Shift+/", shortcut: { key: "?", ctrl: false, meta: true, shift: true } }
    : { accelerator: "F1", shortcut: { key: "f1", ctrl: false, meta: false, shift: false } };
}

/** Opens the guide where it was left (its first page the first time). */
export function openGuide(): void {
  showDialog("guide");
}

/** Help › What's new: the current version's notes, or the latest's. */
async function openWhatsNew(): Promise<void> {
  const status = await updateFlow().load().catch(() => null);
  presentLatest(status?.version ?? null);
  showDialog("whats_new");
}

/** «The guide on a page» (its data, the page's id): the project screens' «?» (`ScreenHeader`). */
const guideTarget: NotificationTarget = {
  id: GUIDE_TARGET_ID,
  exists: (page) => isGuidePage(page),
  open: (page) => {
    if (!isGuidePage(page)) return false;
    openGuideAt(page);
    return true;
  },
};

/** The «?» at the foot of the session's tab rail, which opens the guide (the Mac's). */
function GuideButton() {
  const t = useText();
  return <IconButton icon="questionmark.circle" label={t("guide_open_help")} data-action="open-guide" onClick={openGuide} />;
}

/**
 * At the app's start, the notes of the versions since the last one seen, once (never on a fresh install: nothing
 * says the welcome was completed).
 */
async function showWhatsNewAtLaunch(app: AppContext): Promise<void> {
  const status = await updateFlow().load().catch(() => null);
  const fresh = app.store(SHELL_STORE_ID).get<boolean>(WELCOME_COMPLETED_KEY) !== true;
  presentWhatsNewAtLaunch(app.store(DISTRIBUTION_FEATURE_ID), status?.version ?? null, fresh, (releases) => {
    presentReleases(releases);
    showDialog("whats_new");
  });
}

function HelpLinks() {
  const { t, language } = useTexts();
  const policy = language === "es" ? "https://koecode.ai/privacy-es" : "https://koecode.ai/privacy-en";
  return (
    <FormGroup>
      <FormRow data-action="open-guide" onNavigate={openGuide} label={t("guide_open")} />
      <FormRow data-action="open-news" onNavigate={() => void openWhatsNew()} label={t("whats_new_title")} />
      <FormRow data-action="open-licenses" onNavigate={() => showDialog("licenses")} label={t("settings_licenses")} />
      <FormRow data-action="open-privacy" onNavigate={() => void openUrl(policy).catch(() => {})} label={t("settings_privacy_policy")} />
    </FormGroup>
  );
}

const helpMenu: readonly MenuItem[] = [
  { id: "distribution.guide", order: 1, title: "guide_title", mainMenu: "help", icon: "book", shortcut: guideShortcut, run: openGuide },
  { id: "distribution.whats-new", order: 2, title: "whats_new_menu", mainMenu: "app", icon: "sparkles", run: () => void openWhatsNew() },
  // «Acerca de» last in the main menu, as GNOME's; the licenses are a button of its dialog there.
  { id: "distribution.about", order: 40, title: "help_about", mainMenu: "app", icon: "info.circle", run: () => showDialog("about") },
  { id: "distribution.licenses", order: 50, title: "settings_licenses", run: () => showDialog("licenses") },
  {
    id: "distribution.check-updates",
    order: 30,
    title: "help_check_updates",
    mainMenu: "app",
    icon: "arrow.down.circle",
    // Settings › help shows what the check finds.
    run: (app) => {
      app.navigate({ kind: "settings", category: "help" });
      void updateFlow().check();
    },
  },
];

/** The feature of the distribution: one line in `app/src/features.ts`. */
export const distributionFeature: Feature = {
  id: DISTRIBUTION_FEATURE_ID,
  settingsSections,
  helpMenu,
  notificationTargets: [guideTarget],
  slots: [
    // How the engine of this computer runs, on its page in Settings › Engines, after the shell's «Este equipo».
    slot("settings.ownEngine", { id: ENGINE_SERVICE_SECTION_ID, order: 20, render: () => <EngineServiceSection /> }),
    slot("session.railFooter", { id: "guide", order: 100, render: () => <GuideButton /> }),
    // The empty home's voice card and, under its cards, the guide's links.
    homeVoiceSlot,
    homeGuideLinksSlot,
  ],
  start: (app) => {
    const log: ConnectionLogger = (event, fields) => console.info(`[koe] ${event}`, fields ?? {});
    const stopRestart = restartOlderOwnEngine(app, () => Distribution.current.bundledEngineVersion(), log);
    const unmountDialogs = mountDistributionDialogs(app);
    void showWhatsNewAtLaunch(app);
    // Looks for a new version once at the start, when «Buscar actualizaciones automáticamente» is on.
    const updates = updateFlow(log);
    updates.mayClose = () => app.unsaved.mayClose();
    void updates.start(autoUpdateCheck(app.store(DISTRIBUTION_FEATURE_ID)));
    void sleepPreventionOf(app).apply();
    return () => {
      unmountDialogs();
      stopRestart();
    };
  },
};

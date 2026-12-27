/*
 * @koe/shell: the window of the desktop app and every extension point of the interface.
 * A feature plugs in with one `Feature`; `composeApp` builds the registries; `App` + `<AppProvider>` +
 * `<Window/>` are the app. No other package draws the window's frame.
 */
// Imported only to give `MenuItem` its two meanings below.
import type { MenuItem as HelpMenuItem } from "./feature";
import { MenuItem as MenuItemComponent } from "./ui/Menu";

export {
  type EngineSupervisor,
  type OwnEngineError,
  type OwnEngineStatus,
  SUPERVISOR_PLUGIN,
  SUPERVISOR_STATUS_EVENT,
  type SupervisorIpc,
  TauriEngineSupervisor,
  ownEngineStatus,
} from "./ownEngine";
export { ENGINE_STOP_TIMEOUT_MS, QUIT_CHOICE_TEXTS, type QuitChoice, type QuitOptions, type QuitResult, quit, quitAndStopSessions, quitChoices, quitWith } from "./quit";
export {
  type AppContext,
  type AppNotification,
  type AppNotificationAction,
  type Feature,
  type FeatureStore,
  type NavTarget,
  type NotificationPermission,
  type NotificationTarget,
  type Notifications,
  type OnboardingStep,
  GUIDE_TARGET_ID,
  OPEN_FILE_TARGET_ID,
  type OpenFileTargetData,
  PLAN_TARGET_ID,
  type PlanTargetData,
  PROJECT_TABS,
  SESSION_TABS,
  SETTINGS_CATEGORIES,
  SETTINGS_CATEGORY_GUIDE_PAGES,
  SETTINGS_CATEGORY_ICONS,
  SETTINGS_CATEGORY_TITLES,
  SLOT_IDS,
  type SessionTabId,
  type SettingsCategory,
  type SettingsSection,
  settingsSectionIcon,
  type SlotContext,
  type SlotContexts,
  type SlotContribution,
  type SlotId,
  type StoredValue,
  type TabBadge,
  type TabContribution,
  type TextKey,
  VIEW_IDS,
  type ViewId,
  type ViewOverride,
  type ViewProps,
  isSessionTabId,
  slot,
  viewOverride,
} from "./feature";
export { type Composition, CompositionError, composeApp } from "./composeApp";
export { OWN_ENGINE_SECTION_ID, coreFeature } from "./core";
export { type AppFiles, FeatureStores, MemoryFiles, featureStorePath, memoryStores } from "./featureStore";
export { type PanelGesture, type PanelDropOffer, type PanelDropPlace, type PanelNews, drawnPanels, focusedTab, hiddenTabs, otherPanelTabs, panelDropOffer, panelGesture, panelNews } from "./panelGestures";
export {
  CLOSE_PANEL_TEXT,
  PANEL_COMMANDS,
  type PanelCommand,
  type PanelCommandId,
  type RailMenuAction, type RailMenuEntry, type RailSubmenu,
  type SessionPanels,
  canSplitFocused,
  changesPanels,
  firstTabOffScreen,
  panelCommandGesture,
  panelCommandOf,
  railMenu,
} from "./panelCommands";
export { type IslandTabAction, type PanelIsland, hasIslandCapsule, islandTabActions, panelIsland } from "./panelIsland";
export {
  AGENT_ALONE,
  PANEL_LAYOUT_VERSION,
  type PanelAxis,
  type PanelDirection,
  type PanelDropTarget,
  type PanelDropZone,
  type PanelEdge,
  type PanelLayout,
  type PanelLeaf,
  type PanelLeafFrame,
  type PanelLeafId,
  type PanelNode,
  type PanelRect,
  type PanelSplit,
  type PanelSplitPath,
  closeLeaf,
  decodePanelLayout,
  encodePanelLayout,
  focusLeaf,
  joinTab,
  leafIdContaining,
  moveFocus,
  normalizePanels,
  panelDropTarget,
  panelDropTargetAmong,
  panelFractions,
  panelFrames,
  panelLayoutFromJSON,
  panelLayoutToJSON,
  panelLeaf,
  panelLeaves,
  PANEL_ROOT_EDGE_WIDTH,
  panelRootEdge,
  placeWebPage,
  readPanelLayout,
  resolvePanels,
  showTab,
  splitRoot,
  splitTab,
} from "./panelLayout";
export {
  PANEL_DIVIDER_STEP,
  PANEL_DIVIDER_THICKNESS,
  type PanelPlacement,
  type PanelSize,
  type PlacedLeaf,
  type PlacedSplit,
  canSplit,
  canSplitFrame,
  canSplitRoot,
  dividerKeyShares,
  dividerRange,
  draggedShares,
  isCompact,
  isLaidOut,
  layoutMinimum,
  nodeMinimum,
  panelPlacement,
  shownShares,
  splitPathKey,
  splitRoom,
  steppedShares,
  tabMinimum,
} from "./panelMinimums";
export { DEFAULT_SIDEBAR_WIDTH, Navigation, type NavigationState, type OpenProject, type SettingsEntry, enginePage, inSettings, settingsSection, SHELL_STORE_ID, SIDEBAR_LIST_VIEWS, SIDEBAR_WIDTH_RANGE, type SidebarListView } from "./navigation";
export { App, type AppOptions, NO_NOTIFICATIONS, WELCOME_COMPLETED_KEY } from "./app";
export {
  type EngineTextCatalog,
  EngineTextRenderer,
  GENERATED_ENGINE_TEXTS,
  type TemplateSegment,
  engineText,
  textOf,
  useEngineText,
} from "./engineText";
export {
  AppProvider,
  useApp,
  useAppIfAny,
  useAppContext,
  useCanCall,
  useClientState,
  useComposition,
  useEngine,
  useHeldList,
  useNavigation,
  useSession,
  useSessionBell,
  useStateValue,
} from "./hooks";
export { FileIcon, type FileIconProps, fileIconUrl } from "./icons/FileIcon";
export { BUNDLED_FILE_ICONS, DEFAULT_FILE_ICON, FILE_ICONS_PATH, ICON_BY_EXTENSION, ICON_BY_FILENAME, fileIconName } from "./icons/fileIconTables";
export { ICON_STROKE, Icon, type IconProps, type IconWeight } from "./icons/Icon";
export { type IconName, type SymbolName, resolveSymbol } from "./icons/symbols";
export { type IconSource, type ImageIcon, SourceIcon, type SourceIconProps, iconKey } from "./icons/IconSource";
// The shared controls (`ui/`): buttons, fields, choices, status and notices, drawn only with the theme's tokens.
export { type ControlSize, type SystemColor, TONE_COLORS, type Tint, type Tone, tintValue } from "./ui/types";
export { BUTTON_ICON_SIZE, Button, type ButtonProps, type ButtonSize, type ButtonVariant } from "./ui/Button";
export { ICON_BUTTON_ICON_SIZE, IconButton, type IconButtonProps } from "./ui/IconButton";
export { TextField, type TextFieldProps, type TextFieldType } from "./ui/TextField";
export { TextArea, type TextAreaProps } from "./ui/TextArea";
export { SELECT_CHEVRON_SIZE, Select, type SelectOption, type SelectProps } from "./ui/Select";
export { Switch, type SwitchProps } from "./ui/Switch";
export { CHECKBOX_MARK_SIZE, Checkbox, type CheckboxProps } from "./ui/Checkbox";
export { SEGMENTED_ICON_SIZE, type SegmentAttributes, Segmented, type SegmentedItem, type SegmentedProps } from "./ui/Segmented";
export { Progress, type ProgressProps } from "./ui/Progress";
export { Spinner, type SpinnerProps } from "./ui/Spinner";
export { BADGE_MAX, Badge, type BadgePlacement, type BadgeProps, badgeLabel, badgeText } from "./ui/Badge";
export { PILL_ICON_SIZE, Pill, type PillProps } from "./ui/Pill";
export { STATUS_DOT_COLORS, StatusDot, type StatusDotProps, type StatusDotState } from "./ui/StatusDot";
export { NOTICE_ICONS, NOTICE_ICON_SIZE, Notice, type NoticeProps, type NoticeTone } from "./ui/Notice";
export { EMPTY_STATE_SYMBOL_SIZE, EmptyState, type EmptyStateProps, type EmptyStateSize } from "./ui/EmptyState";
// The structure primitives (`ui/`): rows, panel headers, bars, tabs, dialogs, menus, popovers and forms.
export { LIST_ROW_ICON_SIZE, LIST_ROW_SELECTABLE_ROLES, ListRow, type ListRowDensity, type ListRowProps } from "./ui/ListRow";
export { PANEL_HEADER_ICON_SIZE, PanelHeader, type PanelHeaderProps } from "./ui/PanelHeader";
export { Toolbar, type ToolbarProps, ToolbarSeparator, type ToolbarSeparatorProps } from "./ui/Toolbar";
export { StatusBar, type StatusBarProps, type StatusBarSize } from "./ui/StatusBar";
export { DragRegion, type DragRegionProps } from "./ui/DragRegion";
export { type ContextMenuPoint, contextMenuPointOf, isContextMenuKey } from "./ui/roving";
export {
  type ContextMenuEntry,
  type ContextMenuHandlers,
  ContextMenuHost,
  ContextMenuStore,
  FakeContextMenu,
  type ShownContextMenu,
  contextMenuItems,
  openContextMenu,
  useContextMenu,
  useOpenContextMenu,
} from "./contextMenu";
export { editMenuFor, installContextMenuGuard, useContextMenuGuard, useFrameContextMenuGuard } from "./contextMenuGuard";
export { TAB_RAIL_ICON_SIZE, TabRail, type TabRailItem, type TabRailItemState, type TabRailProps } from "./ui/TabRail";
export { useSlidingRow } from "./ui/slidingRow";
export { TAB_STRIP_CLOSE_ICON_SIZE, TabStrip, type TabStripItem, type TabStripProps, type TabStripSize } from "./ui/TabStrip";
export { Dialog, type DialogCancelAction, type DialogCancelPlacement, type DialogPrimaryAction, type DialogProps } from "./ui/Dialog";
export { MENU_ICON_SIZE, Menu, type MenuAnchor, type MenuItemProps, type MenuProps, MenuSeparator, MenuSubmenu, type MenuSubmenuProps } from "./ui/Menu";
/**
 * `MenuItem` names two things that existed apart: as a value, the item component of `Menu`; as a type, an entry of
 * the app's Help menu (`Feature.helpMenu`), also exported as `HelpMenuItem`. The component's props are `MenuItemProps`.
 */
export const MenuItem = MenuItemComponent;
export type MenuItem = HelpMenuItem;
export type { HelpMenuItem };
export { Popover, type PopoverPlacement, type PopoverProps } from "./ui/Popover";
// The open dialogs, menus and popovers and what they cover: a native view over the web content hides under them.
export { type OverlayArea, type OverlayBounds, type OverlayHandle, overlaysCover, registerOverlay, subscribeOverlays } from "./ui/overlayRegistry";
export {
  DRAG_THRESHOLD,
  DragAndDrop,
  type DragAndDropProps,
  DragItem,
  type DragItemProps,
  DropZone,
  type DropZoneProps,
  type DropZoneTarget,
  type DragPoint,
  useDragPointer,
  useDropZone,
  type DropResult,
} from "./ui/DragAndDrop";
export { SettingsPage, type SettingsPageProps } from "./ui/SettingsPage";
export {
  KOE_FOX_AT_REST,
  KOE_FOX_BEATS,
  KOE_FOX_COLUMNS,
  KOE_FOX_PALETTE,
  KOE_FOX_WAVE,
  KOE_PIXEL_ART,
  KoeFootprintMark,
  KoeFox,
  type KoeFoxPose,
  type KoeFoxWaveFrame,
  koeFoxCellSize,
  koeFoxGrid,
  koeFoxRows,
  koeFoxWaveCells,
  startKoeFoxLife,
  useKoeFoxCellSize,
} from "./ui/KoeFox";
export { KOE_APP_TILE_SIZE, KoeAppTile } from "./ui/KoeAppTile";
export {
  ONBOARDING_SYMBOL_SIZE,
  OnboardingBar,
  type OnboardingBarProps,
  type OnboardingDirection,
  OnboardingFrame,
  type OnboardingFrameProps,
  OnboardingPage,
  type OnboardingPageInset,
  type OnboardingPageProps,
} from "./ui/Onboarding";
export {
  FORM_GROUP_ICON_SIZE,
  FormFooter,
  type FormFooterProps,
  FormGroup,
  type FormGroupProps,
  FormDisclosure,
  type FormDisclosureProps,
  FormHeader,
  type FormHeaderProps,
  FormRow,
  type FormRowProps,
  FormSection,
  type FormSectionProps,
} from "./ui/Form";
export {
  APP_NAME,
  type AppShortcut,
  KEYBOARD_SHORTCUTS_SHORTCUT,
  MAIN_MENU_KEY,
  type MainMenuEntry,
  type MenuBackend,
  type MenuEntry,
  type MenuGroup,
  QUIT_SHORTCUT,
  SETTINGS_SHORTCUT,
  hasMainMenu,
  installMenu,
  mainMenuModel,
  menuModel,
  tauriMenuBackend,
} from "./menu";
export { EDIT_KEYS, type ShortcutGroup, type ShortcutRow, keyboardShortcutGroups } from "./keyboardShortcuts";
export { KeyboardShortcutsDialog, MainMenuButton, keysOf } from "./window/MainMenu";
export { type CloseRequest, REPEAT_GUARD_MS, type Shortcut, type WindowAction, WINDOW_ACTIONS, WindowActions, adjacentSession, nextNeedingYou, shortcutLabel, shortcutMatches, sidebarSessionOrder, windowActionOf, windowShortcut } from "./windowActions";
export {
  TRAY_NEEDS_YOU,
  TRAY_OPEN,
  TRAY_QUIT,
  type TrayBackend,
  type TrayEntry,
  type TrayMenu,
  installTray,
  trayModel,
  trayNeedsYouId,
} from "./tray";
export { ContributionGuard, ReplaceableView, Slot } from "./window/Slot";
export { ScreenHeader, type ScreenHeaderProps } from "./window/ScreenHeader";
export { Separator, type SeparatorProps, SplitPanes, type SplitPanesProps } from "./window/Separator";
export {
  type ByteFiles,
  MemoryByteFiles,
  PROJECT_IMAGES_FOLDER,
  type ProjectImageFetch,
  ProjectImages,
  type ProjectImagesOptions,
  pngDataUrl,
} from "./projectImages";
export {
  DEFAULT_PROJECT_SYMBOL,
  PROJECT_ICONS,
  PROJECT_SYMBOLS,
  ProjectBadge,
  type ProjectBadgeData,
  ProjectBadgeIcon,
  ProjectMonogram,
  ProjectSymbol,
  projectIconName,
  SYSTEM_COLORS,
  badgeColor,
  isEmoji,
} from "./window/ProjectBadge";
export { OwnEngineSection, OwnEngineStatusRow, ownEngineStatusText, useOwnEngineStatus } from "./window/OwnEngineSection";
export { Welcome } from "./window/Welcome";
export { ENGINE_COLORS, type EngineColorName, engineTint, isEngineColor } from "./engineColor";
export {
  EngineGroupBody,
  PROJECT_HEADER_ICON_SIZE,
  SIDEBAR_ROW,
  SessionBell,
  SessionGroupTitle,
  SessionRow,
  Sidebar,
  SidebarHeader,
  engineName,
  engineStatusLabel,
  engineStatusText,
  engineSymbol,
  footEngine,
} from "./window/Sidebar";
export { SIDEBAR_LIST_TITLES, SidebarListSelector, sidebarListSymbol } from "./window/SidebarListSelector";
export { MINIMAL_AGENT_TAB, PANEL_VIEW_MOVED, SessionView, sessionPhaseText, visibleTabs } from "./window/SessionView";
export { SessionTitleContent, SessionTitleSession } from "./window/SessionHeader";
export { SettingsContent, SettingsSidebar } from "./window/SettingsArea";
export { APP_NOT_READY, AppDeviceMethods } from "./deviceMethods";
export { type ProblemTexts, actionProblemText } from "./actionProblemText";
export { QuitDialog } from "./window/QuitDialog";
export { UnsavedDialog } from "./window/UnsavedDialog";
export { type UnsavedFile, UnsavedFiles } from "./unsaved";
export { type WindowClosing, installCloseQuestion } from "./closing";
export { Window } from "./window/Window";
export {
  type ResizeEdge,
  SQUARE_CORNERS,
  SYSTEM_WINDOW_CHROME,
  type WindowButtonKind,
  type WindowChrome,
  type WindowControls,
  type WindowCornerSource,
  type WindowEffectKind,
  type WindowFrameState,
  inertWindowControls,
  tauriWindowControls,
} from "./window/chrome";
export {
  NOTIFICATION_DEFAULTS,
  NOTIFICATIONS_STORE_ID,
  NO_NOTIFICATION_SOUND,
  NOTIFICATION_SOUNDS,
  NotificationPreferences,
  type NotificationPreferencesValue,
  type NotificationSound,
  SYSTEM_NOTIFICATION_SOUND,
  notificationPreferencesOf,
} from "./notificationPreferences";
export { onePerApp, StoredPreferences } from "./storedPreferences";
export { SESSION_ORDER_STORE_ID, SHELL_STORE_IDS, ManualOrders, userOrdersOf } from "./userOrder";
export { NOTIFICATIONS_SECTION_ID, NotificationsSection, TEST_NOTIFICATION_ID } from "./window/NotificationsSection";
export { formatBytes } from "./formatBytes";
export { HOME_ART, HOME_ART_SIZE, HomeArt, type HomeArtName, HomeCard, type HomeCardAction, type HomeCardProps, HomeTextSymbol, HomeView } from "./window/Home";
export { type NoSessionPlaceholder, noSessionPlaceholder } from "./window/noSessionPlaceholder";
export { PanelFocused, mayTakeFocus } from "./focus";
export { type ModelOption, ModelSelect, type ModelSelectProps, effortName, isModelAlias, modelName, modelSelectOptions } from "./ui/ModelSelect";

export { connectionLabel } from "./connectionLabel";
export { CodeInput, type CodeInputProps } from "./ui/CodeInput";

/**
 * The icons of the window, named as the Mac names them: SF Symbols, drawn here with Lucide (WebKitGTK has no SF
 * Symbols). Each key is the SF Symbol name the Mac uses for the same thing; its value is the closest Lucide glyph.
 *
 * Where the names come from:
 *
 * - session tabs: `apple/Shared/Models/SessionTab.swift`;
 * - chat tools: `apple/Shared/Utilities/ToolHelper.swift` (MCP tools are `powerplug`, any other `wrench`);
 * - settings categories: `apple/Shared/Models/SettingsCategory.swift`;
 * - the common symbols of lists, bars, menus and notices.
 *
 * A screen that needs another symbol adds one entry here (SF name → Lucide glyph), never a local SVG set. When no
 * Lucide glyph matches well, the closest one goes in and the SF name stays, so it can be swapped later without
 * touching any caller.
 */
import {
  AppWindow,
  Archive,
  Menu as MenuLines,
  Gift,
  CircleStar,
  Keyboard,
  TabletSmartphone,
  Tablet,
  Brain,
  ArrowLeftRight,
  ArrowUp,
  BadgeCheck,
  BatteryMedium,
  HardDrive,
  BellDot,
  BookOpen,
  BookText,
  CircleAlert,
  CircleDashed,
  CircleArrowDown,
  Columns3,
  CalendarRange,
  Check,
  SkipForward,
  Forward,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ChevronUp,
  ChevronsUpDown,
  Circle,
  CircleArrowOutDownLeft,
  CircleArrowOutUpRight,
  CircleCheck,
  CircleCheckBig,
  CircleDot,
  CirclePlus,
  CircleEllipsis,
  CircleStop,
  CircleMinus,
  CircleQuestionMark,
  CircleX,
  ClipboardCopy,
  ClipboardList,
  Clock,
  CodeXml,
  Compass,
  Columns2,
  Cog,
  Contrast,
  Copy,
  Cpu,
  Ellipsis,
  Eye,
  EyeOff,
  File,
  FileArchive,
  FilePen,
  FilePlus,
  FileSearch,
  FileText,
  Flag,
  FlagOff,
  Folder,
  FolderPlus,
  Inbox,
  FolderSearch,
  GitMerge,
  Hammer,
  Grid2x2,
  Globe,
  Hand,
  History,
  Hourglass,
  ImageIcon,
  Info,
  LaptopMinimal,
  Layers,
  LibraryBig,
  Link,
  ListChecks,
  RefreshCw,
  ListOrdered,
  ListPlus,
  Lock,
  CircleUser,
  MessageCircleQuestionMark,
  MessageSquare,
  MessagesSquare,
  MicAudioLines,
  Mic,
  MicOff,
  Minus,
  Monitor,
  Moon,
  NotepadText,
  OctagonAlert,
  OctagonX,
  Paintbrush,
  Palette,
  PanelBottom,
  PanelLeft,
  PanelRight,
  PanelTop,
  PawPrint,
  Pencil,
  Play,
  Plug,
  Unplug, Link2Off, CircleArrowUp,
  Plus,
  Puzzle,
  QrCode,
  RotateCcw,
  RotateCw,
  Save,
  ScanSearch,
  Search,
  Server,
  Settings,
  ShieldAlert,
  ShieldCheck,
  Smartphone,
  Sparkles,
  Square,
  StickyNote,
  SquareArrowOutUpRight,
  SquareArrowRight,
  SquareDashed,
  SquarePlay,
  SquareTerminal,
  Terminal,
  Star,
  Sun,
  Tag,
  TextSearch,
  Trash,
  TriangleExclamationPoint,
  Undo2,
  CornerLeftUp,
  Users,
  Waypoints,
  Wifi,
  Wrench,
  ChartNoAxesColumnIncreasing,
  Gauge,
  X,
  ZoomIn,
  ZoomOut,
  createLucideIcon,
  type LucideIcon,
  Zap,
  CirclePause,
  CirclePlay,
  Pause,
  List,
  Power,
  Scissors,
  SlidersHorizontal,
  TextSelect,
  FileSymlink,
  Trash2,
} from "lucide-react";

/** One element of a glyph: an SVG tag and its attributes, as Lucide describes its icons on a 24 × 24 grid. */
type GlyphNode = readonly [tag: "path" | "rect" | "circle", attributes: Readonly<Record<string, string | Readonly<Record<string, string>>>>];

/**
 * The class of a mark cut out of a filled shape (the check of `checkmark.circle.fill`): the base sheet strokes it in
 * the colour behind the icon, as the Mac's symbol shows the background through the cut.
 */
export const ICON_KNOCKOUT_CLASS = "koe-icon-knockout";

/** A glyph of the map built from Lucide's paths, for SF Symbols Lucide has no single icon for. */
function glyph(name: string, nodes: readonly GlyphNode[]): LucideIcon {
  return createLucideIcon(
    name,
    nodes.map(([tag, attributes], index) => [tag, { ...attributes, key: `${name}-${index}` }] as [string, Record<string, string>]),
  );
}

/** Lucide's paths of the glyphs the composed symbols reuse. */
const MIC_BODY: GlyphNode = ["rect", { x: "9", y: "2", width: "6", height: "13", rx: "3" }];
const MIC_STAND: readonly GlyphNode[] = [
  ["path", { d: "M19 10v2a7 7 0 0 1-14 0v-2", fill: "none" }],
  ["path", { d: "M12 19v3" }],
];
const SPEAKER_BODY: GlyphNode = [
  "path",
  { d: "M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z" },
];
const SPEAKER_WAVES: readonly GlyphNode[] = [
  ["path", { d: "M16 9a5 5 0 0 1 0 6", fill: "none" }],
  ["path", { d: "M19.364 18.364a9 9 0 0 0 0-12.728", fill: "none" }],
];
const SLASH: GlyphNode = ["path", { d: "m2 2 20 20" }];
/**
 * SF's waveform, as the Mac draws it (the chat bar's voice button, 16 pt medium): six bars with round ends, each as
 * thick as the stroke, 2.7 pt apart, centred both ways, 4, 10.5, 16.5, 8.5, 13 and 5.5 pt long end to end. Here in
 * the 24-unit grid at 1.25 units a point (16 px show 20 units, `Icon`): 3.375 units apart, each line its length less
 * the Mac's 1.74-unit stroke, since the round ends add it back. Lucide's AudioLines has the same
 * six bars but wider apart, with the outer two only dots (3 units), so with the stroke the bars run into a block.
 */
const WAVEFORM: readonly GlyphNode[] = [
  ["path", { d: "M3.56 10.35v3.3" }],
  ["path", { d: "M6.94 6.3v11.4" }],
  ["path", { d: "M10.31 2.5v19" }],
  ["path", { d: "M13.69 7.55v8.9" }],
  ["path", { d: "M17.06 4.7v14.6" }],
  ["path", { d: "M20.44 9.5v5" }],
];
const CIRCLE: GlyphNode = ["circle", { cx: "12", cy: "12", r: "10" }];

/**
 * A glyph drawn at half size in the middle of a circle (`mic.circle`): its stroke is doubled through the icon's
 * `--koe-icon-stroke` (set by `Icon`), so the inner glyph keeps the circle's line weight.
 */
function inCircle(nodes: readonly GlyphNode[]): GlyphNode[] {
  const inner = { transform: "translate(6 6) scale(0.5)", fill: "none", style: { strokeWidth: "calc(var(--koe-icon-stroke) * 2)" } };
  return [CIRCLE, ...nodes.map(([tag, attributes]): GlyphNode => [tag, { ...attributes, ...inner }])];
}

export const SYMBOLS = {
  // Session tabs (SessionTab.swift).
  sparkles: Sparkles,
  "apple.terminal": SquareTerminal,
  checklist: ListChecks,
  // SF's is two arrows, the stem and a branch that leaves it to the right; Lucide's git branch has circles instead.
  "arrow.triangle.branch": glyph("arrow-triangle-branch", [
    ["path", { d: "M8 22V3" }],
    ["path", { d: "m4 7 4-4 4 4" }],
    ["path", { d: "M8 18c0-5 9-5 9-10V3", fill: "none" }],
    ["path", { d: "m13 7 4-4 4 4" }],
  ]),
  folder: Folder,
  globe: Globe,
  "point.3.connected.trianglepath.dotted": Waypoints,
  "bubble.left.and.bubble.right": MessagesSquare,
  // The session's view selector (its header): the chat, one bubble; the agent's terminal, the prompt «›_» without the
  // window's frame, which the rail's terminal (`apple.terminal`) keeps. SF has no bare prompt: the Mac draws its own.
  "bubble.left": MessageSquare,
  "koe.prompt": Terminal,
  "text.book.closed": BookText,
  "puzzlepiece.extension": Puzzle,
  "books.vertical": LibraryBig,
  // The guide's pages (apple/Shared/Guide/GuidePage.swift `symbol`).
  "rectangle.split.2x1": Columns2,
  "ipad.and.iphone": TabletSmartphone,
  keyboard: Keyboard,
  "wrench.and.screwdriver": Wrench,
  gift: Gift,
  "star.circle": CircleStar,

  // Chat tools (ToolHelper.swift).
  powerplug: Plug,
  unplug: Unplug,
  "link-2-off": Link2Off,
  "circle-arrow-up": CircleArrowUp,
  "doc.text": FileText,
  "doc.badge.plus": FilePlus,
  pencil: Pencil,
  terminal: SquareTerminal,
  magnifyingglass: Search,
  "text.magnifyingglass": TextSearch,
  "person.2": Users,
  "magnifyingglass.circle": ScanSearch,
  // The chat's delete and move steps and the plan bar's completed step.
  "xmark.bin": Trash2,
  "arrow.right.doc.on.clipboard": FileSymlink,
  "circle.badge.checkmark": CircleCheckBig,
  "chevron.left.forwardslash.chevron.right": CodeXml,
  book: BookOpen,
  wrench: Wrench,

  // Settings categories (SettingsCategory.swift).
  gearshape: Settings,
  "person.crop.circle": CircleUser,
  "record.circle": CircleDot,
  iphone: Smartphone,
  // A terminal open on an iPad or an Android tablet (the terminal's «Abierta en ‹dispositivo›»).
  ipad: Tablet,
  link: Link,
  // The empty home's «Show QR code» (the engines' HomePhoneCard).
  qrcode: QrCode,
  "gearshape.2": Cog,
  // Settings › General's sections: Appearance (apple/Shared/Views/SharedGeneralSettingsView.swift) and System, where
  // the Mac keeps «Start at login» (apple/macOS/Views/Settings/GeneralSettingsView.swift).
  paintbrush: Paintbrush,
  // Also the own engine's symbol in the sidebar (MacSidebarView.swift's EngineMachine) when its engine runs on a
  // desktop or does not say.
  desktopcomputer: Monitor,
  // The own engine's symbol in the sidebar when its engine runs on a laptop (`EngineInfo.machine`).
  laptopcomputer: LaptopMinimal,
  // A remote engine's symbol in the sidebar (MacSidebarView.swift's EngineMachine).
  "server.rack": Server,

  // Common.
  plus: Plus,
  "plus.circle": CirclePlus,
  xmark: X,
  "chevron.right": ChevronRight,
  "chevron.down": ChevronDown,
  "chevron.left": ChevronLeft,
  "chevron.up": ChevronUp,
  "chevron.up.chevron.down": ChevronsUpDown,
  ellipsis: Ellipsis,
  checkmark: Check,
  "folder.fill": Folder,
  // The sidebar's list selector (apple/Shared/Views/SessionListFilterViews.swift): outlined, filled when selected.
  bolt: Zap,
  "bolt.fill": Zap,
  tray: Inbox,
  "tray.full": Inbox,
  doc: File,
  trash: Trash,
  "arrow.clockwise": RotateCw,
  "arrow.left.arrow.right": ArrowLeftRight,
  "exclamationmark.triangle": TriangleExclamationPoint,
  "info.circle": Info,
  "xmark.octagon": OctagonX,
  "checkmark.circle": CircleCheck,
  "bell.badge.fill": BellDot,
  mic: Mic,
  "mic.slash": MicOff,
  "play.fill": Play,
  "pause.fill": Pause,
  "stop.fill": Square,
  // The chat bar's note while the engine is not connected.
  // SF's is a heavy horizontal bolt in a circle; Lucide's Unplug is a plug.
  "bolt.horizontal.circle": glyph("bolt-horizontal-circle", [CIRCLE, ["path", { d: "m6 14.2 4.2-3.3 3.6 2.4 4.2-3.4", fill: "none", strokeLinejoin: "miter", style: { strokeWidth: "calc(var(--koe-icon-stroke) * 1.6)" } }]]),

  // The Files tab (apple/Shared/FileExplorer/Views/FileExplorerView.swift): the tree's header and menu, the editor's bar.
  "sidebar.left": PanelLeft,
  // The main menu of Linux and Windows (window/MainMenu.tsx): GNOME's open-menu-symbolic, three lines.
  "line.3.horizontal": MenuLines,
  "doc.on.doc": Copy,
  "doc.on.clipboard": ClipboardCopy,
  // The menus' edit items and actions, as the Mac's menus draw them (macOS 26): cut, select all, «Pausar a Koe» and
  // «Reanudar a Koe» (apple/Shared/Views/KoeMenu.swift), quit, customise, a list.
  scissors: Scissors,
  "selection.pin.in.out": TextSelect,
  "pause.circle": CirclePause,
  "play.circle": CirclePlay,
  power: Power,
  "slider.horizontal.3": SlidersHorizontal,
  "list.bullet": List,
  "arrow.up.forward.app": SquareArrowOutUpRight,
  "square.and.arrow.down": Save,
  "plus.magnifyingglass": ZoomIn,
  "minus.magnifyingglass": ZoomOut,
  "folder.badge.questionmark": FolderSearch,
  "folder.badge.plus": FolderPlus,
  "doc.zipper": FileArchive,
  photo: ImageIcon,

  // The Git tab (apple/Shared/GitDiff/Views/GitDiffSplitView.swift): unstage and discard.
  minus: Minus,
  "arrow.uturn.backward": Undo2,
  // The window buttons the page draws on Windows and Linux (window/WindowFrame.tsx): minimize is `minus`, close
  // `xmark`, restore `rectangle.on.rectangle`.
  square: Square,
  // «Convertir en principal» of a session's row menu (apple/macOS/Views/Rows/MacSessionContextMenu.swift).
  star: Star,
  // Its past commit's banner and the status bar's repositories (apple/Shared/Views/SharedStatusBarView.swift).
  "clock.arrow.circlepath": History,
  "arrow.uturn.left": Undo2,
  // A global or repository MCP server a local copy replaces (apple/Shared/MCPServers/ProjectMCPView.swift).
  "arrow.uturn.up": CornerLeftUp,
  "square.split.2x1": Columns2,
  // Its empty states: no file chosen and a commit with nothing to show.
  "doc.text.magnifyingglass": FileSearch,
  "questionmark.circle": CircleQuestionMark,

  // The processes dock (apple/Shared/Processes/ProjectProcessesPanel.swift): its title and opening a URL.
  "play.rectangle": SquarePlay,
  safari: Compass,

  // Session frame: the tab menu's «Dividir…», as the Mac's (apple/Shared/Models/SessionPanelCommands.swift).
  "rectangle.lefthalf.inset.filled": PanelLeft,
  "rectangle.righthalf.inset.filled": PanelRight,
  "rectangle.tophalf.inset.filled": PanelTop,
  "rectangle.bottomhalf.inset.filled": PanelBottom,
  "rectangle.inset.filled": AppWindow,

  // Chat: a prompt's delivery and send, an edited file's diff card, a message between sessions and a permission
  // (apple/Shared/Views/Chat/SharedChatBubbleView.swift; apple/Shared/Views/Chat/DiffView.swift).
  clock: Clock,
  "arrow.up": ArrowUp,
  "doc.badge.ellipsis": FilePen,
  "arrow.up.right.circle": CircleArrowOutUpRight,
  "arrow.down.left.circle": CircleArrowOutDownLeft,
  "exclamationmark.shield": ShieldAlert,
  // A tool call the engine approved on its own, without a permission card (the Mac's `checkmark.shield`).
  "checkmark.shield": ShieldCheck,

  // «Lo que te espera»: a decision and an action of Koe, and a question's
  // card (apple/Shared/Views/SharedAskUserQuestionView.swift).
  "hand.raised": Hand,
  "questionmark.bubble": MessageCircleQuestionMark,

  // Session menus: a row's and Koe's band (apple/macOS/Views/Rows/MacSessionContextMenu.swift;
  // apple/macOS/Views/Sidebar/MacSidebarView.swift), and a stepper's − (Settings › Agent).
  "xmark.circle": CircleX,
  "arrow.counterclockwise": RotateCcw,
  "list.bullet.rectangle": ClipboardList,
  // A stepper's − (Settings › Agent) uses `minus`, defined with the Git tab above.

  // Voice: the chat bar's buttons (apple/Shared/Views/ChatBar.swift: the main button, mic, speaker and «Saltar»).
  // SF's waveform is vertical bars of several heights (never Lucide's AudioWaveform, a zigzag line).
  waveform: glyph("waveform", WAVEFORM),
  "mic.fill": glyph("mic-fill", [MIC_BODY, ...MIC_STAND]),
  "mic.slash.fill": glyph("mic-slash-fill", [MIC_BODY, ...MIC_STAND, SLASH]),
  "speaker.wave.2.fill": glyph("speaker-wave-2-fill", [SPEAKER_BODY, ...SPEAKER_WAVES]),
  "speaker.slash.fill": glyph("speaker-slash-fill", [SPEAKER_BODY, SLASH]),
  "xmark.circle.fill": glyph("xmark-circle-fill", [
    CIRCLE,
    ["path", { d: "m15 9-6 6", className: ICON_KNOCKOUT_CLASS }],
    ["path", { d: "m9 9 6 6", className: ICON_KNOCKOUT_CLASS }],
  ]),
  // SF's is two separate solid triangles; Lucide's FastForward, filled and stroked, merges them into one.
  "forward.fill": glyph("forward-fill", [
    ["path", { d: "M2 5.5 11 12l-9 6.5z", stroke: "none" }],
    ["path", { d: "M12.5 5.5 21.5 12l-9 6.5z", stroke: "none" }],
  ]),
  // The mic's badge while it hears only silence (apple/Shared/Views/ChatBar.swift, the mic button's overlay).
  "questionmark.circle.fill": glyph("questionmark-circle-fill", [
    CIRCLE,
    ["path", { d: "M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3", fill: "none", className: ICON_KNOCKOUT_CLASS }],
    ["path", { d: "M12 17h.01", className: ICON_KNOCKOUT_CLASS }],
  ]),

  // Settings › Conversation's group headers (apple/Shared/Views/SharedConversationSettingsView.swift).
  pawprint: PawPrint,
  "bell.badge": BellDot,
  "waveform.badge.mic": MicAudioLines,

  // Settings › Devices and the pairing sheet (apple/macOS/Views/Settings/DevicesSettingsView.swift,
  // apple/macOS/Views/PairingSheetView.swift), and the engine's header (EngineSettingsSection.swift).
  "link.badge.plus": glyph("link-badge-plus", [
    ["path", { d: "M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71", transform: "scale(0.8)" }],
    ["path", { d: "M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71", transform: "scale(0.8)" }],
    ["path", { d: "M19 16v6" }],
    ["path", { d: "M16 19h6" }],
  ]),
  "link.badge.minus": glyph("link-badge-minus", [
    ["path", { d: "M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71", transform: "scale(0.8)" }],
    ["path", { d: "M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71", transform: "scale(0.8)" }],
    ["path", { d: "M16 19h6" }],
  ]),
  "iphone.and.arrow.forward": glyph("iphone-and-arrow-forward", [
    ["rect", { x: "3", y: "2", width: "12", height: "20", rx: "2" }],
    ["path", { d: "M9 18h.01" }],
    ["path", { d: "M12 12h10" }],
    ["path", { d: "m18 8 4 4-4 4" }],
  ]),
  cpu: Cpu,
  // An agent of the engine's catalogue that has no icon of its own (no third-party logos).
  brain: Brain,
  // A correction round in a plan step's detail.
  "arrow.triangle.2.circlepath": RefreshCw,

  // The welcome and the voice test: requirement marks and the test's phases (apple/macOS/Views/OnboardingView.swift;
  // apple/Shared/Views/VoiceTestView.swift).
  "checkmark.circle.fill": glyph("checkmark-circle-fill", [CIRCLE, ["path", { d: "m16 9-5.5 5.5L8 12", className: ICON_KNOCKOUT_CLASS }]]),
  "arrow.down.circle": CircleArrowDown,
  "mic.circle": glyph("mic-circle", inCircle([MIC_BODY, ...MIC_STAND])),
  "waveform.circle": glyph("waveform-circle", inCircle(WAVEFORM)),
  "speaker.wave.2.circle": glyph("speaker-wave-2-circle", inCircle([SPEAKER_BODY, ...SPEAKER_WAVES])),
  "exclamationmark.circle": CircleAlert,
  "mic.slash.circle": glyph("mic-slash-circle", inCircle([MIC_BODY, ...MIC_STAND, SLASH])),

  // Koe's pause row in «Lo que te espera»: running or paused.
  "pawprint.fill": PawPrint,
  "pause.circle.fill": glyph("pause-circle-fill", [CIRCLE, ["path", { d: "M10 15V9M14 15V9", className: ICON_KNOCKOUT_CLASS }]]),

  // The Plan tab: its header, menus, pulse, facts, notices and empty state
  // (apple/Shared/Views/Plans/PlanTabView.swift).
  "ellipsis.circle": CircleEllipsis,
  "stop.circle": CircleStop,
  "arrow.triangle.merge": GitMerge,
  "exclamationmark.triangle.fill": TriangleExclamationPoint,
  "calendar.day.timeline.left": CalendarRange,
  archivebox: Archive,
  lock: Lock,
  "battery.50": BatteryMedium,
  // apple/Shared/Views/Plans/PlanTabView.swift (the plan's disk)
  internaldrive: HardDrive,
  // apple/Shared/Views/Plans/PlanStepTable.swift (a step that waits for a free agent, one that was skipped, and the label
  // of those that run at the same time)
  "circle.dotted": CircleDashed,
  "forward.end.circle": SkipForward,
  // A step's detail: what a step is, what its review found and what it decided by itself.
  "list.bullet.clipboard": ClipboardList,
  hammer: Hammer,
  "text.badge.plus": ListPlus,
  "square.stack": Layers,
  "forward.end": SkipForward,
  "exclamationmark.octagon": OctagonAlert,
  note: StickyNote,
  "arrowshape.turn.up.right": Forward,
  "rectangle.split.3x1": Columns3,
  // apple/Shared/Tasks/Models/TaskItem.swift (a task's status), apple/Shared/Tasks/Views/TaskCardView.swift
  circle: Circle,
  "circle.lefthalf.filled": Contrast,
  "checkmark.seal": BadgeCheck,
  "checkmark.seal.fill": BadgeCheck,
  "arrow.right.square": SquareArrowRight,
  flag: Flag,
  "flag.fill": Flag,
  "flag.slash": FlagOff,
  tag: Tag,
  "note.text": NotepadText,
  // «Red local», the engine's connections from the local network (Settings › Engines, the own engine's page).
  wifi: Wifi,
  // The knowledge base and the project's «Personalizar» (apple/Shared/Knowledge/KnowledgeBrowserView.swift;
  // apple/macOS/Views/Rows/MacProjectContextMenu.swift).
  "list.number": ListOrdered,
  // The usage button of the Agent tab's status bar and its panel (apple/Shared/Views/SharedStatusBarView.swift: tokens
  // alone, «Ver el uso completo», and a subscription line without a limiting window).
  "chart.bar": ChartNoAxesColumnIncreasing,
  "gauge.with.dots.needle.33percent": Gauge,
  paintpalette: Palette,
  "square.grid.2x2": Grid2x2,
  // The MCP tab and editor (apple/Shared/MCPServers/MCPServerRowViews.swift,
  // apple/Shared/MCPServers/MCPServerEditorSheet.swift).
  "arrow.clockwise.circle.fill": RefreshCw,
  hourglass: Hourglass,
  eye: Eye,
  "eye.slash": EyeOff,
  "minus.circle": CircleMinus,
  // Settings › General's Appearance (apple/Shared/Views/SharedGeneralSettingsView.swift) and the project bar's plan chips
  // (apple/Shared/Processes/ProjectBarView.swift).
  "rectangle.on.rectangle": Copy,
  "sun.max": Sun,
  moon: Moon,
  "exclamationmark.circle.fill": CircleAlert,
} as const satisfies Readonly<Record<string, LucideIcon>>;

/** An SF Symbol name the window can draw: a key of {@link SYMBOLS}. Any other name fails to type-check. */
export type SymbolName = keyof typeof SYMBOLS;

/** Any name `Icon` takes: an SF Symbol name of the map. */
export type IconName = SymbolName;

/** `name` as an SF Symbol of the map, or `undefined` when the map has no such name (only possible at runtime). */
export function resolveSymbol(name: string): SymbolName | undefined {
  return Object.hasOwn(SYMBOLS, name) ? (name as SymbolName) : undefined;
}

/**
 * `*.fill` symbols whose glyph has a mark inside its outline (the triangle's «!», the bubble's «?», the cogs' holes):
 * filled in `currentColor`, that mark would vanish, so they stay outlined. The filled circles composed above
 * (`checkmark.circle.fill`, `xmark.circle.fill`, `questionmark.circle.fill`) cut their mark out instead, so they fill.
 */
const OUTLINED_FILLS: ReadonlySet<SymbolName> = new Set<SymbolName>([
  "exclamationmark.triangle.fill",
  "checkmark.seal.fill",
  "arrow.clockwise.circle.fill",
  "exclamationmark.circle.fill",
]);

/** Symbols the Mac draws filled (`*.fill`): Lucide draws outlines, so these get `fill` as well as the stroke. */
export function isFilled(symbol: SymbolName): boolean {
  return symbol.endsWith(".fill") && !OUTLINED_FILLS.has(symbol);
}

/** What a name outside the map draws at runtime: a dashed square, neutral and visibly a placeholder. */
export const FALLBACK_GLYPH: LucideIcon = SquareDashed;

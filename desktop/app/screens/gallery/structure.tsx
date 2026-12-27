/*
 * The gallery sections of the structure primitives of @koe/shell (`ui/`): rows, headers and bars, the forms in a
 * settings page, the tab rail and the tab strips, and the overlays (an open dialog over another, an open menu, an open
 * popover). Drawn only with the primitives; the layout is gallery.css's and structure.css's. Its labels are
 * development-only literals, a few of them in Spanish to show the longer strings.
 */
import {
  Badge,
  Button,
  Dialog,
  FormGroup,
  FormRow,
  Icon,
  IconButton,
  ListRow,
  Menu,
  MenuItem,
  MenuSeparator,
  PanelHeader,
  Popover,
  Select,
  type SelectOption,
  SettingsPage,
  StatusBar,
  StatusDot,
  Switch,
  type TabRailItem,
  TabRail,
  type TabStripItem,
  TabStrip,
  TextField,
  Toolbar,
  ToolbarSeparator,
} from "@koe/shell";
import { useEffect, useRef, useState } from "react";
import { GalleryCell, GalleryRow, type GallerySection, sample, sampleSelector } from "./gallery";
import "./structure.css";

const ignore = () => {};

/** The row the `structure` screen hovers, and the one it focuses. */
export const HOVERED_ROW = sampleSelector("list-row", "hover");
export const FOCUSED_ROW = sampleSelector("list-row", "focus");

const listRows: GallerySection = {
  id: "list-row",
  title: "ListRow",
  render: () => (
    <>
      <GalleryRow label="regular">
        <div className="koe-gallery-list">
          <ListRow
            icon="bubble.left.and.bubble.right"
            title="orbit main"
            subtitle="~/projects/orbit-notes"
            accessory={<StatusDot state="running" label="Running" />}
            onSelect={ignore}
            {...sample("list-row", "rest")}
          />
          <ListRow icon="folder" title="Selected" subtitle="aria-current" selected onSelect={ignore} {...sample("list-row", "selected")} />
          <ListRow icon="arrow.triangle.branch" title="Hovered" subtitle="the pointer rests here" onSelect={ignore} {...sample("list-row", "hover")} />
          <ListRow icon="terminal" title="Focused" subtitle="keyboard focus" accessory={<Badge count={3} />} onSelect={ignore} {...sample("list-row", "focus")} />
          <ListRow iconSlot title="No icon, icon slot" subtitle="aligned with the rows above" onSelect={ignore} {...sample("list-row", "icon-slot")} />
          <ListRow title="No icon, no slot" onSelect={ignore} {...sample("list-row", "bare")} />
          <ListRow
            icon="doc.text"
            title="Long subtitle"
            subtitle="/home/sam/projects/orbit-notes/packages/sync-server-with-a-very-long-name/src/queue/retry-policy.ts"
            onSelect={ignore}
            {...sample("list-row", "long")}
          />
          <ListRow
            icon="sparkles"
            title="Sesión de documentación de órbita"
            subtitle="Esperando permiso para editar los archivos del proyecto"
            accessory={<StatusDot state="attention" label="Atención" />}
            onSelect={ignore}
            {...sample("list-row", "spanish")}
          />
        </div>
      </GalleryRow>
      <GalleryRow label="compact">
        <div className="koe-gallery-list">
          <ListRow density="compact" icon="doc" title="queue.ts" subtitle="sync" onSelect={ignore} {...sample("list-row", "compact")} />
          <ListRow density="compact" icon="doc" title="main.go" subtitle="server" selected onSelect={ignore} {...sample("list-row", "compact-selected")} />
          <ListRow density="compact" iconSlot title="README.md" onSelect={ignore} {...sample("list-row", "compact-slot")} />
        </div>
      </GalleryRow>
    </>
  ),
};

const panelHeaders: GallerySection = {
  id: "panel-header",
  title: "PanelHeader",
  render: () => (
    <div className="koe-gallery-split">
      <PanelHeader
        icon="folder"
        title="Files"
        badge={3}
        actions={<IconButton size="sm" icon="plus" label="New File" />}
        {...sample("panel-header", "icon")}
      />
      <PanelHeader title="Detalles de la tarea" badge={250} onBack={ignore} backTooltip="Volver" {...sample("panel-header", "back")} />
    </div>
  ),
};

const toolbars: GallerySection = {
  id: "toolbar",
  title: "Toolbar",
  render: () => (
    <div className="koe-gallery-frame">
      <Toolbar
        start={
          <>
            <IconButton size="sm" icon="arrow.clockwise" label="Refresh" />
            <ToolbarSeparator />
            <IconButton size="sm" icon="plus" label="Add" />
          </>
        }
        end={
          <Button size="sm" variant="primary">
            Commit
          </Button>
        }
        {...sample("toolbar", "regular")}
      >
        <TextField size="sm" type="search" placeholder="Filter" aria-label="Filter" />
      </Toolbar>
    </div>
  ),
};

const statusBars: GallerySection = {
  id: "status-bar",
  title: "StatusBar",
  render: () => (
    <>
      <GalleryRow label="regular 28">
        <div className="koe-gallery-frame">
          <StatusBar
            start={
              <>
                <StatusDot state="running" />
                <span>Engine running</span>
              </>
            }
            end={<span>main · 3 changes</span>}
            {...sample("status-bar", "regular")}
          />
        </div>
      </GalleryRow>
      <GalleryRow label="compact 26">
        <div className="koe-gallery-frame">
          <StatusBar
            size="compact"
            start={
              <>
                <Icon name="folder" size={11} />
                <span>orbit-notes</span>
              </>
            }
            end={<span>2 procesos en marcha</span>}
            {...sample("status-bar", "compact")}
          />
        </div>
      </GalleryRow>
    </>
  ),
};

type Appearance = "system" | "light" | "dark";

const APPEARANCES: readonly SelectOption<Appearance>[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

const VOICES: readonly SelectOption<string>[] = [
  { value: "es", label: "Español (España)" },
  { value: "en", label: "English (US)" },
];

const settingsPage: GallerySection = {
  id: "settings-page",
  title: "SettingsPage, FormGroup, FormRow",
  render: () => (
    <div className="koe-gallery-frame">
      <SettingsPage {...sample("settings-page", "page")}>
        <FormGroup icon="gearshape" title="General" footer="The name shows in the sidebar and on paired devices.">
          <FormRow label="Session name">
            <TextField defaultValue="orbit main" />
          </FormRow>
          <FormRow label="Appearance">
            <Select options={APPEARANCES} defaultValue="system" />
          </FormRow>
          <FormRow label="Open at login" detail="Starts the engine and reopens the last sessions.">
            <Switch defaultChecked />
          </FormRow>
        </FormGroup>
        <FormGroup
          icon="mic"
          title="Conversación"
          footer="Las respuestas largas se resumen antes de leerlas en voz alta."
        >
          <FormRow label="Leer en voz alta las respuestas del agente al terminar cada turno" detail="También cuando la ventana no está delante.">
            <Switch />
          </FormRow>
          <FormRow label="Idioma de la voz">
            <Select options={VOICES} defaultValue="es" />
          </FormRow>
        </FormGroup>
      </SettingsPage>
    </div>
  ),
};

/** Rows, headers, bars and forms: the `structure` screen. */
export const STRUCTURE_SECTIONS: readonly GallerySection[] = [listRows, settingsPage, panelHeaders, toolbars, statusBars];

const RAIL: readonly TabRailItem[] = [
  { id: "agent", icon: "sparkles", label: "Agent (selected, badge hidden)", state: "selected", badge: { count: 2 } },
  { id: "files", icon: "folder", label: "Files (side panel)", state: "side" },
  { id: "git", icon: "arrow.triangle.branch", label: "Git (badge 5)", badge: { count: 5 } },
  { id: "shell", icon: "apple.terminal", label: "Shell (hovered)" },
  { id: "plan", icon: "checklist", label: "Plan (badge 250)", badge: { count: 250 } },
  { id: "tasks", icon: "doc.text", label: "Tasks (focused)", separatorBefore: true },
  { id: "knowledge", icon: "text.book.closed", label: "Knowledge (blue badge)", badge: { count: 1, tint: "blue" } },
  { id: "mcp", icon: "puzzlepiece.extension", label: "MCP", separatorBefore: true },
];

/** The rail tab the `structure-tabs` screen hovers, and the one it focuses. */
export const HOVERED_RAIL_TAB = `${sampleSelector("tab-rail", "full")} [data-rail-tab="shell"]`;
export const FOCUSED_RAIL_TAB = `${sampleSelector("tab-rail", "full")} [data-rail-tab="tasks"]`;

const FILE_TABS: readonly TabStripItem[] = [
  { id: "main", label: "main.go", leading: <Icon name="doc" size={12} />, closable: true },
  { id: "queue", label: "queue.ts", leading: <Icon name="doc" size={12} />, modified: true, modifiedLabel: "Modified", closable: true },
  { id: "broken", label: "config.json", leading: <Icon name="doc" size={12} />, error: true, closable: true },
  {
    id: "long",
    label: "retry-policy-with-a-very-long-file-name.ts",
    tooltip: "server/queue/retry-policy-with-a-very-long-file-name.ts",
    leading: <Icon name="doc" size={12} />,
    closable: true,
  },
  { id: "es", label: "Guía de instalación.md", leading: <Icon name="doc" size={12} />, closable: true },
];

const PROCESS_TABS: readonly TabStripItem[] = [
  { id: "dev", label: "npm run dev", status: "running", closable: true },
  { id: "test", label: "go test ./...", status: "stopped", closable: true },
  { id: "watch", label: "tsc --watch", status: "attention", closable: true },
  { id: "db", label: "servidor de la base de datos", status: "running" },
];

function Rail({ items, ...rest }: { items: readonly TabRailItem[]; "data-gallery-sample": string }) {
  const [selected, setSelected] = useState("agent");
  return (
    <TabRail
      label="Session tabs"
      items={items.map((item) => (item.id === selected ? { ...item, state: "selected" } : item.state === "selected" ? { ...item, state: undefined } : item))}
      onSelect={setSelected}
      {...rest}
    />
  );
}

function Strip({ size, items, initial, ...rest }: { size: "regular" | "small"; items: readonly TabStripItem[]; initial: string; "data-gallery-sample": string }) {
  const [selected, setSelected] = useState(initial);
  return <TabStrip size={size} label="Open files" items={items} selectedId={selected} onSelect={setSelected} onClose={ignore} {...rest} />;
}

const tabRails: GallerySection = {
  id: "tab-rail",
  title: "TabRail",
  render: () => (
    <GalleryRow label="states, overflow">
      <GalleryCell caption="selected, side, rest, hover, focus, badges">
        <div className="koe-gallery-rail">
          <Rail items={RAIL} {...sample("tab-rail", "full")} />
        </div>
      </GalleryCell>
      <GalleryCell caption="overflow: scrolls">
        <div className="koe-gallery-rail" data-short="true">
          <Rail items={RAIL} {...sample("tab-rail", "overflow")} />
        </div>
      </GalleryCell>
    </GalleryRow>
  ),
};

const tabStrips: GallerySection = {
  id: "tab-strip",
  title: "TabStrip",
  render: () => (
    <>
      <GalleryRow label="regular (files)">
        <div className="koe-gallery-frame">
          <Strip size="regular" items={FILE_TABS} initial="queue" {...sample("tab-strip", "regular")} />
        </div>
      </GalleryRow>
      <GalleryRow label="small (processes)">
        <div className="koe-gallery-frame">
          <Strip size="small" items={PROCESS_TABS} initial="dev" {...sample("tab-strip", "small")} />
        </div>
      </GalleryRow>
      <GalleryRow label="overflow">
        <div className="koe-gallery-frame" data-narrow="true">
          <Strip size="regular" items={FILE_TABS} initial="es" {...sample("tab-strip", "overflow")} />
        </div>
      </GalleryRow>
    </>
  ),
};

/** The tab rail and the tab strips: the `structure-tabs` screen. */
export const TAB_SECTIONS: readonly GallerySection[] = [tabRails, tabStrips];

/** A dialog open over a lower one; the top one asks to delete, with the destructive action as its default. */
function StackedDialogs() {
  const [lower, setLower] = useState(true);
  const [upper, setUpper] = useState(false);
  // The upper dialog opens once the lower one is on the stack, as a confirmation from inside it would.
  useEffect(() => setUpper(true), []);
  return (
    <>
      <p>A session's settings dialog, and a confirmation opened from it.</p>
      <Button onClick={() => setLower(true)}>Open Dialogs</Button>
      <Dialog
        open={lower}
        title="Session Settings"
        primary={{ label: "Save", onAction: () => setLower(false) }}
        cancel={{ onAction: () => setLower(false) }}
        footerStart={
          <Button variant="destructive" onClick={() => setUpper(true)}>
            Delete Session…
          </Button>
        }
        width={520}
        {...sample("dialog", "lower")}
      >
        <FormRow label="Name">
          <TextField defaultValue="orbit docs" />
        </FormRow>
        <FormRow label="Appearance">
          <Select options={APPEARANCES} defaultValue="system" />
        </FormRow>
      </Dialog>
      <Dialog
        open={upper}
        title="¿Eliminar la sesión «orbit docs»?"
        primary={{ label: "Eliminar sesión", destructive: true, onAction: () => setUpper(false) }}
        cancel={{ label: "Cancelar", onAction: () => setUpper(false) }}
        {...sample("dialog", "upper")}
      >
        Se borrarán su conversación y sus terminales. Los archivos del proyecto no se tocan.
      </Dialog>
    </>
  );
}

const dialogs: GallerySection = {
  id: "dialog",
  title: "Dialog",
  render: () => <StackedDialogs />,
};

/** The `structure-dialog` screen. */
export const DIALOG_SECTIONS: readonly GallerySection[] = [dialogs];

/** A menu open under its button: icons, a separator, a checked, a disabled and a destructive item. */
function OpenMenu() {
  const button = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(true);
  const [pinned, setPinned] = useState(true);
  return (
    <>
      <Button ref={button} icon="ellipsis" onClick={() => setOpen(true)} {...sample("menu", "anchor")}>
        Session
      </Button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={button} label="Session" {...sample("menu", "menu")}>
        <MenuItem icon="pencil" label="Rename…" onSelect={ignore} />
        <MenuItem icon="folder" label="Mostrar en el gestor de archivos" onSelect={ignore} />
        <MenuItem label="Pinned" checked={pinned} onSelect={() => setPinned(!pinned)} />
        <MenuSeparator />
        <MenuItem icon="arrow.clockwise" label="Restart Agent" disabled />
        <MenuItem icon="trash" label="Delete Session" destructive onSelect={ignore} />
      </Menu>
    </>
  );
}

const menus: GallerySection = {
  id: "menu",
  title: "Menu",
  render: () => <OpenMenu />,
};

/** The `structure-menu` screen. */
export const MENU_SECTIONS: readonly GallerySection[] = [menus];

/** A popover open under its button, the status bar's kind. */
function OpenPopover() {
  const button = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(true);
  return (
    <>
      <Button ref={button} icon="iphone" onClick={() => setOpen(true)} {...sample("popover", "anchor")}>
        Remote Access
      </Button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={button} label="Remote access" width={300} {...sample("popover", "popover")}>
        <div className="koe-gallery-popover">
          <strong>Sam's iPhone</strong>
          <span className="koe-gallery-popover-detail">Connected over remote access · 12 ms</span>
          <Switch label="Permitir el control remoto" defaultChecked />
          <Button size="sm">Unpair</Button>
        </div>
      </Popover>
    </>
  );
}

const popovers: GallerySection = {
  id: "popover",
  title: "Popover",
  render: () => <OpenPopover />,
};

/** The `structure-popover` screen. */
export const POPOVER_SECTIONS: readonly GallerySection[] = [popovers];

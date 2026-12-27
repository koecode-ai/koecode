/*
 * The gallery sections of the shared controls of @koe/shell (`ui/`): buttons, inputs and status, in every variant,
 * size and state, with long labels and the edge-case values. Drawn only with the primitives; the layout is
 * gallery.css's. Its labels are development-only literals.
 */
import {
  Badge,
  Button,
  type ButtonVariant,
  Checkbox,
  EmptyState,
  IconButton,
  Notice,
  Pill,
  Progress,
  Segmented,
  type SegmentedItem,
  type SegmentedProps,
  Select,
  type SelectOption,
  StatusDot,
  Switch,
  TextArea,
  TextField,
  type Tone,
} from "@koe/shell";
import { useState } from "react";
import { GalleryCell, GalleryPanel, GalleryRow, type GallerySection, sample, sampleSelector } from "./gallery";

const LONG_LABEL = "Synchronise every remote engine before closing the window";

const BUTTON_VARIANTS: readonly ButtonVariant[] = ["default", "primary", "destructive", "link", "plain"];

const BUTTON_LABELS: Readonly<Record<ButtonVariant, string>> = {
  default: "Cancel",
  primary: "Create Session",
  destructive: "Delete",
  link: "Learn More",
  plain: "Show All",
};

/** The button the `primitives-focus` screen focuses: a default, md button. */
export const FOCUSED_BUTTON = sampleSelector("button", "default-md");

const buttons: GallerySection = {
  id: "button",
  title: "Button",
  render: () => (
    <>
      {BUTTON_VARIANTS.map((variant) => (
        <GalleryRow key={variant} label={variant}>
          <Button variant={variant} {...sample("button", `${variant}-md`)}>
            {BUTTON_LABELS[variant]}
          </Button>
          <Button variant={variant} size="sm" {...sample("button", `${variant}-sm`)}>
            {BUTTON_LABELS[variant]}
          </Button>
          <Button variant={variant} icon="plus" {...sample("button", `${variant}-icon`)}>
            Add
          </Button>
          <Button variant={variant} disabled {...sample("button", `${variant}-disabled`)}>
            Disabled
          </Button>
        </GalleryRow>
      ))}
      <GalleryRow label="long label">
        <GalleryCell narrow caption="md, truncated">
          <Button {...sample("button", "long-md")}>{LONG_LABEL}</Button>
        </GalleryCell>
        <GalleryCell narrow caption="primary sm, icon">
          <Button variant="primary" size="sm" icon="arrow.clockwise" {...sample("button", "long-sm")}>
            {LONG_LABEL}
          </Button>
        </GalleryCell>
        <GalleryCell caption="submit">
          <Button type="submit" variant="primary" {...sample("button", "submit")}>
            Save
          </Button>
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

const iconButtons: GallerySection = {
  id: "icon-button",
  title: "IconButton",
  render: () => (
    <>
      {(["plain", "default"] as const).map((variant) => (
        <GalleryRow key={variant} label={variant}>
          <GalleryCell caption="md">
            <IconButton variant={variant} icon="gearshape" label="Settings" {...sample("icon-button", `${variant}-md`)} />
          </GalleryCell>
          <GalleryCell caption="sm">
            <IconButton variant={variant} size="sm" icon="xmark" label="Close" {...sample("icon-button", `${variant}-sm`)} />
          </GalleryCell>
          <GalleryCell caption="pressed">
            <IconButton variant={variant} pressed icon="mic" label="Voice" {...sample("icon-button", `${variant}-pressed`)} />
          </GalleryCell>
          <GalleryCell caption="pressed sm">
            <IconButton variant={variant} size="sm" pressed icon="sparkles" label="Agent" {...sample("icon-button", `${variant}-pressed-sm`)} />
          </GalleryCell>
          <GalleryCell caption="disabled">
            <IconButton variant={variant} disabled icon="trash" label="Delete" {...sample("icon-button", `${variant}-disabled`)} />
          </GalleryCell>
        </GalleryRow>
      ))}
    </>
  ),
};

/** Buttons and icon buttons: the `primitives-buttons` screen. */
export const BUTTON_SECTIONS: readonly GallerySection[] = [buttons, iconButtons];

/** The section the `primitives-focus` screen draws. */
export const FOCUS_SECTIONS: readonly GallerySection[] = [buttons];

const textFields: GallerySection = {
  id: "text-field",
  title: "TextField",
  render: () => (
    <>
      <GalleryRow label="md">
        <TextField defaultValue="Orbit Notes" aria-label="Name" {...sample("text-field", "value-md")} />
        <TextField placeholder="Session name" aria-label="Placeholder" {...sample("text-field", "placeholder-md")} />
      </GalleryRow>
      <GalleryRow label="invalid, disabled">
        <TextField defaultValue="orbit/../main" invalid aria-label="Invalid" {...sample("text-field", "invalid")} />
        <TextField defaultValue="Read only" disabled aria-label="Disabled" {...sample("text-field", "disabled")} />
      </GalleryRow>
      <GalleryRow label="sm, types">
        <TextField size="sm" placeholder="Search" type="search" aria-label="Search" {...sample("text-field", "search-sm")} />
        <TextField size="sm" type="password" defaultValue="secret" aria-label="Password" {...sample("text-field", "password-sm")} />
        <TextField size="sm" type="number" defaultValue="4242" aria-label="Port" {...sample("text-field", "number-sm")} />
      </GalleryRow>
      <GalleryRow label="long value">
        <GalleryCell narrow>
          <TextField defaultValue={LONG_LABEL} aria-label="Long value" {...sample("text-field", "long")} />
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

const textAreas: GallerySection = {
  id: "text-area",
  title: "TextArea",
  render: () => (
    <GalleryRow label="value, placeholder, invalid, disabled">
      <TextArea rows={3} defaultValue={"A notes app that works offline\nand syncs when it can."} aria-label="Notes" {...sample("text-area", "value")} />
      <TextArea rows={3} placeholder="Describe the task" aria-label="Placeholder" {...sample("text-area", "placeholder")} />
      <TextArea rows={2} defaultValue="Too long" invalid aria-label="Invalid" {...sample("text-area", "invalid")} />
      <TextArea rows={2} defaultValue="Read only" disabled aria-label="Disabled" {...sample("text-area", "disabled")} />
    </GalleryRow>
  ),
};

type Appearance = "system" | "light" | "dark";

const APPEARANCES: readonly SelectOption<Appearance>[] = [
  { value: "system", label: "System" },
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
];

// A native select is as wide as its longest option, so the long one has a list of its own.
const LONG_OPTIONS: readonly SelectOption<"long" | "short">[] = [
  { value: "long", label: LONG_LABEL },
  { value: "short", label: "Short" },
];

/** A controlled select whose value is not in its list, as when a saved choice has gone. */
const ignore = (): void => {};

const selects: GallerySection = {
  id: "select",
  title: "Select",
  render: () => (
    <>
      <GalleryRow label="md, sm">
        <Select options={APPEARANCES} defaultValue="system" aria-label="Appearance" {...sample("select", "md")} />
        <Select size="sm" options={APPEARANCES} defaultValue="dark" aria-label="Appearance" {...sample("select", "sm")} />
        <Select options={APPEARANCES} defaultValue="light" disabled aria-label="Disabled" {...sample("select", "disabled")} />
      </GalleryRow>
      <GalleryRow label="edge cases">
        <GalleryCell narrow caption="long option">
          <Select options={LONG_OPTIONS} defaultValue="long" aria-label="Long option" {...sample("select", "long")} />
        </GalleryCell>
        <GalleryCell caption="unknown value">
          <Select options={APPEARANCES} value={"gone" as Appearance} onChange={ignore} placeholder="Choose…" aria-label="Unknown value" {...sample("select", "unknown")} />
        </GalleryCell>
        <GalleryCell caption="empty list">
          <Select options={[]} aria-label="Empty list" {...sample("select", "empty")} />
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

const switches: GallerySection = {
  id: "switch",
  title: "Switch",
  render: () => (
    <>
      <GalleryRow label="on, off">
        <Switch label="Speak replies" defaultChecked {...sample("switch", "on")} />
        <Switch label="Start at login" {...sample("switch", "off")} />
        <Switch aria-label="No label" defaultChecked {...sample("switch", "unlabelled")} />
      </GalleryRow>
      <GalleryRow label="disabled">
        <Switch label="On" defaultChecked disabled {...sample("switch", "disabled-on")} />
        <Switch label="Off" disabled {...sample("switch", "disabled-off")} />
        <GalleryCell narrow>
          <Switch label={LONG_LABEL} {...sample("switch", "long")} />
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

const checkboxes: GallerySection = {
  id: "checkbox",
  title: "Checkbox",
  render: () => (
    <>
      <GalleryRow label="on, off">
        <Checkbox label="Include ignored files" defaultChecked {...sample("checkbox", "on")} />
        <Checkbox label="Show hidden" {...sample("checkbox", "off")} />
      </GalleryRow>
      <GalleryRow label="disabled">
        <Checkbox label="On" defaultChecked disabled {...sample("checkbox", "disabled-on")} />
        <Checkbox label="Off" disabled {...sample("checkbox", "disabled-off")} />
        <GalleryCell narrow>
          <Checkbox label={LONG_LABEL} defaultChecked {...sample("checkbox", "long")} />
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

type Column = "todo" | "doing" | "review" | "done";

const COLUMNS: readonly SegmentedItem<Column>[] = [
  { value: "todo", label: "To Do", icon: "checklist", count: 4 },
  { value: "doing", label: "In Progress", icon: "play.fill", count: 2, countTint: "blue" },
  { value: "review", label: "Review", icon: "magnifyingglass", count: 120, countTint: "orange" },
  { value: "done", label: "Done", icon: "checkmark", count: 12, countTint: "green" },
];

const MODES: readonly SegmentedItem<"chat" | "voice" | "off">[] = [
  { value: "chat", label: "Chat" },
  { value: "voice", label: "Voice" },
  { value: "off", label: "Off", disabled: true },
];

/** A Segmented that keeps its own selection, so the arrows work when the page is opened by hand. */
function LiveSegmented<V extends string>(props: Omit<SegmentedProps<V>, "onChange">) {
  const [value, setValue] = useState(props.value);
  return <Segmented {...props} value={value} onChange={setValue} />;
}

const segmented: GallerySection = {
  id: "segmented",
  title: "Segmented",
  render: () => (
    <>
      <GalleryRow label="md, sm">
        <LiveSegmented items={MODES} value="chat" aria-label="Mode" {...sample("segmented", "md")} />
        <LiveSegmented items={MODES} value="voice" size="sm" aria-label="Mode" {...sample("segmented", "sm")} />
        <LiveSegmented items={MODES} aria-label="No selection" {...sample("segmented", "none")} />
      </GalleryRow>
      <GalleryRow label="icon, count">
        <LiveSegmented items={COLUMNS} value="doing" aria-label="Column" {...sample("segmented", "counts")} />
      </GalleryRow>
      <GalleryRow label="disabled">
        <LiveSegmented items={MODES} value="chat" disabled aria-label="Disabled" {...sample("segmented", "disabled")} />
      </GalleryRow>
    </>
  ),
};

const progress: GallerySection = {
  id: "progress",
  title: "Progress",
  render: () => (
    <>
      <GalleryRow label="value">
        <GalleryCell caption="0">
          <Progress value={0} className="koe-gallery-bar" aria-label="None" {...sample("progress", "zero")} />
        </GalleryCell>
        <GalleryCell caption="35 %">
          <Progress value={0.35} className="koe-gallery-bar" aria-label="Some" {...sample("progress", "some")} />
        </GalleryCell>
        <GalleryCell caption="complete">
          <Progress value={1} className="koe-gallery-bar" aria-label="Complete" {...sample("progress", "complete")} />
        </GalleryCell>
      </GalleryRow>
      <GalleryRow label="edge cases">
        <GalleryCell caption="7 of 4 (clamped)">
          <Progress value={7} total={4} className="koe-gallery-bar" aria-label="Over" {...sample("progress", "over")} />
        </GalleryCell>
        <GalleryCell caption="total 0">
          <Progress value={3} total={0} className="koe-gallery-bar" aria-label="Empty" {...sample("progress", "empty")} />
        </GalleryCell>
        <GalleryCell caption="indeterminate">
          <Progress className="koe-gallery-bar" aria-label="Indeterminate" {...sample("progress", "indeterminate")} />
        </GalleryCell>
      </GalleryRow>
      <GalleryRow label="tint">
        <GalleryCell caption="green">
          <Progress value={3} total={5} tint="green" className="koe-gallery-bar" aria-label="Green" {...sample("progress", "green")} />
        </GalleryCell>
        <GalleryCell caption="purple">
          <Progress value={2} total={5} tint="purple" className="koe-gallery-bar" aria-label="Purple" {...sample("progress", "purple")} />
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

/** The fields, choices and progress: the `primitives-inputs` screen. */
export const INPUT_SECTIONS: readonly GallerySection[] = [textFields, selects, textAreas, switches, segmented, checkboxes, progress];

const BADGE_COUNTS: readonly number[] = [0, 1, 9, 99, 120];

const badges: GallerySection = {
  id: "badge",
  title: "Badge",
  render: () => (
    <>
      <GalleryRow label="orange">
        {BADGE_COUNTS.map((count) => (
          <GalleryCell key={count} caption={count === 0 ? "0 (nothing)" : String(count)}>
            <Badge count={count} {...sample("badge", `orange-${count}`)} />
          </GalleryCell>
        ))}
      </GalleryRow>
      <GalleryRow label="tint">
        <GalleryCell caption="blue">
          <Badge count={3} tint="blue" {...sample("badge", "blue")} />
        </GalleryCell>
        <GalleryCell caption="blue 120">
          <Badge count={120} tint="blue" {...sample("badge", "blue-120")} />
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

const TONES: readonly Tone[] = ["neutral", "info", "warning", "error", "success"];

const pills: GallerySection = {
  id: "pill",
  title: "Pill",
  render: () => (
    <>
      <GalleryRow label="tone">
        {TONES.map((tone) => (
          <Pill key={tone} tone={tone} {...sample("pill", tone)}>
            {tone}
          </Pill>
        ))}
      </GalleryRow>
      <GalleryRow label="icon, tint">
        <Pill tone="success" icon="checkmark.circle" {...sample("pill", "icon")}>
          Merged
        </Pill>
        <Pill tint="purple" icon="arrow.triangle.branch" {...sample("pill", "purple")}>
          feature/sync
        </Pill>
        <Pill tint="teal" {...sample("pill", "teal")}>
          docs
        </Pill>
        <Pill tint="var(--koe-accent)" {...sample("pill", "token")}>
          accent token
        </Pill>
        <GalleryCell narrow>
          <Pill tone="info" icon="info.circle" {...sample("pill", "long")}>
            {LONG_LABEL}
          </Pill>
        </GalleryCell>
      </GalleryRow>
    </>
  ),
};

const dots: GallerySection = {
  id: "status-dot",
  title: "StatusDot",
  render: () => (
    <GalleryRow label="state, tint, size">
      <GalleryCell caption="running">
        <StatusDot state="running" label="Running" {...sample("status-dot", "running")} />
      </GalleryCell>
      <GalleryCell caption="stopped">
        <StatusDot state="stopped" {...sample("status-dot", "stopped")} />
      </GalleryCell>
      <GalleryCell caption="attention">
        <StatusDot state="attention" {...sample("status-dot", "attention")} />
      </GalleryCell>
      <GalleryCell caption="blue">
        <StatusDot tint="blue" {...sample("status-dot", "blue")} />
      </GalleryCell>
      <GalleryCell caption="7 px">
        <StatusDot state="running" size={7} {...sample("status-dot", "size-7")} />
      </GalleryCell>
      <GalleryCell caption="6 px">
        <StatusDot state="attention" size={6} {...sample("status-dot", "size-6")} />
      </GalleryCell>
    </GalleryRow>
  ),
};

const notices: GallerySection = {
  id: "notice",
  title: "Notice",
  wide: true,
  render: () => (
    <div className="koe-gallery-grid">
      <Notice tone="info" title="Engine updated" {...sample("notice", "info")}>
        The engine restarted with version 1.4. Your sessions kept their state.
      </Notice>
      <Notice
        tone="warning"
        title="Remote access is off"
        actions={
          <>
            <Button size="sm">Turn On</Button>
            <Button size="sm" variant="link">
              Learn More
            </Button>
          </>
        }
        {...sample("notice", "warning")}
      >
        Remote devices cannot reach this computer until it is connected.
      </Notice>
      <Notice tone="error" title="Could not start the session" {...sample("notice", "error")}>
        {`${LONG_LABEL}: the folder /home/sam/projects/orbit-notes/packages/sync-server-with-a-very-long-name does not exist.`}
      </Notice>
      <Notice tone="success" {...sample("notice", "success")}>
        Paired with Sam's iPhone.
      </Notice>
      <Notice tone="info" icon={false} {...sample("notice", "no-icon")}>
        No icon, no title.
      </Notice>
    </div>
  ),
};

const emptyStates: GallerySection = {
  id: "empty-state",
  title: "EmptyState",
  wide: true,
  render: () => (
    <div className="koe-gallery-grid">
      <GalleryPanel>
        <EmptyState
          symbol="text.book.closed"
          headline="No knowledge yet"
          footer="Notes the agent keeps about this project show here. Ask it to remember something, or add a note."
          action={<Button variant="primary">Add Note</Button>}
          {...sample("empty-state", "panel")}
        />
      </GalleryPanel>
      <GalleryPanel>
        <EmptyState symbol="bell.badge.fill" headline="Nothing needs you" size="compact" footer="Questions and permissions appear here." {...sample("empty-state", "compact")} />
      </GalleryPanel>
    </div>
  ),
};

/** Badges, pills, dots, notices and empty states: the `primitives-status` screen. */
export const STATUS_SECTIONS: readonly GallerySection[] = [badges, pills, dots, notices, emptyStates];

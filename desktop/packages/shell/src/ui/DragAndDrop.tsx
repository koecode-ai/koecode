/*
 * The shared drag and drop piece, on dnd-kit's pointer sensor: no HTML5 drag, so neither Tauri nor WebKitGTK take
 * the gesture over. A `DragAndDrop` holds `DropZone`s and `DragItem`s; an item inside a zone is also a target, so a
 * drop says before which item of the zone it lands. The piece has no look of its own beyond the cursor and no text
 * selection: during a drag it marks the zone under the pointer (`data-drop-over`), the item under it
 * (`data-drop-before`) and the dragged item (`data-dragging`, with how far it moved in `--koe-drag-x` and
 * `--koe-drag-y`) for the caller's CSS, and removes every mark when the drag ends. The callbacks are `onStart`,
 * `onDrop` and `onCancel`. Where the pointer is during a drag (`useDragPointer`) and where it was let go
 * (`DropResult.point`) come from dnd-kit's own events as well: no timers, no polling.
 */
import {
  type Active,
  type Announcements,
  type CollisionDetection,
  type DragCancelEvent,
  type DragEndEvent,
  type DragMoveEvent,
  DndContext,
  DragOverlay,
  type Over,
  PointerSensor,
  type ScreenReaderInstructions,
  pointerWithin,
  useDndContext,
  useDndMonitor,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import { useText } from "@koe/texts";
import {
  type CSSProperties,
  type ComponentPropsWithRef,
  type ReactNode,
  type Ref,
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { classes } from "./types";
import "./DragAndDrop.css";

/**
 * How far, in CSS pixels, the pointer moves with the button down before a press becomes a drag. Below it the press
 * stays a click and reaches the item and its buttons. The value works in WebKitGTK and WKWebView.
 */
export const DRAG_THRESHOLD = 4;

/** Where a drag ended: the item, the zone it fell on and the item of that zone it fell on, if any. */
export interface DropResult {
  readonly item: string;
  /** The zone the item started in, or null when the item is outside every zone. */
  readonly from: string | null;
  readonly zone: string;
  /**
   * The item of `zone` under the pointer: the drop goes before it. Null when the pointer was on the zone itself.
   * It is `item` when the item fell on itself.
   */
  readonly before: string | null;
  /** Where the pointer was let go, over the window (client coordinates); null when dnd-kit does not say. */
  readonly point: DragPoint | null;
}

/** A point over the window, in CSS pixels from its top left (client coordinates). */
export interface DragPoint {
  readonly x: number;
  readonly y: number;
}

/** Where the pointer is in a drag: where the press that started it was, moved by what dnd-kit says it moved since. */
function pointerOf(event: { readonly activatorEvent: Event | null; readonly delta: { readonly x: number; readonly y: number } }): DragPoint | null {
  const start = event.activatorEvent;
  if (start === null || !("clientX" in start) || !("clientY" in start)) return null;
  const { clientX, clientY } = start as MouseEvent;
  return { x: clientX + event.delta.x, y: clientY + event.delta.y };
}

export interface DragAndDropProps {
  /** A press became a drag of `item`. */
  onStart?: (item: string) => void;
  /** The item fell on a zone. Called once per drag, never after a cancel. */
  onDrop?: (drop: DropResult) => void;
  /** The drag ended without a drop: Escape, or released outside every zone. */
  onCancel?: (item: string) => void;
  /**
   * What follows the pointer while `item` is dragged, drawn above the page (so no scrolling list clips it) at the
   * dragged item's size. Without it nothing follows the pointer: the caller's CSS can move the item itself.
   */
  overlay?: (item: string) => ReactNode;
  children?: ReactNode;
}

interface Hover {
  readonly zone: string | null;
  readonly before: string | null;
}

interface DragState {
  readonly active: string | null;
  readonly hover: Hover;
}

const IDLE: DragState = { active: null, hover: { zone: null, before: null } };
const DragStateContext = createContext<DragState>(IDLE);
/** The zone an item is drawn in, which makes the item a target of that zone. */
const ZoneContext = createContext<string | null>(null);
/** The zones' labels, for the announcements that name the zone of an item target. */
interface ZoneRegistry {
  set(id: string, label: string): void;
  remove(id: string): void;
}
const ZoneRegistryContext = createContext<ZoneRegistry | null>(null);

// dnd-kit keeps one registry of drop targets: zones and items are told apart by their data, and their ids by a prefix.
interface ZoneData {
  readonly kind: "zone";
  readonly id: string;
  readonly label: string;
}
interface ItemTargetData {
  readonly kind: "item";
  readonly id: string;
  readonly zone: string;
  readonly label: string;
}
type TargetData = ZoneData | ItemTargetData;
interface ItemData {
  readonly id: string;
  readonly zone: string | null;
  readonly label: string;
}

const zoneTargetId = (id: string) => `zone:${id}`;
const itemTargetId = (id: string) => `item:${id}`;

function targetData(source: { data: { current?: unknown } } | null | undefined): TargetData | null {
  return (source?.data.current as TargetData | undefined) ?? null;
}

function itemData(source: { data: { current?: unknown } } | null | undefined): ItemData | null {
  return (source?.data.current as ItemData | undefined) ?? null;
}

/** The zone and the item under the pointer: the item first, so `over` names it and its zone comes with it. */
const underPointer: CollisionDetection = (args) => {
  const hits = pointerWithin(args);
  const kind = (hit: (typeof hits)[number]) => (hit.data?.droppableContainer.data.current as TargetData | undefined)?.kind;
  const item = hits.find((hit) => kind(hit) === "item");
  if (item) return [item];
  const zone = hits.find((hit) => kind(hit) === "zone");
  return zone ? [zone] : [];
};

function hoverOf(over: Over | null): Hover {
  const target = targetData(over);
  if (target === null) return IDLE.hover;
  return target.kind === "item" ? { zone: target.zone, before: target.id } : { zone: target.id, before: null };
}

function zoneLabelOf(target: TargetData, zones: ReadonlyMap<string, string>): string {
  return target.kind === "zone" ? target.label : (zones.get(target.zone) ?? target.zone);
}

/** Holds the zones and items of one drag and drop area and says what happened to the caller. */
export function DragAndDrop({ onStart, onDrop, onCancel, overlay, children }: DragAndDropProps) {
  const t = useText();
  const sensors = useSensors(useSensor(PointerSensor, { activationConstraint: { distance: DRAG_THRESHOLD } }));
  const zones = useMemo(() => new Map<string, string>(), []);
  const zoneRegistry = useMemo<ZoneRegistry>(
    () => ({
      set: (id, label) => zones.set(id, label),
      remove: (id) => zones.delete(id),
    }),
    [zones],
  );

  // dnd-kit's live region and hidden instructions, with the package's texts instead of its English ones. Its
  // instruction and announcement tables name their entries after dnd-kit's own events, not HTML5 drag.
  const accessibility = useMemo(() => {
    const label = (source: { data: { current?: unknown } }) => itemData(source)?.label ?? "";
    const where = (over: Over | null) => {
      const target = targetData(over);
      if (target === null) return null;
      return { zone: zoneLabelOf(target, zones), before: target.kind === "item" ? target.label : null };
    };
    const announceOver = ({ active, over }: { active: Active; over: Over | null }) => {
      const place = where(over);
      if (place === null) return t("drag_announce_outside", label(active));
      return place.before === null
        ? t("drag_announce_over_zone", label(active), place.zone)
        : t("drag_announce_over_item", label(active), place.zone, place.before);
    };
    const announceEnd = ({ active, over }: { active: Active; over: Over | null }) => {
      const place = where(over);
      if (place === null) return t("drag_announce_cancel", label(active));
      return place.before === null
        ? t("drag_announce_drop_zone", label(active), place.zone)
        : t("drag_announce_drop_item", label(active), place.zone, place.before);
    };
    const instructions = t("drag_instructions");
    const screenReaderInstructions: ScreenReaderInstructions = { draggable: instructions };
    const announcements: Announcements = {
      onDragStart: ({ active }) => t("drag_announce_start", label(active)),
      onDragOver: announceOver,
      onDragEnd: announceEnd,
      onDragCancel: ({ active }) => t("drag_announce_cancel", label(active)),
    };
    return { screenReaderInstructions, announcements };
  }, [t, zones]);

  const handleEnd = useCallback(
    (event: DragEndEvent) => {
      const item = String(event.active.id);
      const hover = hoverOf(event.over);
      if (hover.zone === null) {
        onCancel?.(item);
        return;
      }
      onDrop?.({ item, from: itemData(event.active)?.zone ?? null, zone: hover.zone, before: hover.before, point: pointerOf(event) });
    },
    [onDrop, onCancel],
  );

  const handleCancel = useCallback((event: DragCancelEvent) => onCancel?.(String(event.active.id)), [onCancel]);

  return (
    <DndContext
      sensors={sensors}
      collisionDetection={underPointer}
      accessibility={accessibility}
      autoScroll={false}
      onDragEnd={handleEnd}
      onDragCancel={handleCancel}
    >
      <ZoneRegistryContext.Provider value={zoneRegistry}>
        <DragTracker onStart={onStart} overlay={overlay}>
          {children}
        </DragTracker>
      </ZoneRegistryContext.Provider>
    </DndContext>
  );
}

/**
 * Turns dnd-kit's state into the piece's: which item is dragged and what is under the pointer, changing only when
 * one of them changes, so the zones and items do not draw again on every pointer move.
 */
function DragTracker({ onStart, overlay, children }: { onStart: ((item: string) => void) | undefined; overlay: ((item: string) => ReactNode) | undefined; children: ReactNode }) {
  const { active, over } = useDndContext();
  const activeId = active === null ? null : String(active.id);
  const hover = hoverOf(over);
  const state = useMemo<DragState>(
    () => (activeId === null ? IDLE : { active: activeId, hover: { zone: hover.zone, before: hover.before } }),
    [activeId, hover.zone, hover.before],
  );

  const startRef = useRef(onStart);
  startRef.current = onStart;
  useEffect(() => {
    if (activeId === null) return;
    startRef.current?.(activeId);
    // While a drag is on, the whole document shows the grabbing cursor and selects no text.
    const root = document.documentElement;
    root.setAttribute("data-koe-dragging", "");
    return () => root.removeAttribute("data-koe-dragging");
  }, [activeId]);

  return (
    <DragStateContext.Provider value={state}>
      {children}
      {overlay !== undefined && (
        <DragOverlay className="koe-ui-drag-overlay" dropAnimation={null}>
          {activeId === null ? null : overlay(activeId)}
        </DragOverlay>
      )}
    </DragStateContext.Provider>
  );
}

/**
 * The item dragged and where the pointer is, over the window, while a drag of this area is on (null otherwise): from
 * dnd-kit's start, move, end and cancel, so only the component that asks draws again as the pointer moves.
 */
export function useDragPointer(): { readonly item: string; readonly point: DragPoint } | null {
  const [state, setState] = useState<{ readonly item: string; readonly point: DragPoint } | null>(null);
  useDndMonitor({
    onDragMove: (event: DragMoveEvent) => {
      const point = pointerOf(event);
      const item = String(event.active.id);
      setState((last) => (point === null ? null : last !== null && last.item === item && last.point.x === point.x && last.point.y === point.y ? last : { item, point }));
    },
    onDragEnd: () => setState(null),
    onDragCancel: () => setState(null),
  });
  return state;
}

function mergeRefs<T>(...refs: (Ref<T> | undefined)[]): (node: T | null) => void {
  return (node) => {
    for (const ref of refs) {
      if (typeof ref === "function") ref(node);
      else if (ref) (ref as { current: T | null }).current = node;
    }
  };
}

export interface DropZoneProps extends ComponentPropsWithRef<"div"> {
  /** The zone's id, as `onDrop` gives it back. */
  zone: string;
  /** What screen readers call the zone in the announcements, localized by the caller. */
  label: string;
}

/** A drop zone on an element of the caller's, such as a segment of a control: what `DropZone` is made of. */
export interface DropZoneTarget {
  /** Goes on the element that is the zone. */
  readonly ref: (node: HTMLElement | null) => void;
  /** An item is being dragged over the zone. */
  readonly over: boolean;
}

/**
 * Makes the caller's element a zone with id `zone`, for a place `DropZone`'s `<div>` cannot go (a segment of a
 * `Segmented`). It has no items of its own: a drop on it always has `before` null.
 */
export function useDropZone(zone: string, label: string): DropZoneTarget {
  const registry = useContext(ZoneRegistryContext);
  const state = useContext(DragStateContext);
  const data = useMemo<ZoneData>(() => ({ kind: "zone", id: zone, label }), [zone, label]);
  const { setNodeRef } = useDroppable({ id: zoneTargetId(zone), data });
  useEffect(() => {
    registry?.set(zone, label);
    return () => registry?.remove(zone);
  }, [registry, zone, label]);
  return { ref: setNodeRef, over: state.active !== null && state.hover.zone === zone };
}

/** A place items can be dropped on. Items drawn inside it are its targets, in the order the caller draws them. */
export function DropZone({ zone, label, className, ref, children, ...rest }: DropZoneProps) {
  const target = useDropZone(zone, label);
  const setRef = useMemo(() => mergeRefs(target.ref, ref), [target.ref, ref]);
  return (
    <div
      {...rest}
      ref={setRef}
      className={classes("koe-ui-drop-zone", className)}
      data-drop-over={target.over ? "" : undefined}
    >
      <ZoneContext.Provider value={zone}>{children}</ZoneContext.Provider>
    </div>
  );
}

export interface DragItemProps extends ComponentPropsWithRef<"div"> {
  /** The item's id, as the callbacks give it back. */
  item: string;
  /** What screen readers call the item in the announcements, localized by the caller. */
  label: string;
  /** The item stays a target but cannot be dragged (for example, without a connection to the engine). */
  disabled?: boolean;
}

/** An item that can be dragged with the pointer and, inside a `DropZone`, a target of that zone. */
export function DragItem({ item, label, disabled = false, className, style, onPointerDown, ref, children, ...rest }: DragItemProps) {
  const zone = useContext(ZoneContext);
  const state = useContext(DragStateContext);
  const dragData = useMemo<ItemData>(() => ({ id: item, zone, label }), [item, zone, label]);
  const asTarget = useMemo<ItemTargetData>(() => ({ kind: "item", id: item, zone: zone ?? "", label }), [item, zone, label]);
  const drag = useDraggable({ id: item, data: dragData, disabled });
  const drop = useDroppable({ id: itemTargetId(item), data: asTarget, disabled: zone === null });
  const setRef = useMemo(() => mergeRefs(drag.setNodeRef, drop.setNodeRef, ref), [drag.setNodeRef, drop.setNodeRef, ref]);
  // Only the description and the role's name from dnd-kit: the item keeps its own role and focus order, as the
  // pointer is the only way to drag it.
  const { "aria-describedby": describedBy, "aria-roledescription": roleDescription } = drag.attributes;
  const startDrag = disabled ? undefined : drag.listeners?.onPointerDown;
  const dragging = state.active === item;
  const hovered = state.active !== null && zone !== null && state.hover.zone === zone && state.hover.before === item;
  // How far the dragged item has moved, for the caller's CSS to make it follow the pointer if it wants to.
  const moved =
    dragging && drag.transform !== null
      ? ({ "--koe-drag-x": `${drag.transform.x}px`, "--koe-drag-y": `${drag.transform.y}px` } as CSSProperties)
      : undefined;
  return (
    <div
      aria-describedby={disabled ? undefined : describedBy}
      aria-roledescription={disabled ? undefined : roleDescription}
      {...rest}
      ref={setRef}
      className={classes("koe-ui-drag-item", className)}
      style={moved ? { ...style, ...moved } : style}
      onPointerDown={(event) => {
        onPointerDown?.(event);
        // React hands the item the presses of what the item's content portals out of it (a row's dialog, its menu,
        // its popover): those are not on the item, and a drag must not start from them, or a press that moves a few
        // pixels on a dialog's button drags the row behind it and dnd-kit swallows the button's click.
        if (event.defaultPrevented || !(event.target instanceof Node) || !event.currentTarget.contains(event.target)) return;
        startDrag?.(event);
      }}
      data-drag-disabled={disabled ? "" : undefined}
      data-dragging={dragging ? "" : undefined}
      data-drop-before={hovered ? "" : undefined}
    >
      {children}
    </div>
  );
}

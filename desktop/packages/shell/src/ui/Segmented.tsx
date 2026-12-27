import { Radio } from "@base-ui/react/radio";
import { RadioGroup } from "@base-ui/react/radio-group";
import type { ButtonHTMLAttributes, ComponentPropsWithRef, Ref } from "react";
import { Icon } from "../icons/Icon";
import { Badge } from "./Badge";
import type { IconName } from "../icons/symbols";
import { type ControlSize, type Tint, classes, tintStyle } from "./types";
import "./Segmented.css";

/** The attributes a caller puts on one segment's `<button>`: its `data-*`, `ref` (a drop zone's), `title`, `aria-*`… */
export type SegmentAttributes = ButtonHTMLAttributes<HTMLButtonElement> & {
  ref?: Ref<HTMLButtonElement> | ((node: HTMLElement | null) => void);
  [attribute: `data-${string}`]: string | number | boolean | undefined;
};

export interface SegmentedItem<V extends string> {
  value: V;
  label: string;
  /** A leading symbol. */
  icon?: IconName;
  /** A trailing count, such as the cards in a board column. */
  count?: number;
  /** The colour of the count; the secondary text colour by default. */
  countTint?: Tint | undefined;
  /**
   * How many things are pending, on the symbol's top-trailing corner: the red {@link Badge} of `corner`, nothing at
   * zero. Name the count in the segment's `aria-label` with {@link badgeLabel}: the badge itself is not read.
   */
  badge?: number | undefined;
  disabled?: boolean;
  /** Extra attributes for this segment's `<button>`. Its role, state, tab stop and `type` stay the control's. */
  attributes?: SegmentAttributes;
}

export interface SegmentedProps<V extends string>
  extends Omit<ComponentPropsWithRef<"div">, "role" | "onChange" | "children" | "defaultValue"> {
  items: readonly SegmentedItem<V>[];
  /** The selected segment; none when it is missing or not among the items. */
  value?: V | undefined;
  onChange: (value: V) => void;
  size?: ControlSize;
  /** Disables every segment. */
  disabled?: boolean;
  /**
   * Only the segments' symbols, as the Mac's segmented picker of images (a toolbar's view selector): each label
   * becomes its segment's accessible name and tooltip.
   */
  iconOnly?: boolean;
}

/** The px size of a segment's symbol at each control size. */
export const SEGMENTED_ICON_SIZE: Readonly<Record<ControlSize, number>> = { sm: 12, md: 14 };

/**
 * A row of mutually exclusive segments: the Mac's `.pickerStyle(.segmented)`, on Base UI's radio group: Tab enters on the selected
 * segment (the first enabled one when none is selected), and the arrow keys, Home and End move and select,
 * skipping disabled segments, as native radios do. Give it a name with `aria-label`.
 *
 * `className`, the other attributes and `ref` go on the group's `<div>`; each segment's own go in its `attributes`.
 */
export function Segmented<V extends string>({ items, value, onChange, size = "md", disabled = false, iconOnly = false, className, ...rest }: SegmentedProps<V>) {
  const enabled = items.map((item) => !disabled && !item.disabled && !item.attributes?.disabled);
  const selected = items.findIndex((item) => item.value === value);

  return (
    <RadioGroup<V | null>
      {...rest}
      className={classes("koe-ui-segmented", className)}
      data-size={size}
      data-icon-only={iconOnly || undefined}
      aria-disabled={disabled || undefined}
      value={selected >= 0 ? items[selected]!.value : null}
      onKeyDown={(event) => {
        // Base UI's radio group leaves Home and End to the page, as native radios do; ours go to the ends.
        rest.onKeyDown?.(event);
        if (event.defaultPrevented || (event.key !== "Home" && event.key !== "End")) return;
        const to = event.key === "Home" ? enabled.indexOf(true) : enabled.lastIndexOf(true);
        if (to < 0) return;
        event.preventDefault();
        event.currentTarget.querySelectorAll<HTMLButtonElement>(":scope > .koe-ui-segmented-segment")[to]?.focus();
        if (to !== selected) onChange(items[to]!.value);
      }}
      onValueChange={(next) => {
        if (next !== null && next !== value) onChange(next);
      }}
    >
      {items.map((item, index) => {
        // Role, state, tab stop, type and value stay the control's.
        const { className: segmentClass, role: _role, tabIndex: _tabIndex, type: _type, disabled: _disabled, value: _value, ...attributes } = item.attributes ?? {};
        return (
          <Radio.Root<V | null>
            key={item.value}
            value={item.value}
            disabled={!enabled[index]}
            {...(iconOnly ? { "aria-label": item.label, title: item.label } : {})}
            // Base UI types the radio as a span; with `nativeButton` it renders our button, which these attributes are for.
            {...(attributes as object)}
            nativeButton
            render={<button type="button" />}
            className={classes("koe-ui-segmented-segment", segmentClass)}
          >
            {item.icon ? <Icon name={item.icon} size={SEGMENTED_ICON_SIZE[size]} className="koe-ui-segmented-icon" /> : null}
            {item.badge === undefined ? null : <Badge count={item.badge} placement="corner" />}
            {iconOnly ? null : <span className="koe-ui-segmented-label">{item.label}</span>}
            {/* A space between label and count keeps them apart in the accessible name; a flex row drops it. */}
            {item.count === undefined ? null : (
              <>
                {" "}
                <span className="koe-ui-segmented-count" style={tintStyle(item.countTint, undefined)}>
                  {item.count}
                </span>
              </>
            )}
          </Radio.Root>
        );
      })}
    </RadioGroup>
  );
}

import { Select as BaseSelect } from "@base-ui/react/select";
import { type ComponentPropsWithRef, type CSSProperties, useCallback, useRef, useState } from "react";
import { Icon } from "../icons/Icon";
import { type IconSource, SourceIcon } from "../icons/IconSource";
import { MENU_ICON_SIZE } from "./Menu";
import { useOverlayPanel } from "./overlayRegistry";
import { useTransient } from "./transients";
import { type ControlSize, classes } from "./types";
import "./Menu.css";
import "./Select.css";

/** One choice of a {@link Select}. */
export interface SelectOption<V extends string> {
  value: V;
  label: string;
  disabled?: boolean;
  /** A symbol (or a logo) before the label in the list. */
  icon?: IconSource | undefined;
}

export interface SelectProps<V extends string>
  extends Omit<ComponentPropsWithRef<"button">, "type" | "value" | "defaultValue" | "onChange" | "children"> {
  options: readonly SelectOption<V>[];
  /** The chosen value (controlled). One that is not among the options shows no label. */
  value?: V;
  /** The value chosen at first, when `value` is not given (uncontrolled). */
  defaultValue?: V;
  /** The value the user picked. */
  onChange?: (value: V) => void;
  size?: ControlSize;
  /** What the closed control shows while nothing among the options is chosen. */
  placeholder?: string;
  /** The name a form sends the value under. */
  name?: string | undefined;
  /** A form needs a value. */
  required?: boolean | undefined;
  /** A symbol (or a logo) inside the button, before the label: the Mac's menu button with a `Label` (TaskCardView.swift). */
  icon?: IconSource | undefined;
  /** The symbol's colour, a CSS colour; the label's colour unless said. */
  iconColor?: string | undefined;
}

/** The px size of the chevrons at each control size. */
export const SELECT_CHEVRON_SIZE: Readonly<Record<ControlSize, number>> = { sm: 10, md: 12 };

/** The px size of the symbol inside the button at each control size. */
export const SELECT_ICON_SIZE: Readonly<Record<ControlSize, number>> = { sm: 12, md: 14 };

/**
 * A pop-up button: the Mac's menu `Picker`, bordered, with the current option's label and the up/down chevrons at
 * the trailing edge, on Base UI's select. With `icon`, the symbol goes inside the button, before the label. Its list is drawn like a `Menu` (same panel, items, highlight and
 * checkmark gutter, the chosen option ticked), below the button and kept inside the window; disabled options cannot
 * be chosen. Its open list is one of the transient overlays (transients.ts), so a press on it does not close a popover
 * the select sits in, and a press outside closes both. With no value, a value that is not among the options or an empty list, nothing is chosen, so no label
 * shows (or the `placeholder`) and nothing throws. A hidden input sends the value with a form.
 *
 * `className` goes on the wrapper that also holds the chevrons; every other attribute and `ref` go on the trigger's
 * `<button role="combobox">`.
 */
export function Select<V extends string>({
  options,
  value,
  defaultValue,
  onChange,
  size = "md",
  placeholder,
  name,
  required,
  disabled,
  className,
  icon,
  iconColor,
  ...rest
}: SelectProps<V>) {
  const [open, setOpen] = useState(false);
  const coverPanel = useOverlayPanel(open);
  const wrapper = useRef<HTMLSpanElement>(null);
  const popup = useRef<HTMLDivElement | null>(null);
  useTransient(open, {
    panel: () => popup.current,
    anchor: () => wrapper.current,
    onDismiss: () => setOpen(false),
    returnFocus: () => wrapper.current?.querySelector<HTMLElement>(".koe-ui-select-control") ?? null,
  });
  const setPopup = useCallback(
    (node: HTMLDivElement | null) => {
      popup.current = node;
      coverPanel(node);
    },
    [coverPanel],
  );
  const iconWidth: CSSProperties | undefined =
    icon === undefined ? undefined : ({ "--koe-ui-select-icon-w": `${SELECT_ICON_SIZE[size]}px` } as CSSProperties);
  const known = (candidate: V | undefined): candidate is V =>
    candidate !== undefined && options.some((option) => option.value === candidate);
  const controlled = value !== undefined;
  const labelOf = (chosen: V | null) => options.find((option) => option.value === chosen)?.label ?? placeholder ?? "";
  return (
    <span ref={wrapper} className={classes("koe-ui-select", className)} data-size={size} data-icon={icon === undefined ? undefined : ""} style={iconWidth}>
      <BaseSelect.Root<V>
        {...(controlled ? { value: known(value) ? value : null } : { defaultValue: known(defaultValue) ? defaultValue : null })}
        onValueChange={(next) => {
          if (next !== null) onChange?.(next);
        }}
        open={open}
        onOpenChange={setOpen}
        name={name}
        required={required}
        disabled={disabled}
        modal={false}
      >
        {/* Base UI types the trigger's attributes for its own element; these are the button's. */}
        <BaseSelect.Trigger {...(rest as object)} className="koe-ui-select-control">
          {icon !== undefined && (
            <span className="koe-ui-select-icon" style={iconColor === undefined ? undefined : { color: iconColor }}>
              <SourceIcon source={icon} size={SELECT_ICON_SIZE[size]} />
            </span>
          )}
          <BaseSelect.Value className="koe-ui-select-value">{(chosen: V | null) => labelOf(chosen)}</BaseSelect.Value>
        </BaseSelect.Trigger>
        {/* As wide as the widest option, as the native <select> was: the labels are drawn by CSS, so no text is doubled. */}
        <span className="koe-ui-select-sizer" aria-hidden="true">
          {[...options.map((option) => option.label), ...(known(controlled ? value : defaultValue) ? [] : [placeholder ?? ""])].map(
            (label, index) => (
              <span key={index} data-label={label} />
            ),
          )}
        </span>
        <Icon name="chevron.up.chevron.down" size={SELECT_CHEVRON_SIZE[size]} className="koe-ui-select-chevron" />
        <BaseSelect.Portal>
          <BaseSelect.Positioner
            className="koe-ui-menu-positioner"
            alignItemWithTrigger={false}
            side="bottom"
            align="start"
            sideOffset={4}
            collisionPadding={8}
            positionMethod="fixed"
          >
            <BaseSelect.Popup
              ref={setPopup}
              className="koe-ui-menu koe-ui-select-popup"
              data-checkable=""
              data-icons={options.some((option) => option.icon !== undefined) ? "" : undefined}
            >
              {options.map((option) => (
                <BaseSelect.Item
                  key={option.value}
                  value={option.value}
                  disabled={option.disabled}
                  className="koe-ui-menu-item koe-ui-select-item"
                  data-value={option.value}
                >
                  <span className="koe-ui-menu-check">
                    <BaseSelect.ItemIndicator>
                      <Icon name="checkmark" size={MENU_ICON_SIZE} weight="semibold" />
                    </BaseSelect.ItemIndicator>
                  </span>
                  {option.icon !== undefined && (
                    <span className="koe-ui-menu-icon" aria-hidden="true">
                      <SourceIcon source={option.icon} size={MENU_ICON_SIZE} />
                    </span>
                  )}
                  <BaseSelect.ItemText className="koe-ui-menu-label">{option.label}</BaseSelect.ItemText>
                </BaseSelect.Item>
              ))}
            </BaseSelect.Popup>
          </BaseSelect.Positioner>
        </BaseSelect.Portal>
      </BaseSelect.Root>
    </span>
  );
}

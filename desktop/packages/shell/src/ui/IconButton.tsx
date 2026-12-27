import type { ComponentPropsWithRef } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { type ControlSize, classes } from "./types";
import "./IconButton.css";

export interface IconButtonProps extends Omit<ComponentPropsWithRef<"button">, "type" | "children" | "aria-label"> {
  /** The SF Symbol it shows. */
  icon: IconName;
  /** What it does, in words: its accessible name and its tooltip. Required, since the button shows no text. */
  label: string;
  size?: ControlSize;
  /** `plain` (the default) is a bare symbol, as in the Mac's headers and bars; `default` adds the bordered frame. */
  variant?: "plain" | "default";
  /** A toolbar toggle: sets `aria-pressed` and draws the symbol in the accent on the selected tint. */
  pressed?: boolean;
  type?: "button" | "submit" | "reset";
}

/** The px size of the symbol at each control size. */
export const ICON_BUTTON_ICON_SIZE: Readonly<Record<ControlSize, number>> = { sm: 14, md: 16 };

/**
 * A square button that shows only a symbol. Its label is its accessible name and its tooltip (`title`, unless the
 * caller gives a longer one). Every other attribute and `ref` go on the `<button>`; `className` is added to its own.
 */
export function IconButton({ icon, label, size = "md", variant = "plain", pressed, type = "button", className, title, ...rest }: IconButtonProps) {
  return (
    <button
      {...rest}
      type={type}
      className={classes("koe-ui-icon-button", className)}
      data-variant={variant}
      data-size={size}
      aria-label={label}
      aria-pressed={pressed}
      title={title ?? label}
    >
      <Icon name={icon} size={ICON_BUTTON_ICON_SIZE[size]} />
    </button>
  );
}

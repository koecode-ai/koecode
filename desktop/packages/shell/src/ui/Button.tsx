import type { ComponentPropsWithRef } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { type ControlSize, classes } from "./types";
import "./Button.css";

/**
 * The visual role of a button, as the Mac draws it:
 * - `default`: `.bordered`, the neutral push button;
 * - `primary`: `.borderedProminent`, filled with the accent;
 * - `destructive`: filled with the system red, for an action that cannot be undone;
 * - `link`: `.link`, accent text with no frame;
 * - `plain`: `.plain`, no frame and no fill, in the surrounding text colour.
 */
export type ButtonVariant = "default" | "primary" | "destructive" | "link" | "plain";

/** A button's size: the shared control sizes, and `lg`, the Mac's `.controlSize(.large)` (--koe-control-h-lg). */
export type ButtonSize = ControlSize | "lg";

export interface ButtonProps extends Omit<ComponentPropsWithRef<"button">, "type"> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  /** `button` unless said, so a button never submits the form around it by accident. */
  type?: "button" | "submit" | "reset";
  /** A leading symbol. */
  icon?: IconName;
}

/** The px size of a button's symbol at each control size. */
export const BUTTON_ICON_SIZE: Readonly<Record<ButtonSize, number>> = { sm: 12, md: 14, lg: 16 };

/**
 * A push button. Its label is `children` and truncates with an ellipsis when it does not fit. Every other attribute
 * (`onClick`, `disabled`, `title`, `aria-*`, `data-*`, `ref`) goes on the `<button>`; `className` is added to its own.
 */
export function Button({ variant = "default", size = "md", type = "button", icon, className, children, ...rest }: ButtonProps) {
  return (
    <button {...rest} type={type} className={classes("koe-ui-button", className)} data-variant={variant} data-size={size}>
      {icon ? <Icon name={icon} size={BUTTON_ICON_SIZE[size]} className="koe-ui-button-icon" /> : null}
      {children === undefined || children === null || children === false ? null : <span className="koe-ui-button-label">{children}</span>}
    </button>
  );
}

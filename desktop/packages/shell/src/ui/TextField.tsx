import type { ComponentPropsWithRef } from "react";
import { type ControlSize, classes } from "./types";
import "./TextField.css";

/** The `<input>` types a text field takes: the ones that hold a line of text, and a date with its time typed in one. */
export type TextFieldType = "text" | "search" | "url" | "email" | "password" | "tel" | "number" | "datetime-local";

export interface TextFieldProps extends Omit<ComponentPropsWithRef<"input">, "type" | "size" | "onChange"> {
  type?: TextFieldType;
  size?: ControlSize;
  /** The new text, on every keystroke. */
  onChange?: (text: string) => void;
  /** The value is wrong: sets `aria-invalid` and draws the border in the error colour. */
  invalid?: boolean;
}

/**
 * A single-line text field: the Mac's `.textFieldStyle(.roundedBorder)` (apple/macOS/Views/NewSessionView.swift).
 * Controlled with `value` or uncontrolled with `defaultValue`. Every other attribute (`placeholder`, `disabled`,
 * `id`, `aria-*`, `data-*`, `ref`) goes on the `<input>`; `className` is added to its own.
 */
export function TextField({ type = "text", size = "md", onChange, invalid, className, ...rest }: TextFieldProps) {
  return (
    <input
      {...rest}
      type={type}
      className={classes("koe-ui-text-field", className)}
      data-size={size}
      aria-invalid={invalid ? true : rest["aria-invalid"]}
      onChange={onChange ? (event) => onChange(event.currentTarget.value) : undefined}
    />
  );
}

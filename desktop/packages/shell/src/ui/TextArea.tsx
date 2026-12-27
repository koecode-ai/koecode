import type { ComponentPropsWithRef } from "react";
import { classes } from "./types";
import "./TextArea.css";

export interface TextAreaProps extends Omit<ComponentPropsWithRef<"textarea">, "onChange"> {
  /** The new text, on every keystroke. */
  onChange?: (text: string) => void;
  /** The value is wrong: sets `aria-invalid` and draws the border in the error colour. */
  invalid?: boolean;
}

/**
 * A multi-line text field with the look of the Mac's rounded-border field. `rows` sets its height in lines; the user
 * can make it taller. Every other attribute and `ref` go on the `<textarea>`; `className` is added to its own.
 */
export function TextArea({ onChange, invalid, className, ...rest }: TextAreaProps) {
  return (
    <textarea
      {...rest}
      className={classes("koe-ui-text-area", className)}
      aria-invalid={invalid ? true : rest["aria-invalid"]}
      onChange={onChange ? (event) => onChange(event.currentTarget.value) : undefined}
    />
  );
}

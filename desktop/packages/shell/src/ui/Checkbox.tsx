import { Checkbox as BaseCheckbox } from "@base-ui/react/checkbox";
import type { ComponentPropsWithRef, ReactNode } from "react";
import { Icon } from "../icons/Icon";
import { classes } from "./types";
import "./Checkbox.css";

export interface CheckboxProps
  extends Omit<ComponentPropsWithRef<"button">, "type" | "role" | "value" | "defaultValue" | "onChange" | "children"> {
  /** Ticked (controlled). */
  checked?: boolean | undefined;
  /** Ticked at first, when `checked` is not given (uncontrolled). */
  defaultChecked?: boolean | undefined;
  /** Ticked or not. */
  onChange?: (checked: boolean) => void;
  /** The name a form sends it under. */
  name?: string | undefined;
  /** Shown but not changeable by the user. */
  readOnly?: boolean | undefined;
  /** A form needs it on. */
  required?: boolean | undefined;
  /** The visible label, after the box as on the Mac; clicking it toggles too. Without it, pass `aria-label`. */
  label?: ReactNode;
}

/** The px size of the checkmark inside the box. */
export const CHECKBOX_MARK_SIZE = 10;

/**
 * A check box: the Mac's 14 px box, filled with the accent and a white checkmark when ticked, on Base UI's checkbox.
 * The box is a `<button role="checkbox">`, so Space toggles it and it sits in the tab order; `aria-checked` and
 * `data-checked` follow it, and a hidden checkbox sends it with a form.
 *
 * `className` goes on the `<label>` around it; every other attribute and `ref` go on the box's `<button>`.
 */
export function Checkbox({ checked, defaultChecked, onChange, label, disabled, readOnly, required, className, ...rest }: CheckboxProps) {
  return (
    <label className={classes("koe-ui-checkbox", className)} data-disabled={disabled ? "true" : undefined}>
      <span className="koe-ui-checkbox-box">
        <BaseCheckbox.Root
          // Base UI types the root as a span; with `nativeButton` it renders our button, which these attributes are for.
          {...(rest as object)}
          nativeButton
          render={<button type="button" />}
          className="koe-ui-checkbox-control"
          checked={checked}
          defaultChecked={defaultChecked}
          disabled={disabled}
          readOnly={readOnly}
          required={required}
          onCheckedChange={(next) => onChange?.(next)}
        >
          <Icon name="checkmark" size={CHECKBOX_MARK_SIZE} weight="semibold" className="koe-ui-checkbox-mark" />
        </BaseCheckbox.Root>
      </span>
      {label === undefined || label === null || label === false ? null : <span className="koe-ui-checkbox-label">{label}</span>}
    </label>
  );
}

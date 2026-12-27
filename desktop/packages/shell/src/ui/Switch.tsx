import { Switch as BaseSwitch } from "@base-ui/react/switch";
import type { ComponentPropsWithRef, ReactNode } from "react";
import { classes } from "./types";
import "./Switch.css";

export interface SwitchProps
  extends Omit<ComponentPropsWithRef<"button">, "type" | "role" | "value" | "defaultValue" | "onChange" | "children"> {
  /** On (controlled). */
  checked?: boolean | undefined;
  /** On at first, when `checked` is not given (uncontrolled). */
  defaultChecked?: boolean | undefined;
  /** On or off. */
  onChange?: (checked: boolean) => void;
  /** The name a form sends it under. */
  name?: string | undefined;
  /** Shown but not changeable by the user. */
  readOnly?: boolean | undefined;
  /** A form needs it on. */
  required?: boolean | undefined;
  /** The visible label, before the switch as on the Mac; clicking it toggles too. Without it, pass `aria-label`. */
  label?: ReactNode;
}

/**
 * An on/off switch: the Mac's small `.toggleStyle(.switch)` (apple/Shared/MCPServers/ProjectMCPView.swift),
 * on Base UI's switch. The track is a `<button role="switch">`, so Space toggles it and it sits in the tab order;
 * `aria-checked` and `data-checked` follow it, controlled (`checked`) or not (`defaultChecked`); a hidden checkbox
 * sends it with a form.
 *
 * `className` goes on the `<label>` around it; every other attribute and `ref` go on the track's `<button>`.
 */
export function Switch({ checked, defaultChecked, onChange, label, disabled, readOnly, required, className, ...rest }: SwitchProps) {
  return (
    <label className={classes("koe-ui-switch", className)} data-disabled={disabled ? "true" : undefined}>
      {label === undefined || label === null || label === false ? null : <span className="koe-ui-switch-label">{label}</span>}
      <span className="koe-ui-switch-box">
        <BaseSwitch.Root
          // Base UI types the root as a span; with `nativeButton` it renders our button, which these attributes are for.
          {...(rest as object)}
          nativeButton
          render={<button type="button" />}
          className="koe-ui-switch-control"
          checked={checked}
          defaultChecked={defaultChecked}
          disabled={disabled}
          readOnly={readOnly}
          required={required}
          onCheckedChange={(next) => onChange?.(next)}
        >
          <BaseSwitch.Thumb className="koe-ui-switch-knob" aria-hidden="true" />
        </BaseSwitch.Root>
      </span>
    </label>
  );
}

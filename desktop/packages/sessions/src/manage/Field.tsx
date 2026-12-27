/* One labelled field of the app's sheets («Nueva sesión», «Nuevo proyecto»). */
import { type ReactNode, useId } from "react";

/**
 * One field of the form, as the Mac's sheet draws it: its label above in subheadline medium secondary, the control,
 * and an optional note under it. A label wraps its control; a `group` (a control and its button) is named instead.
 */
export function Field({ label, note, group = false, children }: { label: string; note?: string | undefined; group?: boolean; children: ReactNode }) {
  const id = useId();
  const content = (
    <>
      <span className="koe-form-label" id={group ? id : undefined}>
        {label}
      </span>
      {children}
      {note !== undefined && <span className="koe-form-note">{note}</span>}
    </>
  );
  return group ? (
    <div className="koe-form-field" role="group" aria-labelledby={id}>
      {content}
    </div>
  ) : (
    <label className="koe-form-field">{content}</label>
  );
}

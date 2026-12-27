import {
  Children,
  type ComponentPropsWithRef,
  cloneElement,
  Fragment,
  isValidElement,
  type KeyboardEvent,
  type ReactElement,
  type ReactNode,
  useId,
  useState,
} from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { classes } from "./types";
import "./Form.css";

/** The px size of a form group's header symbol (a `Label` in a `.grouped` form's section header). */
export const FORM_GROUP_ICON_SIZE = 13;

/** The px size of a row's leading symbol and of the chevron of a row that opens a page. */
const FORM_ROW_ICON_SIZE = 14;

export interface FormGroupProps extends Omit<ComponentPropsWithRef<"div">, "title" | "children"> {
  /** The section header's title. It names the group for assistive technology. */
  title?: ReactNode;
  /** The symbol before the title, as in the Mac's `Label(title, systemImage:)`. */
  icon?: IconName | undefined;
  /** A note under the rows, drawn as a {@link FormFooter}. */
  footer?: ReactNode;
  /** The rows, usually `FormRow`s. */
  children?: ReactNode;
}

/**
 * A section of a grouped form (`Form { Section { … } header: { Label } footer: { Text } }.formStyle(.grouped)`,
 * apple/Shared/Views/SharedGeneralSettingsView.swift): a header with a symbol and a title, the rows in
 * one container on the subtle fill (`--koe-fill-subtle`) with radius 10, a separator between two rows and none
 * after the last, and an optional footer.
 *
 * With a title the root is a `group` named by it. `className`, the other attributes and `ref` go on the root.
 */
export function FormGroup({ title, icon, footer, className, children, ...rest }: FormGroupProps) {
  const headerId = useId();
  const hasTitle = title !== undefined && title !== null && title !== false;
  const hasFooter = footer !== undefined && footer !== null && footer !== false;
  return (
    <div
      role={hasTitle ? "group" : undefined}
      aria-labelledby={hasTitle ? headerId : undefined}
      {...rest}
      className={classes("koe-ui-form-group", className)}
    >
      {hasTitle ? <FormHeader id={headerId} title={title} icon={icon} /> : null}
      <div className="koe-ui-form-group-rows">{children}</div>
      {hasFooter ? <FormFooter>{footer}</FormFooter> : null}
    </div>
  );
}

export interface FormHeaderProps extends Omit<ComponentPropsWithRef<"div">, "title" | "children"> {
  title: ReactNode;
  /** The symbol before the title. */
  icon?: IconName | undefined;
}

/**
 * The header of a grouped form's section, a `Label(title, systemImage:)`: the symbol and the title in 13 px semibold,
 * aligned with the rows' text. `FormGroup` and `FormSection` draw it; it can also stand on its own.
 */
export function FormHeader({ title, icon, className, ...rest }: FormHeaderProps) {
  return (
    <div {...rest} className={classes("koe-ui-form-group-header", className)}>
      {icon ? <Icon name={icon} size={FORM_GROUP_ICON_SIZE} className="koe-ui-form-group-icon" /> : null}
      <span className="koe-ui-form-group-title">{title}</span>
    </div>
  );
}

export interface FormSectionProps extends Omit<ComponentPropsWithRef<"section">, "title" | "children"> {
  /** The header's title; it names the section for assistive technology. */
  title: ReactNode;
  /** The symbol before the title. */
  icon?: IconName | undefined;
  /**
   * Draws no header: the content brings its own (titled `FormGroup`s). A text `title` still names the section
   * (`aria-label`).
   */
  headerHidden?: boolean | undefined;
  /** The section's content: untitled `FormGroup`s, `FormFooter`s, or a view of its own made of them. */
  children?: ReactNode;
}

/**
 * A section of a grouped form whose rows come from elsewhere (a Settings section contributed by a feature): the
 * header of {@link FormHeader} over the content, which stacks its groups 12 px apart. The root is a `<section>`
 * named by the header. `className`, the other attributes and `ref` go on the root.
 */
export function FormSection({ title, icon, headerHidden = false, className, children, ...rest }: FormSectionProps) {
  const headerId = useId();
  const label = headerHidden && typeof title === "string" ? title : undefined;
  return (
    <section aria-labelledby={headerHidden ? undefined : headerId} aria-label={label} {...rest} className={classes("koe-ui-form-section", className)}>
      {headerHidden ? null : <FormHeader id={headerId} title={title} icon={icon} />}
      <div className="koe-ui-form-section-content">{children}</div>
    </section>
  );
}

export interface FormDisclosureProps extends Omit<FormSectionProps, "headerHidden"> {
  /** Open on the first paint (closed by default). */
  defaultOpen?: boolean;
}

/**
 * A {@link FormSection} folded under its header, which opens and closes it: for what most people never need (an
 * engine's «Información técnica»). The header is a button with a chevron after the title; the content stays in the
 * page, hidden, while closed.
 */
export function FormDisclosure({ title, icon, defaultOpen = false, className, children, ...rest }: FormDisclosureProps) {
  const [open, setOpen] = useState(defaultOpen);
  const contentId = useId();
  const headerId = useId();
  return (
    <section aria-labelledby={headerId} {...rest} className={classes("koe-ui-form-section koe-ui-form-disclosure", className)} data-open={open || undefined}>
      <button type="button" id={headerId} className="koe-ui-form-group-header koe-ui-form-disclosure-header" aria-expanded={open} aria-controls={contentId} onClick={() => setOpen(!open)}>
        {icon ? <Icon name={icon} size={FORM_GROUP_ICON_SIZE} className="koe-ui-form-group-icon" /> : null}
        <span className="koe-ui-form-group-title">{title}</span>
        <Icon name={open ? "chevron.down" : "chevron.right"} size={FORM_DISCLOSURE_CHEVRON_SIZE} className="koe-ui-form-disclosure-chevron" />
      </button>
      <div id={contentId} className="koe-ui-form-section-content" hidden={!open}>
        {children}
      </div>
    </section>
  );
}

/** The chevron after a disclosure's title: a little under the title's size. */
const FORM_DISCLOSURE_CHEVRON_SIZE = 10;

export interface FormFooterProps extends ComponentPropsWithRef<"div"> {
  children?: ReactNode;
}

/** A note under a form group: 11 px secondary text. It can also stand on its own. */
export function FormFooter({ className, children, ...rest }: FormFooterProps) {
  return (
    <div {...rest} className={classes("koe-ui-form-footer", className)}>
      {children}
    </div>
  );
}

export interface FormRowProps extends Omit<ComponentPropsWithRef<"div">, "children"> {
  /** What the control sets. It wraps on as many lines as it needs and becomes the control's accessible name. */
  label: ReactNode;
  /** A secondary line under the label, which also describes the control (`aria-describedby`). */
  detail?: ReactNode;
  /**
   * The id of the control the label is for, when the control is not the row's only child or sits deeper inside
   * it; the caller sets the same id on the control. Without it, the row's only child element gets one.
   */
  controlId?: string | undefined;
  /** One control (`TextField`, `Select`, `Switch`…), shown at its natural width at the trailing edge. */
  children?: ReactNode;
  /**
   * A fact instead of a control (`LabeledContent(label, value:)`): drawn at the trailing edge in secondary text,
   * wrapping anywhere. The row then has no control, and its label labels nothing.
   */
  value?: ReactNode;
  /** A symbol before the label, as a row of the Mac's grouped lists that open a page. */
  icon?: IconName | undefined;
  /**
   * The row opens a page (`NavigationLink` in a grouped form): the whole row is a button, with a chevron at its
   * trailing edge after the value or control. Its accessible name is the label's text.
   */
  onNavigate?: (() => void) | undefined;
}

/** Joins two space-separated id lists, leaving out the missing ones. */
function joinIds(first: string | undefined, second: string | undefined): string | undefined {
  return [first, second].filter((id) => id !== undefined && id !== "").join(" ") || undefined;
}

/**
 * A row of a grouped form: the label on the left, wrapping, with an optional detail line under it, and the control
 * on the right at its natural width, centred on the row (apple/Shared/Views/SharedGeneralSettingsView.swift).
 *
 * The label is a `<label htmlFor>`. When the row holds a single element without `controlId`, the row gives that
 * element its id (a generated one if it has none) and adds the detail to its `aria-describedby`: a click on the
 * label focuses the control, and the label is its accessible name. The shared controls pass `id` and `aria-*` to
 * their native element. For anything else, pass `controlId` and set it on the control. A row with a `value` shows a
 * fact (label and value) instead of a control.
 *
 * `className`, the other attributes and `ref` go on the root.
 */
export function FormRow({ label, detail, controlId, value, icon, onNavigate, className, children, ...rest }: FormRowProps) {
  const ownId = useId();
  const detailId = useId();
  const hasDetail = detail !== undefined && detail !== null && detail !== false;
  const isFact = value !== undefined && value !== null && value !== false;
  let control: ReactNode = isFact ? <span className="koe-ui-form-row-value">{value}</span> : children;
  let target = isFact || onNavigate !== undefined ? undefined : controlId;
  const only = !isFact && onNavigate === undefined && Children.count(children) === 1 && isValidElement(children) && children.type !== Fragment ? children : undefined;
  if (target === undefined && only !== undefined) {
    const element = only as ReactElement<{ id?: string | undefined; "aria-describedby"?: string | undefined }>;
    target = element.props.id ?? ownId;
    control = cloneElement(element, {
      id: target,
      "aria-describedby": hasDetail ? joinIds(element.props["aria-describedby"], detailId) : element.props["aria-describedby"],
    });
  }
  const navigation =
    onNavigate === undefined
      ? {}
      : {
          role: "button",
          tabIndex: 0,
          "data-navigates": "",
          onClick: () => onNavigate(),
          onKeyDown: (event: KeyboardEvent<HTMLDivElement>) => {
            if (event.target !== event.currentTarget || (event.key !== "Enter" && event.key !== " ")) return;
            event.preventDefault();
            onNavigate();
          },
        };
  return (
    <div {...rest} {...navigation} className={classes("koe-ui-form-row", className)}>
      {icon ? <Icon name={icon} size={FORM_ROW_ICON_SIZE} className="koe-ui-form-row-icon" /> : null}
      <div className="koe-ui-form-row-text">
        {target !== undefined ? (
          <label className="koe-ui-form-row-label" htmlFor={target}>
            {label}
          </label>
        ) : (
          <span className="koe-ui-form-row-label">{label}</span>
        )}
        {hasDetail ? (
          <div className="koe-ui-form-row-detail" id={detailId}>
            {detail}
          </div>
        ) : null}
      </div>
      {control === undefined || control === null || control === false ? null : <div className="koe-ui-form-row-control">{control}</div>}
      {onNavigate === undefined ? null : <Icon name="chevron.right" size={FORM_ROW_ICON_SIZE} className="koe-ui-form-row-chevron" />}
    </div>
  );
}

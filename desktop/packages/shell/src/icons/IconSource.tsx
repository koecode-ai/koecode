import { Icon, type IconWeight } from "./Icon";
import type { IconName } from "./symbols";

/**
 * A picture shown where a symbol would be, by its URL (an asset Vite bundles). With {@link dark}, the picture of each
 * appearance: `image` in the light one, `dark` in the dark one, as the app's theme shows (`:root[data-theme]`, else
 * the system's), and it changes live.
 */
export interface ImageIcon {
  readonly image: string;
  readonly dark?: string;
}

/** An icon: a symbol by its SF Symbol name, or a picture ({@link ImageIcon}). */
export type IconSource = IconName | ImageIcon;

/** What `data-icon` says of `source`: the symbol's name, or `image` for a picture. */
export function iconKey(source: IconSource): string {
  return typeof source === "string" ? source : "image";
}

export interface SourceIconProps {
  source: IconSource;
  /** Width and height in px; 16 unless said. */
  size?: number;
  weight?: IconWeight;
  className?: string;
}

/**
 * `source` drawn in a `size` box: a symbol as {@link Icon} draws it (in `currentColor`), or the picture in its own
 * colours. A picture with a dark variant is both pictures, and the style sheet shows the one of the theme the page
 * shows: an `<img>` does not see the document's theme, so the choice cannot be in the SVG itself. Decorative, as
 * {@link Icon}: whoever uses it gives the text.
 */
export function SourceIcon({ source, size = 16, weight, className }: SourceIconProps) {
  if (typeof source === "string") return <Icon name={source} size={size} {...(weight === undefined ? {} : { weight })} {...(className === undefined ? {} : { className })} />;
  if (source.dark === undefined) {
    return (
      <img
        className={className ? `koe-icon koe-icon-image ${className}` : "koe-icon koe-icon-image"}
        src={source.image}
        width={size}
        height={size}
        alt=""
        aria-hidden="true"
        draggable={false}
        data-icon="image"
      />
    );
  }
  return (
    <span
      className={className ? `koe-icon koe-icon-themed ${className}` : "koe-icon koe-icon-themed"}
      style={{ width: size, height: size }}
      aria-hidden="true"
      data-icon="image"
    >
      <img className="koe-icon-image koe-icon-light" src={source.image} width={size} height={size} alt="" draggable={false} />
      <img className="koe-icon-image koe-icon-dark" src={source.dark} width={size} height={size} alt="" draggable={false} />
    </span>
  );
}

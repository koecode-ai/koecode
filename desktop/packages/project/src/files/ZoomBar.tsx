/*
 * The bar under the image and the PDF viewers: the Mac's `infoBar` (FileExplorerView.swift). Caption texts
 * on the left (what the viewer says of its file), then the zoom as shared buttons (reduce, enlarge, «Ajustar»,
 * «100%»), the selected mode in the accent, and the extension in a pill. One bar for both viewers, so they have the
 * same controls and texts.
 */
import { Button, IconButton, Pill, ToolbarSeparator } from "@koe/shell";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { fileName } from "./FilesModel";

export const MIN_ZOOM = 0.1;
export const MAX_ZOOM = 16;
export const ZOOM_STEP = 1.25;

/** How a viewer is zoomed: fitted to the panel, or at `zoom` of its real size. */
export interface Zoom {
  readonly fit: boolean;
  readonly zoom: number;
}

export const FITTED: Zoom = { fit: true, zoom: 1 };

/** The zoom one step in or out from `zoom` (the fitted zoom when fitted), within 10 % and 1600 %. */
export function zoomed(zoom: number, direction: "in" | "out"): Zoom {
  return { fit: false, zoom: direction === "in" ? Math.min(MAX_ZOOM, zoom * ZOOM_STEP) : Math.max(MIN_ZOOM, zoom / ZOOM_STEP) };
}

/** The extension of `path`'s name, in lower case; empty when it has none. */
export function extensionOf(path: string): string {
  const name = fileName(path);
  const dot = name.lastIndexOf(".");
  return dot <= 0 ? "" : name.slice(dot + 1).toLowerCase();
}

export function ZoomBar({
  className,
  zoom,
  onZoom,
  fitted,
  extension,
  children,
}: {
  className: string;
  zoom: Zoom;
  onZoom(zoom: Zoom): void;
  /** The zoom «Ajustar» gives now, where reduce and enlarge start from while fitted. */
  fitted: number;
  extension: string;
  /** The caption texts on the left. */
  children: ReactNode;
}) {
  const t = useText();
  const from = zoom.fit ? fitted : zoom.zoom;
  const actual = !zoom.fit && zoom.zoom === 1;
  return (
    <div className={className}>
      {children}
      <span className="koe-files-spacer" />
      <span className="koe-files-zoom">
        <IconButton icon="minus.magnifyingglass" label={t("files_zoom_out")} size="sm" data-action="zoom-out" onClick={() => onZoom(zoomed(from, "out"))} />
        <IconButton icon="plus.magnifyingglass" label={t("files_zoom_in")} size="sm" data-action="zoom-in" onClick={() => onZoom(zoomed(from, "in"))} />
        <ToolbarSeparator />
        <Button
          variant={zoom.fit ? "link" : "plain"}
          size="sm"
          className="koe-files-zoom-mode"
          data-action="zoom-fit"
          data-active={zoom.fit}
          title={t("files_zoom_fit_help")}
          onClick={() => onZoom(FITTED)}
        >
          {t("files_zoom_fit")}
        </Button>
        <Button
          variant={actual ? "link" : "plain"}
          size="sm"
          className="koe-files-zoom-mode"
          data-action="zoom-actual"
          data-active={actual}
          title={t("files_zoom_actual_size")}
          onClick={() => onZoom({ fit: false, zoom: 1 })}
        >
          {"100%"}
        </Button>
      </span>
      {extension === "" ? null : <Pill className="koe-files-image-extension">{extension.toUpperCase()}</Pill>}
    </div>
  );
}

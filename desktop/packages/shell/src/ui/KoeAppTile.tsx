/*
 * The app icon with Koe over it, as the Mac's welcome shows it (`KoeAppTileView`, apple/Shared/Views/KoePixelView.swift):
 * the icon of the asset catalog (apple/Shared/Assets.xcassets/koecode-icon.imageset, bundled by Vite, never copied into
 * desktop/) in a 96 px tile with continuous corners, and the fox with its paws, 4 px per art pixel, its paws two art
 * pixels inside the tile's top edge. Decorative: the page's title says what it is.
 */
import type { ReactNode } from "react";
import icon from "../../../../../apple/Shared/Assets.xcassets/koecode-icon.imageset/koecode-icon.png";
import { KoeFox, koeFoxRows, useKoeFoxCellSize } from "./KoeFox";
import "./KoeAppTile.css";

/** The tile's side (the Mac's `tile`). */
export const KOE_APP_TILE_SIZE = 96;
/** Pixels per art pixel of the fox (the Mac's `scale`). */
const FOX_SCALE = 4;

export function KoeAppTile({ className }: { className?: string }): ReactNode {
  // The paws sit two art pixels inside the icon's top edge, art pixels as the fox draws them on this screen.
  const iconTop = (koeFoxRows(true) - 2) * useKoeFoxCellSize(FOX_SCALE);
  return (
    <div className={className === undefined ? "koe-app-tile" : `koe-app-tile ${className}`} aria-hidden="true" data-testid="koe-app-tile">
      <img className="koe-app-tile-icon" src={icon} alt="" width={KOE_APP_TILE_SIZE} height={KOE_APP_TILE_SIZE} style={{ marginTop: iconTop }} draggable={false} />
      <KoeFox paws scale={FOX_SCALE} className="koe-app-tile-fox" />
    </div>
  );
}

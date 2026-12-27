import { DevicesArt } from "@koe/engines";
import { type GallerySection, sample } from "./gallery";
import "./devicesArt.css";

const WIDTHS: readonly number[] = [150, 225, 300, 400];

const sheet: GallerySection = {
  id: "devices-art",
  title: "«Vincula tu móvil»: the devices",
  wide: true,
  render: () => (
    <>
      <p className="koe-devices-gallery-screen">Screen at {window.devicePixelRatio}×</p>
      <div className="koe-devices-gallery">
        {WIDTHS.map((width) => (
          <div key={width} className="koe-devices-gallery-cell" {...sample("devices-art", String(width))}>
            <DevicesArt width={width} />
            <span className="koe-gallery-label">
              {width} px{width === 300 ? " (welcome)" : ""}
            </span>
          </div>
        ))}
      </div>
    </>
  ),
};

export const DEVICES_ART_SECTIONS: readonly GallerySection[] = [sheet];

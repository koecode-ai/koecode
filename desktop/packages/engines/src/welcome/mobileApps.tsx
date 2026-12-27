/*
 * «Vincula tu móvil»'s common source, read where it is (../assets/mobile-apps, its README), never copied: where to get
 * the mobile app (stores.json and the stores' official badges, bundled by Vite as they are) and the illustration of
 * a phone, a tablet and a watch (devices-light.svg and devices-dark.svg), the Mac's too. The badges are third-party marks, not under the GPL
 * (desktop/TRADEMARKS.md).
 */
import type { Language } from "@koe/texts";
import type { ReactNode } from "react";
import source from "../../../../../assets/mobile-apps/stores.json";

const SOURCE = "../../../../../assets/mobile-apps/";
const badgeFiles: Readonly<Record<string, string>> = import.meta.glob<string>("../../../../../assets/mobile-apps/badges/*.svg", { query: "?url", import: "default", eager: true });

/** A store's official badge in one language: its SVG's URL, what it says and its viewBox's size. */
export interface StoreBadge {
  readonly url: string;
  readonly text: string;
  readonly width: number;
  readonly height: number;
}

/** A store of the mobile app: its listing and its badge in each language of the app. */
export interface MobileStore {
  readonly id: string;
  readonly listing: Readonly<Record<Language, string>>;
  readonly badge: Readonly<Record<Language, StoreBadge>>;
}

/** The stores, in the source's order: the App Store's badge first, as Apple asks. */
export const MOBILE_STORES: readonly MobileStore[] = source.stores.map((store) => {
  const badge = (language: Language): StoreBadge => {
    const { file, text, width, height } = store.badge[language];
    const url = badgeFiles[SOURCE + file];
    if (url === undefined) throw new Error(`assets/mobile-apps has no ${file}`);
    return { url, text, width, height };
  };
  return { id: store.id, listing: store.listing, badge: { en: badge("en"), es: badge("es") } };
});

/** The badges' height in px: the least both stores allow, and the same for both. */
export const STORE_BADGE_HEIGHT = 40;

/** The badges of the stores, in a row, each a link to its listing in `language`, given to `open`. */
export function StoreBadges({ language, open }: { language: Language; open: ((url: string) => void) | undefined }): ReactNode {
  return (
    <div className="koe-link-phone-stores">
      {MOBILE_STORES.map((store) => {
        const badge = store.badge[language];
        const listing = store.listing[language];
        return (
          <a
            key={store.id}
            className="koe-link-phone-store"
            href={listing}
            data-store={store.id}
            onClick={(event) => {
              // Never in the window: in the system's browser.
              event.preventDefault();
              open?.(listing);
            }}
          >
            <img src={badge.url} alt={badge.text} height={STORE_BADGE_HEIGHT} width={(STORE_BADGE_HEIGHT * badge.width) / badge.height} draggable={false} />
          </a>
        );
      })}
    </div>
  );
}

const vectors = import.meta.glob<string>("../../../../../assets/mobile-apps/devices-*.svg", { query: "?url", import: "default", eager: true });

export function DevicesArt({ width = 300 }: { width?: number }): ReactNode {
  return (
    <span className="koe-devices-art koe-icon-themed" aria-hidden="true">
      <img className="koe-icon-light" src={vectors[SOURCE + "devices-light.svg"]} width={width} alt="" />
      <img className="koe-icon-dark" src={vectors[SOURCE + "devices-dark.svg"]} width={width} alt="" />
    </span>
  );
}

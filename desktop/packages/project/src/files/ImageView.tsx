/*
 * An image of the Files tab: the Mac's `ImagePreviewView`. «Ajustar» fits the panel without enlarging past
 * its real size; reduce and enlarge step by 1.25 between 10 % and 1600 %, and «100%» is its real size. The bar
 * under it has «W × H px», the size and the extension; an image the window cannot paint says so with the Mac's text.
 * The bar is the Mac's `infoBar` (FileExplorerView.swift): caption texts, the zoom as shared buttons, the
 * selected mode in the accent, and the extension in a pill.
 */
import { EmptyState } from "@koe/shell";
import { useTexts } from "@koe/texts";
import { useEffect, useMemo, useRef, useState } from "react";
import { formatBytes } from "./filesCalls";
import { fileName } from "./FilesModel";
import { FITTED, type Zoom, ZoomBar, extensionOf } from "./ZoomBar";

export { MAX_ZOOM, MIN_ZOOM, ZOOM_STEP } from "./ZoomBar";

const MIME: Readonly<Record<string, string>> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  bmp: "image/bmp",
  tif: "image/tiff",
  tiff: "image/tiff",
  webp: "image/webp",
  ico: "image/x-icon",
  svg: "image/svg+xml",
  heic: "image/heic",
  heif: "image/heif",
};

/** A URL the `<img>` can load `data` from: a blob URL, or a data URL where there are none (a test's window). */
function imageUrl(data: Uint8Array, mime: string): { url: string; release(): void } {
  if (typeof URL.createObjectURL === "function") {
    const url = URL.createObjectURL(new Blob([data as BlobPart], { type: mime }));
    return { url, release: () => URL.revokeObjectURL(url) };
  }
  let binary = "";
  for (let i = 0; i < data.length; i += 0x8000) binary += String.fromCharCode(...data.subarray(i, i + 0x8000));
  return { url: `data:${mime};base64,${btoa(binary)}`, release: () => {} };
}

/**
 * Where the image comes from: the bytes `files.read` gave (up to 10 MB), or the address of a preview's file
 * (`koe-preview`: a copy of a remote engine's file, or the own engine's original), which the window loads from disk.
 */
export type ImageSource = { readonly data: Uint8Array } | { readonly url: string };

export function chatImageScale(image: { width: number; height: number }, space: { width: number; height: number }) {
  return Math.min(space.width / image.width, space.height / image.height);
}

/**
 * An image with its zoom and its bar. `onBroken`, for a preview's file: the window could not paint it, and the tab
 * says so with «Abrir con la app por defecto»; without it, the Mac's «image unavailable» text.
 */
export function ImageView({ path, source, bytes, onBroken, chat = false }: { chat?: boolean; path: string; source: ImageSource; bytes: number; onBroken?: (() => void) | undefined }) {
  const { t, language } = useTexts();
  const extension = extensionOf(path);
  const data = "data" in source ? source.data : undefined;
  const url = "url" in source ? source.url : undefined;
  const loaded = useMemo(() => (data === undefined ? { url: url ?? "", release: () => {} } : imageUrl(data, MIME[extension] ?? "application/octet-stream")), [data, url, extension]);
  useEffect(() => () => loaded.release(), [loaded]);
  const [zoom, setZoom] = useState<Zoom>(FITTED);
  const [size, setSize] = useState<{ width: number; height: number } | undefined>(undefined);
  const [broken, setBroken] = useState(false);
  const fit = zoom.fit;
  const canvas = useRef<HTMLDivElement>(null);
  const [fitted, setFitted] = useState(1);
  useEffect(() => {
    if (!chat || !size || !canvas.current) return;
    const observer = new ResizeObserver(([entry]) => {
      if (entry) setFitted(chatImageScale(size, entry.contentRect));
    });
    observer.observe(canvas.current);
    return () => observer.disconnect();
  }, [chat, size]);

  const style =
    size === undefined
      ? undefined
      : fit && chat ? { width: size.width * fitted, height: size.height * fitted }
      : fit
        ? { maxWidth: `min(100%, ${size.width}px)`, maxHeight: `min(100%, ${size.height}px)` }
        : { width: `${size.width * zoom.zoom}px`, height: `${size.height * zoom.zoom}px`, maxWidth: "none", maxHeight: "none" };

  return (
    <div className="koe-files-image" data-fit={fit} data-zoom={fit ? undefined : zoom.zoom}>
      <div ref={canvas} className={fit ? "koe-files-image-canvas" : "koe-files-image-canvas koe-files-image-scroll"}>
        {broken ? (
          <EmptyState className="koe-files-placeholder" data-note="image-unavailable" symbol="photo" headline={null} footer={t("files_image_unavailable")} />
        ) : (
          <img
            src={loaded.url}
            alt={fileName(path)}
            style={style}
            onLoad={(event) => setSize({ width: event.currentTarget.naturalWidth, height: event.currentTarget.naturalHeight })}
            onError={() => {
              if (onBroken === undefined) setBroken(true);
              else onBroken();
            }}
          />
        )}
      </div>
      <ZoomBar className="koe-files-image-bar" zoom={zoom} onZoom={setZoom} fitted={fitted} extension={extension}>
        {size !== undefined && !broken ? <span data-info="dimensions">{`${size.width} × ${size.height} px`}</span> : null}
        <span data-info="bytes">{formatBytes(bytes, language)}</span>
      </ZoomBar>
    </div>
  );
}

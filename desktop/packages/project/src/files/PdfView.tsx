/*
 * A PDF in the Files tab: its pages one under another, fitted to the panel's width, with vertical scroll.
 * Only the pages in view or near it are painted (never all at once): a page far away keeps its place and loses its
 * painting. Reduce, enlarge, «Ajustar» and «100%» are the image viewer's bar ({@link ZoomBar}). A document pdf.js
 * cannot read goes to `onBroken`.
 */
import { useTexts } from "@koe/texts";
import { useEffect, useRef, useState } from "react";
import { formatBytes } from "./filesCalls";
import { type PdfDocument, PdfDocuments, type PdfPage, type PdfRangeReader } from "./pdfDocuments";
import { FITTED, type Zoom, ZoomBar, extensionOf } from "./ZoomBar";

/** The space around and between the pages, in CSS pixels (`--koe-space-12` of files.css). */
const PAGE_GAP = 24;
/** How far beyond the view a page is still painted: one view up and one down. */
const NEAR = "100% 0px";

function PdfPageView({ document, n, scale, size, near, onSize }: { document: PdfDocument; n: number; scale: number; size: { width: number; height: number }; near: boolean; onSize(n: number, page: PdfPage): void }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    const element = canvas.current;
    if (!near || element === null) return;
    let stop: (() => void) | undefined;
    let gone = false;
    void document.page(n).then(
      (page) => {
        if (gone) return;
        onSize(n, page);
        const painting = page.render(element, scale, window.devicePixelRatio || 1);
        stop = () => painting.cancel();
        painting.done.catch(() => undefined);
      },
      () => undefined,
    );
    return () => {
      gone = true;
      stop?.();
      // A page out of view keeps its place, not its painting.
      element.width = 0;
      element.height = 0;
    };
  }, [document, n, scale, near, onSize]);
  return (
    <div className="koe-files-pdf-page" data-page={n} data-painted={near} style={{ width: `${size.width * scale}px`, height: `${size.height * scale}px` }}>
      <canvas ref={canvas} />
    </div>
  );
}

export function PdfView({ path, size, read, onBroken }: { path: string; size: number; read: PdfRangeReader; onBroken(): void }) {
  const { language } = useTexts();
  const [document, setDocument] = useState<PdfDocument | undefined>(undefined);
  const [sizes, setSizes] = useState<ReadonlyMap<number, { width: number; height: number }>>(new Map());
  const [near, setNear] = useState<ReadonlySet<number>>(new Set([1]));
  const [zoom, setZoom] = useState<Zoom>(FITTED);
  const [width, setWidth] = useState(0);
  const scroller = useRef<HTMLDivElement>(null);
  const broken = useRef(onBroken);
  broken.current = onBroken;

  useEffect(() => {
    let open: PdfDocument | undefined;
    let gone = false;
    PdfDocuments.open(size, read).then(
      async (pdf) => {
        open = pdf;
        if (gone) return pdf.close();
        if (pdf.pages === 0) return broken.current();
        const first = await pdf.page(1);
        if (gone) return;
        setSizes(new Map([[1, { width: first.width, height: first.height }]]));
        setDocument(pdf);
      },
      () => {
        if (!gone) broken.current();
      },
    );
    return () => {
      gone = true;
      open?.close();
    };
  }, [size, read]);

  // The panel's width, for «Ajustar».
  useEffect(() => {
    const element = scroller.current;
    if (element === null) return;
    setWidth(element.clientWidth);
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => setWidth(element.clientWidth));
    observer.observe(element);
    return () => observer.disconnect();
  }, [document]);

  // The pages in view or near it.
  useEffect(() => {
    const element = scroller.current;
    if (element === null || document === undefined || typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(
      (entries) =>
        setNear((before) => {
          const now = new Set(before);
          for (const entry of entries) {
            const n = Number((entry.target as HTMLElement).dataset["page"]);
            if (entry.isIntersecting) now.add(n);
            else now.delete(n);
          }
          return now;
        }),
      { root: element, rootMargin: NEAR },
    );
    for (const page of element.querySelectorAll(".koe-files-pdf-page")) observer.observe(page);
    return () => observer.disconnect();
  }, [document]);

  const onSize = useRef((n: number, page: PdfPage) =>
    setSizes((before) => {
      const known = before.get(n);
      if (known !== undefined && known.width === page.width && known.height === page.height) return before;
      return new Map(before).set(n, { width: page.width, height: page.height });
    }),
  ).current;

  const first = sizes.get(1);
  const fitted = first === undefined || width <= 2 * PAGE_GAP ? 1 : (width - 2 * PAGE_GAP) / first.width;
  const scale = zoom.fit ? fitted : zoom.zoom;

  return (
    <div className="koe-files-image koe-files-pdf" data-fit={zoom.fit} data-zoom={zoom.fit ? undefined : zoom.zoom}>
      <div ref={scroller} className="koe-files-pdf-pages" aria-busy={document === undefined}>
        {document === undefined || first === undefined
          ? null
          : Array.from({ length: document.pages }, (_, i) => i + 1).map((n) => (
              <PdfPageView key={n} document={document} n={n} scale={scale} size={sizes.get(n) ?? first} near={near.has(n)} onSize={onSize} />
            ))}
      </div>
      <ZoomBar className="koe-files-image-bar" zoom={zoom} onZoom={setZoom} fitted={fitted} extension={extensionOf(path)}>
        <span data-info="bytes">{formatBytes(size, language)}</span>
      </ZoomBar>
    </div>
  );
}

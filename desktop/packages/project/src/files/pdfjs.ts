/*
 * pdf.js (pdfjs-dist, Apache-2.0, in the package's third-party.json): the one PDF viewer of Linux and Windows,
 * since WebKitGTK shows no PDF. Its worker is a file of the build (Vite's `?url`), and the document's bytes come by
 * ranges through a `PDFDataRangeTransport`: pdf.js asks for what it needs, never the whole file at once.
 * No scripts of the document (no XFA), no fetching of anything else.
 */
import { GlobalWorkerOptions, PDFDataRangeTransport, getDocument } from "pdfjs-dist";
import workerUrl from "pdfjs-dist/build/pdf.worker.min.mjs?url";
import type { PdfDocument, PdfRangeReader } from "./pdfDocuments";

GlobalWorkerOptions.workerSrc = workerUrl;

/** The most the core gives in one `preview_read` (a multiple of pdf.js's 64 KiB chunks, so the pieces stay aligned). */
const READ_BYTES = 2 * 1024 * 1024;

class CoreRanges extends PDFDataRangeTransport {
  private closed = false;
  private readonly read: PdfRangeReader;

  constructor(size: number, read: PdfRangeReader) {
    super(size, null);
    this.read = read;
  }

  override requestDataRange(begin: number, end: number): void {
    void (async () => {
      for (let at = begin; at < end && !this.closed; at += READ_BYTES) {
        const data = await this.read(at, Math.min(READ_BYTES, end - at));
        if (this.closed) return;
        this.onDataRange(at, new Uint8Array(data));
      }
    })().catch(() => this.abort());
  }

  override abort(): void {
    this.closed = true;
  }
}

export async function openPdf(size: number, read: PdfRangeReader): Promise<PdfDocument> {
  const ranges = new CoreRanges(size, read);
  const task = getDocument({ range: ranges, disableAutoFetch: true, disableStream: true, enableXfa: false, stopAtErrors: false });
  const document = await task.promise;
  return {
    pages: document.numPages,
    page: async (n) => {
      const page = await document.getPage(n);
      const base = page.getViewport({ scale: 1 });
      return {
        width: base.width,
        height: base.height,
        render: (canvas, scale, pixelRatio) => {
          const viewport = page.getViewport({ scale: scale * pixelRatio });
          canvas.width = Math.floor(viewport.width);
          canvas.height = Math.floor(viewport.height);
          const rendering = page.render({ canvas, viewport });
          return { done: rendering.promise, cancel: () => rendering.cancel() };
        },
      };
    },
    close: () => {
      ranges.abort();
      void task.destroy();
    },
  };
}

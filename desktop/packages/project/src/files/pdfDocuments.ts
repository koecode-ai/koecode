/*
 * The PDF viewer's reader: a document from a preview's file, read by ranges through the core (`preview_read`, at most
 * 2 MiB at a time), so the window never holds the whole file. pdf.js is loaded only when a PDF is opened,
 * from ./pdfjs. The tests put their own `open` in place (as with `FilesSystem`), since jsdom has no canvas.
 */

/** A page of an open PDF. */
export interface PdfPage {
  /** Its size at 100 %, in CSS pixels. */
  readonly width: number;
  readonly height: number;
  /** Paints it in `canvas` at `scale` (1 is 100 %) for a screen of `pixelRatio`; `cancel` stops a painting. */
  render(canvas: HTMLCanvasElement, scale: number, pixelRatio: number): { readonly done: Promise<void>; cancel(): void };
}

/** An open PDF. */
export interface PdfDocument {
  readonly pages: number;
  page(n: number): Promise<PdfPage>;
  /** Frees it (and pdf.js's worker's copy of what it read). */
  close(): void;
}

/** Reads `length` bytes of the file from `offset`. */
export type PdfRangeReader = (offset: number, length: number) => Promise<ArrayBuffer>;

export const PdfDocuments = {
  /** Opens the PDF of `size` bytes that `read` reads; fails when it is not a PDF pdf.js can read. */
  open: async (size: number, read: PdfRangeReader): Promise<PdfDocument> => (await import("./pdfjs")).openPdf(size, read),
};

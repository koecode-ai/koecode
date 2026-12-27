/*
 * The previews of the Files tab in the harness, with no Tauri core: the core's folder of copies over memory (the
 * window loads each complete copy from a blob URL instead of `koe-preview`), and the made-up files the remote engine
 * «build-box» serves to show them: a two-page PDF report, a large video and a Word document.
 */
import { PreviewFolder, type PreviewFile, type PreviewFolderApi } from "@koe/project";

/** A copy in memory: its chunks as they came, then joined once complete. */
interface Copy {
  readonly name: string;
  readonly mime: string;
  readonly chunks: Uint8Array[];
  length: number;
  bytes?: Uint8Array<ArrayBuffer>;
  url?: string;
}

/** The folder of copies of the harness; `holdFrom` stops a download there, so its bar stays on the screen. */
export class HarnessPreviews {
  /** When set, the chunk written at this offset or past it never finishes (the bar of a download half way). */
  holdFrom: number | undefined;
  private readonly copies = new Map<string, Copy>();
  private next = 0;

  /** The folder's functions, as the core's bridge has them. */
  readonly api: PreviewFolderApi = {
    create: (name: string, mime: string): Promise<PreviewFile> => {
      this.next += 1;
      const id = `preview-${this.next}`;
      this.copies.set(id, { name, mime, chunks: [], length: 0 });
      return Promise.resolve({ id, path: `/home/sam/.cache/ai.koecode.desktop/previews/${id}/${name}` });
    },
    append: (id: string, offset: number, data: Uint8Array): Promise<number> => {
      const copy = this.copy(id);
      if (offset !== copy.length) return Promise.reject({ kind: "out_of_place", message: `${offset}` });
      if (this.holdFrom !== undefined && offset >= this.holdFrom) return new Promise<number>(() => {});
      copy.chunks.push(data.slice());
      copy.length += data.length;
      return Promise.resolve(copy.length);
    },
    finish: (id: string): Promise<PreviewFile> => {
      const copy = this.copy(id);
      const bytes = new Uint8Array(copy.length);
      let at = 0;
      for (const chunk of copy.chunks) {
        bytes.set(chunk, at);
        at += chunk.length;
      }
      copy.bytes = bytes;
      copy.chunks.length = 0;
      return Promise.resolve({ id, path: `/home/sam/.cache/ai.koecode.desktop/previews/${id}/${copy.name}` });
    },
    allow: (): Promise<string> => Promise.reject({ kind: "unknown", message: "the harness has no files of its own engine to show" }),
    read: (id: string, offset: number, length: number): Promise<ArrayBuffer> => {
      const bytes = this.copy(id).bytes;
      if (bytes === undefined) return Promise.reject({ kind: "unknown", message: id });
      return Promise.resolve(bytes.slice(offset, Math.min(bytes.length, offset + Math.min(length, 2 * 1024 * 1024))).buffer);
    },
    remove: (id: string): Promise<void> => {
      const url = this.copies.get(id)?.url;
      if (url !== undefined) URL.revokeObjectURL(url);
      this.copies.delete(id);
      return Promise.resolve();
    },
    url: (id: string): string => {
      const copy = this.copy(id);
      copy.url ??= URL.createObjectURL(new Blob([copy.bytes ?? new Uint8Array()], { type: copy.mime }));
      return copy.url;
    },
  };

  /** Puts this folder in place of the core's (the tab reaches it through `PreviewFolder`). */
  install(): this {
    Object.assign(PreviewFolder, this.api);
    return this;
  }

  private copy(id: string): Copy {
    const copy = this.copies.get(id);
    if (copy === undefined) throw { kind: "unknown", message: id };
    return copy;
  }
}

// --- The remote engine's files ----------------------------------------------------------------------------------

const latin1 = (text: string) => Uint8Array.from(text, (c) => c.charCodeAt(0) & 0xff);

/** A PDF of `pages` (each one's content stream), A4, Helvetica and Helvetica-Bold, with its cross-reference table. */
function pdf(pages: readonly string[]): Uint8Array {
  const objects: string[] = [];
  const kids = pages.map((_, i) => `${5 + i * 2} 0 R`).join(" ");
  objects.push("<< /Type /Catalog /Pages 2 0 R >>");
  objects.push(`<< /Type /Pages /Kids [${kids}] /Count ${pages.length} >>`);
  objects.push("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>");
  objects.push("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>");
  pages.forEach((content, i) => {
    objects.push(`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents ${6 + i * 2} 0 R >>`);
    objects.push(`<< /Length ${content.length} >>\nstream\n${content}\nendstream`);
  });
  // The second line's bytes above 127 mark the file as binary, as every PDF writer does.
  let out = "%PDF-1.4\n%\xe2\xe3\xcf\xd3\n";
  const offsets: number[] = [];
  objects.forEach((body, i) => {
    offsets.push(out.length);
    out += `${i + 1} 0 obj\n${body}\nendobj\n`;
  });
  const xref = out.length;
  out += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`;
  for (const offset of offsets) out += `${String(offset).padStart(10, "0")} 00000 n \n`;
  out += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
  return latin1(out);
}

const text = (font: "F1" | "F2", size: number, x: number, y: number, line: string) => `BT /${font} ${size} Tf ${x} ${y} Td (${line.replace(/[()\\]/g, (c) => `\\${c}`)}) Tj ET`;
const paragraph = (x: number, y: number, lines: readonly string[]) => lines.map((line, i) => text("F1", 11, x, y - i * 16, line)).join("\n");

/** The report the PDF screen shows: a title, a paragraph, a bar chart of sync times and a table, then a second page. */
export function sampleReport(): Uint8Array {
  const bars = [
    ["Mon", 182],
    ["Tue", 164],
    ["Wed", 121],
    ["Thu", 96],
    ["Fri", 74],
  ] as const;
  const chart = bars
    .map(([day, ms], i) => {
      const x = 92 + i * 86;
      return `0.23 0.48 0.96 rg ${x} 420 52 ${ms} re f\n0 g\n${text("F1", 10, x + 14, 402, day)}\n${text("F1", 10, x + 12, 426 + ms, `${ms} ms`)}`;
    })
    .join("\n");
  const first = [
    text("F2", 22, 72, 760, "Offline sync - weekly report"),
    text("F1", 11, 72, 738, "Orbit Notes - sync server, week 48"),
    "0.85 g 72 724 451 1 re f 0 g",
    paragraph(72, 700, [
      "The queue now flushes the oldest change first, so a later edit never lands before an",
      "earlier one. Median sync time fell from 182 ms on Monday to 74 ms on Friday, after the",
      "server started to batch the changes of each client.",
    ]),
    text("F2", 13, 72, 630, "Median sync time by day"),
    "0.9 g 72 400 451 210 re f 0 g",
    chart,
    text("F2", 13, 72, 360, "Clients"),
    ...[
      ["Client", "Changes", "Conflicts", "Median"],
      ["Web", "12,480", "3", "68 ms"],
      ["iPhone", "8,215", "1", "81 ms"],
      ["Android", "5,902", "2", "79 ms"],
    ].map((row, r) => row.map((cell, c) => text(r === 0 ? "F2" : "F1", 11, 72 + c * 120, 334 - r * 22, cell)).join("\n")),
    "0.85 g 72 326 451 0.8 re f 0 g",
  ].join("\n");
  const second = [
    text("F2", 13, 72, 770, "Next week"),
    paragraph(72, 746, ["- Retry a failed batch with backoff instead of at once.", "- Show the pending changes in the status bar.", "- Measure the sync on a slow connection."]),
  ].join("\n");
  return pdf([first, second]);
}

/** A Word document: only its first bytes matter (a zip, with bytes that are not UTF-8, so the engine says binary). */
export function sampleDocx(): Uint8Array {
  const bytes = new Uint8Array(48_213);
  bytes.set(latin1("PK\x03\x04\x14\x00\x06\x00\x08\x00\x00\x00!\x00\xdf\xa4\xd2\x6c[Content_Types].xml"));
  return bytes;
}

/** A video past `files.read`'s limit: only its size matters (the screen holds its download half way). */
export function sampleVideo(): Uint8Array {
  const bytes = new Uint8Array(38_400_000);
  bytes.set(latin1("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2avc1mp41"));
  return bytes;
}

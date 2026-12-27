/*
 * The one place that decides, by the file name's extension, what the Files tab does with a file that `files.read`
 * gives as `binary` or `too_large`: shown inside the app (a PDF, an image, a video, an audio) or
 * offered to the system's default app (everything else). Nothing here is about safety: the list only says
 * what the window knows how to show. The MIME type goes with the file to the core, which serves it to the window
 * under that type (`koe-preview`), so this table is the only one.
 */

/** How the window shows a file inside the app. */
export type PreviewShow = "pdf" | "image" | "video" | "audio";

/** What the tab does with a file it cannot read as text: show it inside, or offer «Abrir con la app por defecto». */
export type PreviewMode = "inside" | "open_with";

const INSIDE: Readonly<Record<string, readonly [PreviewShow, string]>> = {
  pdf: ["pdf", "application/pdf"],
  // ImageView's list (the engine's image extensions).
  png: ["image", "image/png"],
  jpg: ["image", "image/jpeg"],
  jpeg: ["image", "image/jpeg"],
  gif: ["image", "image/gif"],
  bmp: ["image", "image/bmp"],
  webp: ["image", "image/webp"],
  svg: ["image", "image/svg+xml"],
  ico: ["image", "image/x-icon"],
  tif: ["image", "image/tiff"],
  tiff: ["image", "image/tiff"],
  heic: ["image", "image/heic"],
  heif: ["image", "image/heif"],
  mp4: ["video", "video/mp4"],
  m4v: ["video", "video/x-m4v"],
  mov: ["video", "video/quicktime"],
  webm: ["video", "video/webm"],
  ogv: ["video", "video/ogg"],
  mp3: ["audio", "audio/mpeg"],
  m4a: ["audio", "audio/mp4"],
  aac: ["audio", "audio/aac"],
  wav: ["audio", "audio/wav"],
  ogg: ["audio", "audio/ogg"],
  oga: ["audio", "audio/ogg"],
  opus: ["audio", "audio/opus"],
  flac: ["audio", "audio/flac"],
};

/** The type of what is not shown inside: the default app picks by the name, not by this. */
const OTHER_MIME = "application/octet-stream";

function extensionOf(name: string): string {
  const dot = name.lastIndexOf(".");
  return dot <= 0 ? "" : name.slice(dot + 1).toLowerCase();
}

/** What the tab does with `name` (a file name, no folder), and the MIME type its copy is served with. */
export function previewOf(name: string): { readonly mode: PreviewMode; readonly show: PreviewShow | undefined; readonly mime: string } {
  const inside = INSIDE[extensionOf(name)];
  return inside === undefined ? { mode: "open_with", show: undefined, mime: OTHER_MIME } : { mode: "inside", show: inside[0], mime: inside[1] };
}

/** From this size on a download shows its progress bar and «Cancelar»; under it, the loading note. */
export const PREVIEW_PROGRESS_THRESHOLD = 1_000_000;

/** Whether a download of `total` bytes shows the bar with «x de y» and «Cancelar», as on the Mac. */
export function previewShowsProgress(total: number): boolean {
  return total >= PREVIEW_PROGRESS_THRESHOLD;
}

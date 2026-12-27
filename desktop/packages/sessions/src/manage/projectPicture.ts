/*
 * The picture «Nuevo proyecto» may give a project (`project.set_image`): which files it takes, checked before
 * anything is sent so a wrong one is said at once, and the preview the form shows of it.
 */

/** The pictures the engine reads: PNG, JPEG or GIF. */
export const PICTURE_TYPES: readonly string[] = ["image/png", "image/jpeg", "image/gif"];

/** The engine's largest side, in pixels (a larger picture is refused). */
export const MAX_PICTURE_SIDE = 8192;

/** A picture chosen for the project: its bytes, and a `data:` URL to show it. */
export interface ChosenPicture {
  readonly data: Uint8Array;
  readonly preview: string;
}

/**
 * `file` as a project's picture, or null when the engine would not take it: not a PNG, JPEG or GIF, not readable as
 * one, or wider or taller than {@link MAX_PICTURE_SIDE}. Where the window cannot decode pictures, only its type is
 * checked (the engine checks the rest).
 */
export async function readPicture(file: File): Promise<ChosenPicture | null> {
  if (!PICTURE_TYPES.includes(file.type)) return null;
  const data = new Uint8Array(await file.arrayBuffer());
  if (typeof createImageBitmap === "function") {
    try {
      const bitmap = await createImageBitmap(new Blob([data], { type: file.type }));
      const tooLarge = bitmap.width > MAX_PICTURE_SIDE || bitmap.height > MAX_PICTURE_SIDE;
      bitmap.close();
      if (tooLarge) return null;
    } catch {
      return null;
    }
  }
  return { data, preview: `data:${file.type};base64,${base64(data)}` };
}

function base64(data: Uint8Array): string {
  let binary = "";
  const chunk = 0x8000;
  for (let i = 0; i < data.length; i += chunk) binary += String.fromCharCode(...data.subarray(i, i + chunk));
  return btoa(binary);
}

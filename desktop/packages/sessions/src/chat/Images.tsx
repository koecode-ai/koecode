import { Button, Dialog, Icon, Slot, useApp, useEngine } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { useText } from "@koe/texts";
import { RpcMethods, type PromptImage, type ChatImage, type ChatImageResult } from "@koecode/koewire";
import { useEffect, useRef, useState } from "react";

/** The most images one call takes. */
export const MAX_IMAGES = 16;

/** What each of `count` images may take in a call whose frame, with images, is `bytes` long and may be `limit`. */
export function allowance(bytes: (images: PromptImage[]) => number, limit: number, count: number) {
  const empty = { mimeType: "image/jpeg", data: new Uint8Array() };
  const overhead = bytes(Array(count).fill(empty)) + count * 4;
  return Math.floor(Math.min(768000, limit - overhead) / count);
}

export async function prepare(file: File, budget: number): Promise<PromptImage> {
  const bitmap = await createImageBitmap(file);
  try {
    let scale = Math.min(1, 3200 / Math.max(bitmap.width, bitmap.height));
    for (let i = 0; i < 16 && budget > 0; i++, scale *= .75) {
      const canvas = new OffscreenCanvas(Math.max(1, Math.floor(bitmap.width * scale)), Math.max(1, Math.floor(bitmap.height * scale)));
      const ctx = canvas.getContext("2d")!;
      ctx.fillStyle = "white";
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
      const blob = await canvas.convertToBlob({ type: "image/jpeg", quality: .85 });
      if (blob.size <= budget) return { mimeType: blob.type, data: new Uint8Array(await blob.arrayBuffer()) };
    }
    throw RangeError();
  } finally { bitmap.close(); }
}

/** `files` as the engine takes them in one call (see {@link allowance}); a RangeError when they do not fit. */
export async function prepareAll(files: readonly File[], bytes: (images: PromptImage[]) => number, limit: number): Promise<PromptImage[]> {
  const budget = allowance(bytes, limit, files.length);
  const images: PromptImage[] = [];
  for (const file of files) images.push(await prepare(file, budget));
  if (bytes(images) > limit) throw RangeError();
  return images;
}

function useUrl(blob?: Blob) {
  const [url, setUrl] = useState<string>();
  useEffect(() => {
    if (!blob) return;
    const url = URL.createObjectURL(blob);
    setUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [blob]);
  return url;
}

interface DraftProps {
  file: File;
  position: number;
  remove(): void;
}

export function DraftImage({ file, position, remove }: DraftProps) {
  const t = useText();
  const url = useUrl(file);
  return <span className="koe-chat-attachment">
    <ChatImageButton url={url} path={file.name} bytes={file.size} draft={{ position, remove }} />
    <button type="button" className="koe-chat-remove" aria-label={t("chat_image_remove_at", position)} onClick={remove}>
      <Icon name="xmark" size={11} />
    </button>
  </span>;
}

interface ImageProps {
  url: string | undefined;
  path: string;
  bytes: number;
  draft?: Omit<DraftProps, "file">;
}

function ChatImageButton({ url, path, bytes, draft }: ImageProps) {
  const t = useText();
  const [ratio, show] = useState<number>();
  const photo = useRef<HTMLImageElement>(null);
  const title = draft ? t("chat_image_open_at", draft.position) : t("chat_image_open");
  function open() {
    const image = photo.current!;
    show(image.naturalHeight ? image.naturalWidth / image.naturalHeight : 1);
  }
  function close() { show(undefined); }
  return <>
    <button type="button" className="koe-chat-image-open" aria-label={title} onClick={open}>
      <img ref={photo} alt="" src={url} />
    </button>
    {ratio && url && <Dialog open titleHidden title={title} className="koe-chat-image-dialog"
      style={{ "--photo-ratio": ratio } as React.CSSProperties}
      footerStart={draft && <Button onClick={() => { close(); draft.remove(); }}>
        {t("chat_image_remove_from_message")}
      </Button>}
      cancel={{ label: t("close"), onAction: close }}>
      <Slot id="session.image" ctx={{ url, path, bytes }} />
    </Dialog>}
  </>;
}

export class ImageCache {
  private readonly items = new Map<string, {request: Promise<ChatImageResult>; size: number}>();
  private bytes = 0;
  private readonly capacity: number;
  constructor(capacity = 30 * 1024 * 1024) { this.capacity = capacity; }

  get(key: string, load: () => Promise<ChatImageResult>) {
    const hit = this.items.get(key);
    if (hit) {
      this.items.delete(key);
      this.items.set(key, hit);
      return hit.request;
    }
    const item = {request: load(), size: 0};
    this.items.set(key, item);
    void item.request.then(result => {
      item.size = Math.max(256, result.data.byteLength);
      this.bytes += item.size;
      for (const [id, entry] of this.items) {
        if (this.bytes <= this.capacity) break;
        if (entry.size === 0) continue;
        this.items.delete(id);
        this.bytes -= entry.size;
      }
    }, () => this.items.delete(key));
    return item.request;
  }
}

const cache = new WeakMap<object, ImageCache>();
export function Thumbnail({ session, image }: { session: SessionRef; image: ChatImage | PromptImage }) {
  const t = useText();
  const client = useApp().client;
  const store = client.store(session.engineId);
  const online = useEngine(session.engineId)?.isConnected;
  const [attempt, retry] = useState(0);
  const target = useRef<HTMLDivElement>(null);
  const [data, set] = useState<Uint8Array | null>();
  const [error, fail] = useState(false);
  const sessionId = session.sessionId;
  useEffect(() => {
    if ("data" in image) { set(image.data); return; }
    if (!store || !target.current) return;
    let visible = false;
    const observer = new IntersectionObserver(entries => {
      visible = entries.some(e => e.isIntersecting);
      if (!visible) { set(undefined); return; }
      const items = cache.get(client) ?? new ImageCache();
      cache.set(client, items);
      const key = JSON.stringify([session.engineId, sessionId, image.id]);
      fail(false);
      const request = items.get(key, () => store.call(RpcMethods.ChatImage, { sessionId, imageId: image.id }));
      void request.then(result => { if (visible) set(result.expired ? null : result.data); }, () => {
        if (visible) fail(true);
      });
    });
    observer.observe(target.current);
    return () => { visible = false; observer.disconnect(); };
  }, [store, client, session.engineId, sessionId, image, online, attempt]);
  const [blob, update] = useState<Blob>();
  useEffect(() => { update(data ? new Blob([data.slice()], {type:image.mimeType}) : undefined); }, [data, image.mimeType]);
  const url = useUrl(blob);
  return <div ref={target} data-expired={data === null || undefined} className="koe-chat-thumbnail">
    {error ? <button type="button" onClick={() => retry(n=>n+1)}>{t("chat_image_load_failed")}</button> : data === null ? t("chat_image_expired") : url && data &&
      <ChatImageButton url={url} path={image.mimeType === "image/png" ? "image.png" : "image.jpg"} bytes={data.length} />}
  </div>;
}

import { expect, test } from "vitest";
import { promptBytes } from "@koe/state";
import { allowance } from "../src/chat/Images";
test("the entire binary RPC fits, including multibyte text and all image headers", () => {
  const params = {sessionId: crypto.randomUUID(), messageId: crypto.randomUUID(), text: "📷".repeat(12000)};
  const size = allowance(images => promptBytes({...params, images}), 100000, 16);
  expect(size).toBeGreaterThan(3000);
  expect(promptBytes({...params,images:Array(16).fill({data:new Uint8Array(size),mimeType:"image/jpeg"})})).toBeLessThanOrEqual(100000);
});

import { ImageCache, prepare } from "../src/chat/Images";
import { ChatDrafts } from "../src/chat/ChatField";
import { refKey, type ClientDispatcher } from "@koe/state";
import { vi } from "vitest";

test("sharing requests, retry after failure and eviction by bytes", async () => {
  const cache = new ImageCache(500);
  const load = vi.fn(async () => ({expired:false, data:new Uint8Array(300)}));
  await expect(cache.get("a", async () => { throw Error("offline"); })).rejects.toThrow();
  await Promise.all([cache.get("a",load),cache.get("a",load)]);
  expect(load).toHaveBeenCalledTimes(1);
  await cache.get("b",load);
  await cache.get("a",load);
  expect(load).toHaveBeenCalledTimes(3);
});

test.each(["preparing","stopped"])("retains blocked dictation during %s", async state => {
  const drafts = new ChatDrafts();
  const ref = {engineId:"e",sessionId:"s"};
  const key = refKey(ref);
  const dispatcher = {imageSettings:()=>({input:state === "preparing"}),send:vi.fn()};
  drafts.files.set(key,[new File([],"sample.png")]);
  if (state === "preparing") drafts.preparing.add(key);
  drafts.setDraft(ref,"before");
  expect(await drafts.dictate(dispatcher as unknown as ClientDispatcher,ref,"after",{language:"es"})).toBeNull();
  expect(drafts.draft(ref)).toBe("before after");
  expect(drafts.problems.get(key)).toBe(state === "preparing" ? "chat_image_busy" : "chat_image_unavailable");
  expect(dispatcher.send).not.toHaveBeenCalled();
});

test("transparent pixels have a white background before JPEG conversion", async () => {
  const calls:string[] = [];
  const ctx = {fillStyle:"",fillRect:()=>calls.push(ctx.fillStyle),drawImage:()=>calls.push("image")};
  vi.stubGlobal("createImageBitmap", async () => ({width:4000,height:4000,close() {}}));
  vi.stubGlobal("OffscreenCanvas",class {
    getContext() {return ctx;}
    async convertToBlob() {return {type:"image/jpeg",size:5,arrayBuffer:async()=>new ArrayBuffer(5)};}
  });
  try {
    await prepare(new File([],"transparent.png"),100);
    expect(calls).toEqual(["white","image"]);
    const drafts = new ChatDrafts();
    const ref = {engineId:"e",sessionId:"s"};
    const key = refKey(ref);
    const dispatcher = {imageSettings:()=>({input:true,limit:100000}),send:vi.fn()};
    drafts.files.set(key,[new File([],"sample.png")]);
    const pending = drafts.sendImages(dispatcher as unknown as ClientDispatcher, ref);
    drafts.setDraft(ref,"still typing");
    expect(await pending).toBeNull();
    expect(drafts.problems.get(key)).toBe("chat_image_not_delivered");
    expect(drafts.draft(ref)).toBe("still typing");
    expect(drafts.files.get(key)).toHaveLength(1);
    expect(dispatcher.send).not.toHaveBeenCalled();
  } finally { vi.unstubAllGlobals(); }
});

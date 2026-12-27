// Android's ProjectImagesTest, translated.
import { CallError } from "@koe/koewire-client";
import type { ActionResult } from "@koe/state";
import { describe, expect, it } from "vitest";
import { MemoryByteFiles, ProjectImages } from "../src/index";

const hash = "a".repeat(64);
const png = new TextEncoder().encode("png");

function rig(cache = new MemoryByteFiles()) {
  const asked: string[] = [];
  const answer: { value: ActionResult<Uint8Array> } = { value: { kind: "done", value: png } };
  const images = (): ProjectImages =>
    new ProjectImages({
      cache,
      fetch: (engineId, projectId) => {
        asked.push(`${engineId}/${projectId}`);
        return Promise.resolve(answer.value);
      },
      decode: (bytes) => new TextDecoder().decode(bytes),
    });
  return { cache, asked, answer, images };
}

describe("ProjectImages (ProjectImagesTest)", () => {
  it("a picture is asked for once per hash, kept on disk, and read from there next time", async () => {
    const r = rig();
    const first = r.images();
    await first.want("e1", "p1", hash);
    await first.want("e1", "p1", hash);
    expect(r.asked).toEqual(["e1/p1"]);
    expect(first.images.value).toEqual(new Map([[hash, "png"]]));
    expect(new TextDecoder().decode(r.cache.files.get(`project-images/${hash}.png`))).toBe("png");

    // Another run of the app: from the disk, nothing asked.
    const again = r.images();
    await again.want("e1", "p1", hash);
    expect(r.asked).toHaveLength(1);
    expect(again.images.value).toEqual(new Map([[hash, "png"]]));
  });

  it("not connected is asked again, the engine's no is not, and a hash that is not one is never asked", async () => {
    const r = rig();
    const images = r.images();
    r.answer.value = { kind: "not_connected" };
    await images.want("e1", "p1", hash);
    await images.want("e1", "p1", hash);
    expect(r.asked).toHaveLength(2);
    r.answer.value = { kind: "failed", error: CallError.remote("project.image", { code: "not_found", message: "no picture" }) };
    await images.want("e1", "p1", hash);
    await images.want("e1", "p1", hash);
    expect(r.asked).toHaveLength(3);
    await images.want("e1", "p1", "../../etc/passwd");
    expect(r.asked).toHaveLength(3);
    expect(images.images.value).toEqual(new Map());
  });

  // Beyond Android's test: what the desktop adds.
  it("two rows and a header painted at once make one call", async () => {
    const r = rig();
    const images = r.images();
    await Promise.all([images.want("own", "p1", hash), images.want("own", "p1", hash), images.want("own", "p1", hash)]);
    expect(r.asked).toEqual(["own/p1"]);
  });

  it("a connection that failed on the way is asked again; one the app may not ask for is not", async () => {
    const r = rig();
    const images = r.images();
    r.answer.value = { kind: "failed", error: CallError.disconnected("project.image", null, true) };
    await images.want("e1", "p1", hash);
    await images.want("e1", "p1", hash);
    expect(r.asked).toHaveLength(2);
    r.answer.value = { kind: "unavailable" };
    const other = "b".repeat(64);
    await images.want("e1", "p1", other);
    await images.want("e1", "p1", other);
    expect(r.asked).toHaveLength(3);
    // Upper-case hex is not what the engine sends: never asked.
    await images.want("e1", "p1", "A".repeat(64));
    expect(r.asked).toHaveLength(3);
  });
});

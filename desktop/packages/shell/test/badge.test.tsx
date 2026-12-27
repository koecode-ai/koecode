// The project's badge: Android's ProjectBadgeIcon.kt and the monogram case of
// SessionListModelTest (`the monogram is the iPhone's`).
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { RpcMethods } from "@koecode/koewire";
import { KoeWireFixtures, resultFields } from "@koe/testing";
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { MemoryByteFiles, ProjectBadgeIcon, type ProjectBadgeData, ProjectMonogram, badgeColor, isEmoji } from "../src/index";
import { P_APP, mount, one, twoEngines } from "./support";

afterEach(cleanup);

function paint(badge: Partial<ProjectBadgeData>, o: { size?: number; image?: string } = {}): HTMLElement {
  const { container } = render(<ProjectBadgeIcon badge={{ name: "koecode app", icon: "folder.fill", color: "blue", ...badge }} {...o} />);
  return one(container, ".koe-badge");
}

describe("ProjectMonogram", () => {
  it("the monogram is the iPhone's", () => {
    expect(ProjectMonogram.of("koecode app")).toBe("KA");
    expect(ProjectMonogram.of("KoeCode")).toBe("KC");
    expect(ProjectMonogram.of("orbit-docs")).toBe("OD");
    expect(ProjectMonogram.of("web")).toBe("W");
    expect(ProjectMonogram.of("  _tools")).toBe("T");
    expect(ProjectMonogram.of("--- !!")).toBe("");
  });
});

describe("ProjectBadgeIcon", () => {
  it("with the default folder: the initials on the project's colour; one letter when it is small", () => {
    const badge = paint({});
    expect(badge.className).toContain("koe-badge-monogram");
    expect(badge.textContent).toBe("KA");
    expect(badge.style.backgroundColor).toBe("var(--koe-system-blue)");
    expect(paint({ name: "KoeCode" }, { size: 12 }).textContent).toBe("K");
  });

  it("another Mac symbol: its own icon in its colour; one it does not know: the folder", () => {
    const star = paint({ icon: "star.fill", color: "green" });
    expect(star.dataset["symbol"]).toBe("star.fill");
    expect(star.style.color).toBe("var(--koe-system-green)");
    expect(paint({ icon: "tortoise.fill" }).dataset["symbol"]).toBe("folder.fill");
    // A default folder with a name that gives no initials: the folder symbol.
    expect(paint({ name: "--- !!" }).dataset["symbol"]).toBe("folder.fill");
  });

  it("an emoji as the icon: the emoji as it is; an asset name is not one", () => {
    const badge = paint({ icon: "star.fill", customIcon: "🚀" });
    expect(badge.textContent).toBe("🚀");
    expect(badge.dataset["emoji"]).toBe("");
    expect(isEmoji("🚀")).toBe(true);
    expect(isEmoji("AppIcon")).toBe(false);
    expect(isEmoji(" ")).toBe(false);
    expect(paint({ customIcon: "AppIcon" }).textContent).toBe("KA");
  });

  it("the colour is the system's by name or a hex, blue otherwise; the text goes dark on yellow and teal", () => {
    expect(badgeColor("Orange")).toBe("var(--koe-system-orange)");
    expect(badgeColor("#3366FF")).toBe("#3366FF");
    expect(badgeColor("3366ff")).toBe("#3366ff");
    expect(badgeColor("#33F")).toBe("var(--koe-system-blue)");
    expect(badgeColor("chartreuse")).toBe("var(--koe-system-blue)");
    expect(paint({ color: "yellow" }).dataset["darkText"]).toBe("");
    expect(paint({ color: "teal" }).dataset["darkText"]).toBe("");
    expect(paint({ color: "red" }).dataset["darkText"]).toBeUndefined();
  });

  it("the project's picture, when there is one, wins over everything", () => {
    const badge = paint({ customIcon: "🚀" }, { image: "data:image/png;base64,cG5n" });
    expect(badge.tagName).toBe("IMG");
    expect(badge.getAttribute("src")).toBe("data:image/png;base64,cG5n");
  });
});

describe("the badge in the app", () => {
  it("rows of a project with a picture ask for it once, keep it in the app's cache and paint it", async () => {
    const hash = "c".repeat(64);
    const engines = await twoEngines();
    const project = { ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), image: { hash, bytes: 3 } };
    engines.own.host.projects = [project, ...engines.own.host.projects.slice(1)];
    engines.own.host.handlers.set(RpcMethods.ProjectImage.name, () =>
      resultFields(RpcMethods.ProjectImage, { image: { hash, bytes: 3 }, data: new TextEncoder().encode("png") }),
    );
    await engines.client.store(OWN_ENGINE_ID)?.reload();
    const cache = new MemoryByteFiles();
    const m = await mount({ engines, imageCache: cache });
    await m.settle();
    await m.settle();
    // Two sessions of «koecode app» in the sidebar, under its header with its icon: one call.
    expect(engines.own.host.callsOf(RpcMethods.ProjectImage)).toHaveLength(1);
    expect(cache.files.has(`project-images/${hash}.png`)).toBe(true);
    const images = m.container.querySelectorAll<HTMLImageElement>(`.koe-session-row [data-project="${P_APP}"] img.koe-badge`);
    expect(images.length).toBe(2);
    expect(m.container.querySelectorAll(`.koe-session-group-title [data-project="${P_APP}"] img.koe-badge`)).toHaveLength(1);
    expect(images[0]?.getAttribute("src")).toBe("data:image/png;base64,cG5n");
  });
});

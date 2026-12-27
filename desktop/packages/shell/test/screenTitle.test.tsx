/*
 * The title of a screen without a session (window/SessionHeader.tsx): the row over the centre is never empty, as the
 * Mac's Settings window.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { act, cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { WindowChrome } from "../src/index";
import { S_APP_2, mount, one } from "./support";

afterEach(cleanup);

const GNOME: WindowChrome = { os: "linux", effect: "none", buttons: { left: [], right: ["minimize", "maximize", "close"] } };

describe("the title of a screen without a session", () => {
  it("is the app's name at the start, in the middle of the row; Settings has its island instead", async () => {
    const m = await mount({ windowChrome: GNOME });
    act(() => m.app.navigation.showSessions());
    const strip = () => one(m.container, ".koe-window-main > .koe-window-strip");
    expect(one(strip(), ".koe-screen-title").textContent).toBe("KoeCode");
    expect(one(strip(), "[data-screen]").dataset["screen"]).toBe("start");
    act(() => m.app.navigation.openSettings());
    expect(strip().querySelector(".koe-screen-title")).toBeNull();
    expect(one(strip(), "[data-screen]").dataset["screen"]).toBe("settings");
    expect(one(strip(), '[data-island="title"]').textContent).toBe("AjustesNotificaciones");
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, S_APP_2)));
    expect(strip().querySelector(".koe-screen-title")).toBeNull();
  });
});

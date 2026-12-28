/*
 * Closing the app with unsaved files: the question goes before every other one, names the files, and only its
 * «Salir sin guardar» closes; also when the window's close button quits the app.
 */
import { Gate } from "@koe/testing";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type WindowClosing, installCloseQuestion } from "../src/index";
import { type Mounted, mount, twoEngines } from "./support";

afterEach(cleanup);

const MENU = { session: "Recetas", path: "/recetas/menu.md" };
const dialog = () => document.body.querySelector<HTMLElement>('[role="alertdialog"]');
const button = (text: string) => [...dialog()!.querySelectorAll("button")].find((each) => each.textContent === text)!;
const press = async (m: Mounted, text: string) => {
  fireEvent.click(button(text));
  await m.settle();
};
const quit = async (m: Mounted) => {
  act(() => void m.app.requestQuit());
  await m.settle();
};

/** The window over an engine that cannot be stopped (macOS), so quitting asks nothing else. */
const alone = async () => mount({ features: [], engines: await twoEngines({ os: "macos" }) });

it("shows pending shutdown once and offers Quit after refusal", async () => {
  const engines = await twoEngines({ os: "windows" });
  const host = engines.own.host;
  const gate = new Gate();
  host.gates.set("engine.shutdown", gate);
  host.failing.set("engine.shutdown", "internal");
  const m = await mount({ features: [], engines });
  await quit(m);
  await press(m, "Salir y detener las sesiones");
  await quit(m);
  expect(dialog()?.textContent).toContain("Esperando al motor");
  expect(button("Salir y detener las sesiones")).toBeUndefined();
  gate.open();
  await m.settle();
  expect(dialog()?.textContent).toContain("No se pudo detener el motor");
  expect(m.exits.count).toBe(0);
  await press(m, "Salir");
  expect(host.callsOf("engine.shutdown")).toHaveLength(1);
  expect(m.exits.count).toBe(1);
});

it("lets Quit close the app once even if shutdown is still pending", async () => {
  const engines = await twoEngines({ os: "windows" });
  const gate = new Gate();
  engines.own.host.gates.set("engine.shutdown", gate);
  const m = await mount({ features: [], engines });
  await quit(m);
  await press(m, "Salir y detener las sesiones");
  await press(m, "Salir");
  expect(m.exits.count).toBe(1);
  act(() => engines.own.link.drop());
  gate.open();
  await m.settle();
  expect(m.exits.count).toBe(1);
});

describe("quitting with unsaved files", () => {
  it("nothing unsaved: quits without asking", async () => {
    const m = await alone();
    await quit(m);
    expect(m.exits.count).toBe(1);
  });

  it("names each file with its session; Enter and Escape stay, and the files with them", async () => {
    const m = await alone();
    m.app.unsaved.files.set([MENU]);
    await quit(m);
    expect(dialog()!.textContent).toContain("Hay archivos sin guardar");
    expect(dialog()!.textContent).toContain("menu.md (Recetas)");
    expect(document.activeElement).toBe(button("Cancelar"));
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    await m.settle();
    expect(dialog()).toBeNull();
    await quit(m);
    await press(m, "Cancelar");
    expect(m.exits.count).toBe(0);
    expect(m.app.unsaved.files.value).toEqual([MENU]);

    await quit(m);
    await press(m, "Salir sin guardar");
    expect(m.exits.count).toBe(1);
  });

  it("then asks how to quit, when the engine can be stopped", async () => {
    const m = await mount({ features: [], engines: await twoEngines() });
    m.app.unsaved.files.set([MENU]);
    await quit(m);
    expect(m.app.quitPrompt.value).toBeNull();
    await press(m, "Salir sin guardar");
    expect(m.app.quitPrompt.value).toEqual(["quit", "quit_and_stop_sessions"]);
    expect(m.exits.count).toBe(0);
  });

  it("orders by session and cuts a long list", async () => {
    const m = await alone();
    m.app.unsaved.files.set([{ session: "Zeta", path: "/z.md" }, ...Array.from({ length: 8 }, (_, i) => ({ session: "Alfa", path: `/a/${8 - i}.md` }))]);
    await quit(m);
    const lines = dialog()!.querySelector(".koe-quit-message")!.textContent!.split("\n");
    expect(lines.slice(0, 7)).toEqual([...[1, 2, 3, 4, 5, 6].map((i) => `${i}.md (Alfa)`), "Y 3 más"]);
  });

  it("closing the window asks too, and says so to the core only while something is unsaved", async () => {
    const m = await alone();
    const told: boolean[] = [];
    let request = () => {};
    const closing: WindowClosing = {
      askBeforeClosing: async (enabled) => void told.push(enabled),
      onRequest: (listener) => {
        request = listener;
        return () => {};
      },
    };
    const stop = installCloseQuestion(m.app, closing);
    m.app.unsaved.files.set([MENU]);
    m.app.unsaved.files.set([MENU, { session: undefined, path: "/b" }]);
    m.app.unsaved.files.set([]);
    m.app.unsaved.files.set([MENU]);
    expect(told).toEqual([false, true, false, true]);
    act(() => request());
    expect(told, "the page is there to ask").toHaveLength(5);
    await press(m, "Cancelar");
    expect(m.exits.count).toBe(0);
    act(() => request());
    await press(m, "Salir sin guardar");
    expect(m.exits.count).toBe(1);
    stop();
  });

  it("never waits for an answer when the window cannot ask", async () => {
    const m = await alone();
    m.app.unsaved.files.set([MENU]);
    const asked = m.app.requestClose();
    await m.settle();
    expect(dialog()).not.toBeNull();
    // The window goes with the question open: the changes are not lost by that, and the next close goes on.
    cleanup();
    expect(await asked).toBeNull();
    expect(m.exits.count).toBe(0);
    await m.app.requestClose();
    expect(m.exits.count).toBe(1);
  });
});

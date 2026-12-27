import { describe, expect, it } from "vitest";
import { PlatformError, abbreviateHome, homeFolder, pickFolder } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

describe("pickFolder", () => {
  it("asks the core's picker with its title and start, and gives the folder chosen", async () => {
    const ipc = new FakePlatformIpc();
    ipc.pickedFolder = "/home/ana/nuevo";
    expect(await pickFolder({ title: "Selecciona la carpeta del proyecto", start: "/home/ana" }, ipc)).toBe("/home/ana/nuevo");
    expect(ipc.calls).toEqual([{ command: "plugin:koe-platform|pick_folder", args: { title: "Selecciona la carpeta del proyecto", start: "/home/ana" } }]);
  });

  it("is null when the person cancelled", async () => {
    const ipc = new FakePlatformIpc();
    expect(await pickFolder({}, ipc)).toBeNull();
    expect(ipc.calls[0]?.args).toEqual({});
  });
});

describe("homeFolder", () => {
  it("asks Tauri's path plugin for the home folder", async () => {
    const ipc = new FakePlatformIpc();
    expect(await homeFolder(ipc)).toBe("/home/ana");
    expect(ipc.calls).toEqual([{ command: "plugin:path|resolve_directory", args: { directory: 21 } }]);
  });

  it("is null when the core cannot say", async () => {
    const ipc = new FakePlatformIpc();
    ipc.invoke = () => Promise.reject(new PlatformError("unavailable", "no core"));
    expect(await homeFolder(ipc)).toBeNull();
  });
});

describe("abbreviateHome", () => {
  it("writes the home as ~, inside it as ~/…, and leaves the rest as it is", () => {
    expect(abbreviateHome("/home/ana/nuevo", "/home/ana")).toBe("~/nuevo");
    expect(abbreviateHome("/home/ana", "/home/ana/")).toBe("~");
    expect(abbreviateHome("C:\\Users\\ana\\nuevo", "C:\\Users\\ana")).toBe("~\\nuevo");
    expect(abbreviateHome("/home/anabel/nuevo", "/home/ana")).toBe("/home/anabel/nuevo");
    expect(abbreviateHome("/srv/nuevo", "/home/ana")).toBe("/srv/nuevo");
    expect(abbreviateHome("/home/ana/nuevo", null)).toBe("/home/ana/nuevo");
  });
});

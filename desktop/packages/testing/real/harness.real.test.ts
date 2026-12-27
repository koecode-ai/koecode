import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { afterAll, describe, expect, it } from "vitest";
import { startEngines, withHosts } from "../src/real/index";

/*
 * The harness of real engines itself: what it gives, what it leaves behind, and what it
 * refuses (the ports and the data of the user's engine).
 */

const roots = (): string[] => readdirSync("/tmp").filter((name) => /^koe-e1-[A-Za-z0-9]{4}$/.test(name));
const fakeHomes: string[] = [];

afterAll(() => {
  for (const home of fakeHomes) rmSync(home, { recursive: true, force: true });
});

describe("real-engines.sh", () => {
  it("gives an engine with its socket, port, client, pairing, stop and start, and leaves no process nor folder", async () => {
    const engines = await startEngines(1);
    const [engine] = engines.engines;
    let pid: number;
    try {
      expect(engine!.socket.startsWith(`${engines.root}/`)).toBe(true);
      expect(engine!.socket.length).toBeLessThan(104);
      expect([8765, 8865]).not.toContain(engine!.port);
      expect(engine!.dataDir.startsWith(`${engines.root}/`)).toBe(true);

      const info = await engine!.rpc<{ engine: { engine_name: string } }>("engine.info");
      expect(info.engine.engine_name).toBe(engine!.name);
      const window = await engine!.pair();
      const params = new URL(window.link).searchParams;
      expect(params.get("h")).toBe("127.0.0.1");
      expect(params.get("p")).toBe(String(engine!.port));
      expect(params.get("fp")).toBe(Buffer.from(window.spki, "hex").toString("base64url"));
      expect(params.get("n")).toBe(engine!.name);
      expect(params.get("t")?.length).toBe(22);
      expect(window.spki).toMatch(/^[0-9a-f]{64}$/);

      await engine!.stop();
      await expect(engine!.client("sessions")).rejects.toThrow();
      await engine!.start();
      expect(await engine!.clientJson("sessions")).toEqual([]);
      pid = Number(readFileSync(join(engines.root, "e1", "engine.pid"), "utf8"));
    } finally {
      await engines.cleanup();
    }
    expect(existsSync(engines.root)).toBe(false);
    expect(() => process.kill(pid, 0)).toThrow();
  });

  // Without koecode_testapp the plans' load guard reads the real machine: with other sessions' builds beside the
  // tests (load over 3 per core) it holds the plan’s agents. The build info says it whatever the load.
  it("builds an engine whose plans never wait for the machine's load: the koecode_testapp tag", async () => {
    const engines = await startEngines(1);
    try {
      const info = execFileSync("go", ["version", "-m", join(engines.bin, process.platform === "win32" ? "koecode.exe" : "koecode")], { encoding: "utf8" });
      const tags = /^\s*build\s+-tags=(\S+)$/m.exec(info)?.[1]?.split(",") ?? [];
      expect(tags).toEqual(expect.arrayContaining(["koecode_testkey", "koecode_testapp"]));
    } finally {
      await engines.cleanup();
    }
  });

  it.each([8765, 8865])("refuses port %i and leaves nothing behind", async (port) => {
    const before = roots();
    await expect(startEngines(1, { env: { ...process.env, KOE_REAL_PORTS: String(port) } })).rejects.toThrow(`port ${port} is the user's engine's`);
    expect(roots()).toEqual(before);
  });

  it("refuses the data of the user's engine, and removes what it made", async () => {
    // A HOME of its own: the user's engine of this test is in it, never the real one.
    const home = mkdtempSync(join(tmpdir(), "koe-e1-home-"));
    fakeHomes.push(home);
    const state = process.platform === "darwin" ? join(home, "Library", "Application Support", "KoeCode", "engine") : join(home, ".local", "state", "koecode");
    const env = { ...process.env, HOME: home, KOE_REAL_ROOT: state, XDG_STATE_HOME: "" };
    await expect(startEngines(1, { env })).rejects.toThrow("refused");
    expect(existsSync(state)).toBe(false);
  });

  it("puts the engine's own address in the pairing link", () => {
    expect(withHosts("koecode://pair?h=192.168.1.2,host.local&p=19801&fp=ab&t=tok&n=x", ["127.0.0.1"])).toBe(
      "koecode://pair?h=127.0.0.1&p=19801&fp=ab&t=tok&n=x",
    );
  });
});

/*
 * The one check of whether an engine has a method: the capability its descriptor needs (`x-capability`).
 */
import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { offers } from "../src/index";

describe("offers", () => {
  it("needs the capability of the method's descriptor, and only that one", () => {
    expect(offers({ capabilities: new Set(["localhost_tunnel"]) }, RpcMethods.LoopbackPorts)).toBe(true);
    expect(offers({ capabilities: new Set() }, RpcMethods.LoopbackPorts)).toBe(false);
    expect(offers({ capabilities: new Set() }, RpcMethods.SessionSend)).toBe(true);
  });

  it("reads a method by its wire name as by its descriptor", () => {
    expect(offers({ capabilities: new Set() }, RpcMethods.LoopbackPorts.name)).toBe(false);
    expect(offers({ capabilities: new Set(["localhost_tunnel"]) }, RpcMethods.LoopbackPorts.name)).toBe(true);
    // A name the schema does not have needs no capability.
    expect(offers({ capabilities: new Set() }, "nothing.here")).toBe(true);
  });
});

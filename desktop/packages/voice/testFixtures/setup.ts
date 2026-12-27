// The setup file of the Vitest project `voice` (vitest.config.ts): Kotlin's equalities for toEqual.
import { expect } from "vitest";
import { voiceEqualityTester } from "./equality";

expect.addEqualityTesters([voiceEqualityTester]);

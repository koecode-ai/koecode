// The shared tables of the rule for «has Pro», read where they are (assets/pro), never a copy.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

/** The monorepo's assets/pro. */
export const PRO_ASSETS = resolve(import.meta.dirname, "../../../../assets/pro");

const read = <T>(name: string): T => JSON.parse(readFileSync(resolve(PRO_ASSETS, name), "utf8")) as T;

export const proofCases = <T>(): T => read<T>("proof-cases.json");
export const requestCases = <T>(): T => read<T>("request-cases.json");

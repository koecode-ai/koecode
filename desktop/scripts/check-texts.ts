// Checks the texts of every package: see packages/texts/tools/check-texts.ts.
import { main } from "../packages/texts/tools/check-texts.ts";

process.exitCode = main(process.argv.slice(2));

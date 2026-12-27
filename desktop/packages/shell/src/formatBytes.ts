/*
 * Byte counts as the Mac writes them.
 */
/**
 * A size as the Mac's `ByteCountFormatter` (`.file` style) writes it: decimal units, whole bytes and kilobytes,
 * one decimal in megabytes and two in gigabytes, in the app's language.
 */
export function formatBytes(bytes: number, language: string): string {
  const units = [
    { unit: "byte", size: 1, digits: 0 },
    { unit: "kilobyte", size: 1e3, digits: 0 },
    { unit: "megabyte", size: 1e6, digits: 1 },
    { unit: "gigabyte", size: 1e9, digits: 2 },
  ] as const;
  let chosen: (typeof units)[number] = units[0];
  for (const candidate of units) if (bytes >= candidate.size) chosen = candidate;
  return new Intl.NumberFormat(language, {
    style: "unit",
    unit: chosen.unit,
    unitDisplay: chosen.unit === "byte" ? "long" : "short",
    maximumFractionDigits: chosen.digits,
  }).format(bytes / chosen.size);
}

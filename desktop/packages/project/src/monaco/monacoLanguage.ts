/**
 * Monaco's language for a file, by its extension: the Mac's `MonacoConfig.languageForFile`, the same table.
 * A name without an extension is `plaintext`, except `Dockerfile`, which the Mac's table misses because it only
 * reads the extension; here the whole name counts too.
 */
const BY_EXTENSION: Readonly<Record<string, string>> = {
  swift: "swift",
  js: "javascript",
  jsx: "javascript",
  ts: "typescript",
  tsx: "typescript",
  py: "python",
  rb: "ruby",
  go: "go",
  rs: "rust",
  java: "java",
  kt: "kotlin",
  kts: "kotlin",
  c: "c",
  h: "c",
  cpp: "cpp",
  cc: "cpp",
  cxx: "cpp",
  hpp: "cpp",
  cs: "csharp",
  php: "php",
  html: "html",
  htm: "html",
  css: "css",
  scss: "scss",
  sass: "scss",
  json: "json",
  xml: "xml",
  plist: "xml",
  yaml: "yaml",
  yml: "yaml",
  md: "markdown",
  markdown: "markdown",
  sql: "sql",
  sh: "shell",
  bash: "shell",
  zsh: "shell",
  dockerfile: "dockerfile",
};

export function monacoLanguageFor(fileName: string): string {
  const name = (fileName.split(/[\\/]/).pop() ?? "").toLowerCase();
  if (name === "dockerfile") return "dockerfile";
  const dot = name.lastIndexOf(".");
  if (dot <= 0) return "plaintext";
  return BY_EXTENSION[name.slice(dot + 1)] ?? "plaintext";
}

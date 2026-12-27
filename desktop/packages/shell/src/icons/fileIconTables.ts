/**
 * The Mac's file-icon tables, ported as data from `apple/Shared/FileExplorer/Services/FileIconProvider.swift`
 * (`iconByFilename` and `iconByExtension`). Each value names a vscode-icons SVG of
 * `apple/Shared/FileExplorer/Resources/FileIcons/` (the window serves that folder under {@link FILE_ICONS_PATH}; a
 * test fails if a name has no SVG there, or if these tables drift from the Mac's).
 */

/** Where the window serves the SVGs, relative to its root (vite/fileIcons.ts repeats it; a test checks they match). */
export const FILE_ICONS_PATH = "file-icons/";

/** The icon of a file no table names. */
export const DEFAULT_FILE_ICON = "default_file";

/** Files known by their whole name, lower-case: those without an extension, and dotfiles. */
export const ICON_BY_FILENAME: Readonly<Record<string, string>> = {
  dockerfile: "file_type_docker",
  "dockerfile.dev": "file_type_docker",
  "docker-compose.yml": "file_type_docker",
  "docker-compose.yaml": "file_type_docker",
  ".dockerignore": "file_type_docker",
  makefile: "file_type_config",
  ".gitignore": "file_type_git",
  ".gitattributes": "file_type_git",
  ".gitmodules": "file_type_git",
  ".gitkeep": "file_type_git",
  ".env": "file_type_dotenv",
  ".env.local": "file_type_dotenv",
  ".env.development": "file_type_dotenv",
  ".env.production": "file_type_dotenv",
  ".editorconfig": "file_type_editorconfig",
  ".babelrc": "file_type_babel",
  "babel.config.js": "file_type_babel",
  ".eslintrc": "file_type_eslint",
  ".eslintrc.js": "file_type_eslint",
  ".eslintrc.json": "file_type_eslint",
  ".prettierrc": "file_type_prettier",
  ".prettierrc.js": "file_type_prettier",
  ".prettierrc.json": "file_type_prettier",
  "package.json": "file_type_npm",
  "package-lock.json": "file_type_npm",
  "npm-shrinkwrap.json": "file_type_npm",
  license: "file_type_license",
  "license.md": "file_type_license",
  "license.txt": "file_type_license",
};

/** Extensions, lower-case and without the dot, to icon names (several aliases share an icon). */
export const ICON_BY_EXTENSION: Readonly<Record<string, string>> = {
  // Swift / Apple
  swift: "file_type_swift",
  xcodeproj: "file_type_xcode",
  xcworkspace: "file_type_xcode",
  pbxproj: "file_type_xcode",
  plist: "file_type_config",
  entitlements: "file_type_config",
  xcconfig: "file_type_config",

  // Web
  js: "file_type_js",
  mjs: "file_type_js",
  cjs: "file_type_js",
  jsx: "file_type_reactjs",
  ts: "file_type_typescript",
  tsx: "file_type_reactts",
  vue: "file_type_vue",
  html: "file_type_html",
  htm: "file_type_html",
  css: "file_type_css",
  scss: "file_type_sass",
  sass: "file_type_sass",
  less: "file_type_less",

  // General languages
  py: "file_type_python",
  pyc: "file_type_python",
  pyi: "file_type_python",
  rb: "file_type_ruby",
  go: "file_type_go",
  rs: "file_type_rust",
  java: "file_type_java",
  kt: "file_type_kotlin",
  kts: "file_type_kotlin",
  c: "file_type_c",
  cpp: "file_type_cpp",
  cc: "file_type_cpp",
  cxx: "file_type_cpp",
  h: "file_type_cheader",
  hpp: "file_type_cheader",
  hxx: "file_type_cheader",
  m: "file_type_objectivec",
  mm: "file_type_objectivec",
  lua: "file_type_lua",
  dart: "file_type_dartlang",
  ex: "file_type_elixir",
  exs: "file_type_elixir",
  pl: "file_type_perl",
  pm: "file_type_perl",
  hs: "file_type_haskell",
  elm: "file_type_elm",
  clj: "file_type_clojure",
  cljs: "file_type_clojure",
  groovy: "file_type_groovy",
  gradle: "file_type_gradle",

  // Shell
  sh: "file_type_shell",
  bash: "file_type_shell",
  zsh: "file_type_shell",
  fish: "file_type_shell",
  ps1: "file_type_powershell",

  // Data / config
  json: "file_type_json",
  jsonc: "file_type_json",
  yaml: "file_type_yaml",
  yml: "file_type_yaml",
  xml: "file_type_xml",
  toml: "file_type_toml",
  ini: "file_type_ini",
  conf: "file_type_config",
  config: "file_type_config",

  // Docs
  md: "file_type_markdown",
  markdown: "file_type_markdown",
  txt: "file_type_text",
  rtf: "file_type_text",
  log: "file_type_log",
  pdf: "file_type_pdf",

  // Media
  png: "file_type_image",
  jpg: "file_type_image",
  jpeg: "file_type_image",
  gif: "file_type_image",
  svg: "file_type_image",
  webp: "file_type_image",
  bmp: "file_type_image",
  ico: "file_type_image",
  heic: "file_type_image",
  tiff: "file_type_image",
  mp3: "file_type_audio",
  wav: "file_type_audio",
  aac: "file_type_audio",
  flac: "file_type_audio",
  ogg: "file_type_audio",
  m4a: "file_type_audio",

  // Fonts
  ttf: "file_type_font",
  otf: "file_type_font",
  woff: "file_type_font",
  woff2: "file_type_font",

  // Databases / queries
  sql: "file_type_sql",
  graphql: "file_type_graphql",
  gql: "file_type_graphql",

  // Misc
  pem: "file_type_certificate",
  crt: "file_type_certificate",
  cer: "file_type_certificate",
  key: "file_type_key",
  zip: "file_type_binary",
  tar: "file_type_binary",
  gz: "file_type_binary",
  bz2: "file_type_binary",
  "7z": "file_type_binary",
  rar: "file_type_binary",
  dmg: "file_type_binary",
  exe: "file_type_binary",
  app: "file_type_binary",
};

/**
 * The SVGs the Mac bundles (the files of `apple/Shared/FileExplorer/Resources/FileIcons/`, a test checks they match).
 * A table names one that is not there (`file_type_certificate`); the Mac then draws the SF `doc` in the secondary
 * colour (`apple/Shared/FileExplorer/Views/FileExplorerView.swift`), and so does the window.
 */
export const BUNDLED_FILE_ICONS: ReadonlySet<string> = new Set([
  "default_file",
  "default_folder",
  "default_folder_opened",
  "file_type_audio",
  "file_type_babel",
  "file_type_binary",
  "file_type_c",
  "file_type_cheader",
  "file_type_clojure",
  "file_type_config",
  "file_type_cpp",
  "file_type_css",
  "file_type_dartlang",
  "file_type_docker",
  "file_type_dotenv",
  "file_type_editorconfig",
  "file_type_elixir",
  "file_type_elm",
  "file_type_eslint",
  "file_type_font",
  "file_type_git",
  "file_type_go",
  "file_type_gradle",
  "file_type_graphql",
  "file_type_groovy",
  "file_type_haskell",
  "file_type_html",
  "file_type_image",
  "file_type_ini",
  "file_type_java",
  "file_type_js",
  "file_type_json",
  "file_type_key",
  "file_type_kotlin",
  "file_type_less",
  "file_type_license",
  "file_type_log",
  "file_type_lua",
  "file_type_markdown",
  "file_type_npm",
  "file_type_objectivec",
  "file_type_package",
  "file_type_pdf",
  "file_type_perl",
  "file_type_powershell",
  "file_type_prettier",
  "file_type_python",
  "file_type_reactjs",
  "file_type_reactts",
  "file_type_ruby",
  "file_type_rust",
  "file_type_sass",
  "file_type_shell",
  "file_type_sql",
  "file_type_swift",
  "file_type_text",
  "file_type_toml",
  "file_type_typescript",
  "file_type_vue",
  "file_type_xcode",
  "file_type_xml",
  "file_type_yaml",
]);

/** The extension as Foundation's `pathExtension` gives it: after the last dot, none for a dotfile like `.env`. */
export function pathExtension(fileName: string): string {
  const dot = fileName.lastIndexOf(".");
  return dot > 0 && dot < fileName.length - 1 ? fileName.slice(dot + 1) : "";
}

/**
 * The icon of a file, picked as `FileIconProvider.icon(for:isDirectory:)` does on the Mac: the whole name
 * first, then the extension, else {@link DEFAULT_FILE_ICON}. Takes a name or a path (only its last part counts).
 */
export function fileIconName(fileName: string): string {
  const name = (fileName.split(/[\\/]/).pop() ?? "").toLowerCase();
  // Own keys only: a file called `constructor` must not find Object's.
  if (Object.hasOwn(ICON_BY_FILENAME, name)) return ICON_BY_FILENAME[name]!;
  const ext = pathExtension(name);
  if (ext && Object.hasOwn(ICON_BY_EXTENSION, ext)) return ICON_BY_EXTENSION[ext]!;
  return DEFAULT_FILE_ICON;
}

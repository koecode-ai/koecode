import { BUNDLED_FILE_ICONS, FILE_ICONS_PATH, fileIconName } from "./fileIconTables";
import { Icon } from "./Icon";

export interface FileIconProps {
  /** The file's name (or path: only its last part counts). */
  name: string;
  directory?: boolean;
  /** For a folder: open in the tree. */
  expanded?: boolean;
  /** Width and height in px; 16 unless said. */
  size?: number;
}

/** The URL of a vscode-icons SVG in the window, e.g. `/file-icons/file_type_swift.svg`. */
export function fileIconUrl(icon: string): string {
  return `/${FILE_ICONS_PATH}${icon}.svg`;
}

/**
 * The icon of a file or folder, the one the Mac's file explorer gives it
 * (`apple/Shared/FileExplorer/Services/FileIconProvider.swift`): folders are `folder.fill` (`folder` when
 * expanded) in the accent colour; files are the vscode-icons SVG of their name or extension, or the SF `doc` in the
 * secondary colour when the Mac has no SVG of that name (`FileExplorerView.swift`). Decorative, like
 * {@link Icon}.
 */
export function FileIcon({ name, directory = false, expanded = false, size = 16 }: FileIconProps) {
  if (directory) {
    return <Icon name={expanded ? "folder" : "folder.fill"} size={size} className="koe-folder-icon" />;
  }
  const icon = fileIconName(name);
  if (!BUNDLED_FILE_ICONS.has(icon)) return <Icon name="doc" size={size} className="koe-file-icon-fallback" />;
  return <img className="koe-file-icon" src={fileIconUrl(icon)} alt="" width={size} height={size} draggable={false} data-icon={icon} />;
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Maps files to custom icons (vscode-icons style) or lets the system decide for
// everything we don't cover. Folders always use the system icon so they look
// familiar to Mac users.

import Foundation

public enum FileIcon {
    /// A bundled icon: `Resources/FileIcons/<name>.svg`.
    case custom(String)
    /// An SF Symbol, such as "folder" or "doc".
    case system(String)
}

public enum FileIconProvider {
    /// The icon of a file: the system's folder for a folder, a vscode-icons one for a file.
    public static func icon(for url: URL, isDirectory: Bool, isExpanded: Bool = false) -> FileIcon {
        if isDirectory {
            return .system(isExpanded ? "folder" : "folder.fill")
        }

        let name = url.lastPathComponent.lowercased()
        let ext = url.pathExtension.lowercased()

        // UIImage does not decode SVG, so iOS shows an SF Symbol per family of files.
        #if os(iOS)
        return .system(systemSymbol(forExtension: ext, filename: name))
        #else
        // 1) By exact name: files without an extension, or whose extension alone is ambiguous.
        if let byName = iconByFilename[name] {
            return .custom(byName)
        }

        // 2) By extension.
        if !ext.isEmpty, let byExt = iconByExtension[ext] {
            return .custom(byExt)
        }

        return .custom("default_file")
        #endif
    }

    /// SF Symbol per family of files, for iOS and iPadOS.
    private static func systemSymbol(forExtension ext: String, filename: String) -> String {
        if filename == "dockerfile" || filename.hasPrefix("docker-compose") {
            return "shippingbox"
        }
        switch ext {
        case "swift":
            return "swift"
        case "js", "jsx", "ts", "tsx", "json":
            return "curlybraces"
        case "py", "rb", "go", "rs", "java", "kt", "kts", "c", "h", "cpp", "cc",
             "cxx", "hpp", "cs", "php", "sql":
            return "chevron.left.forwardslash.chevron.right"
        case "html", "htm", "xml", "plist":
            return "chevron.left.forwardslash.chevron.right"
        case "css", "scss", "sass":
            return "paintbrush"
        case "md", "markdown", "txt", "rtf":
            return "doc.text"
        case "yaml", "yml", "toml", "ini", "conf", "env":
            return "gearshape"
        case "sh", "bash", "zsh":
            return "terminal"
        case "png", "jpg", "jpeg", "gif", "bmp", "tiff", "tif", "heic", "heif",
             "webp", "ico", "svg":
            return "photo"
        case "pdf":
            return "doc.richtext"
        case "zip", "tar", "gz", "bz2", "xz", "7z":
            return "doc.zipper"
        case "lock":
            return "lock"
        case "mp3", "wav", "m4a", "aac", "flac":
            return "waveform"
        case "mp4", "mov", "avi", "mkv":
            return "film"
        default:
            return "doc"
        }
    }

    // MARK: - Lookup tables

    /// Files known by their full name, such as Dockerfile, Makefile and dotfiles.
    private static let iconByFilename: [String: String] = [
        "dockerfile": "file_type_docker",
        "dockerfile.dev": "file_type_docker",
        "docker-compose.yml": "file_type_docker",
        "docker-compose.yaml": "file_type_docker",
        ".dockerignore": "file_type_docker",
        "makefile": "file_type_config",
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
        "license": "file_type_license",
        "license.md": "file_type_license",
        "license.txt": "file_type_license",
    ]

    /// Bundled icon per extension, named as in the vscode-icons repository.
    private static let iconByExtension: [String: String] = [
        // Swift / Apple
        "swift": "file_type_swift",
        "xcodeproj": "file_type_xcode",
        "xcworkspace": "file_type_xcode",
        "pbxproj": "file_type_xcode",
        "plist": "file_type_config",
        "entitlements": "file_type_config",
        "xcconfig": "file_type_config",

        // Web
        "js": "file_type_js",
        "mjs": "file_type_js",
        "cjs": "file_type_js",
        "jsx": "file_type_reactjs",
        "ts": "file_type_typescript",
        "tsx": "file_type_reactts",
        "vue": "file_type_vue",
        "html": "file_type_html",
        "htm": "file_type_html",
        "css": "file_type_css",
        "scss": "file_type_sass",
        "sass": "file_type_sass",
        "less": "file_type_less",

        // General languages
        "py": "file_type_python",
        "pyc": "file_type_python",
        "pyi": "file_type_python",
        "rb": "file_type_ruby",
        "go": "file_type_go",
        "rs": "file_type_rust",
        "java": "file_type_java",
        "kt": "file_type_kotlin",
        "kts": "file_type_kotlin",
        "c": "file_type_c",
        "cpp": "file_type_cpp",
        "cc": "file_type_cpp",
        "cxx": "file_type_cpp",
        "h": "file_type_cheader",
        "hpp": "file_type_cheader",
        "hxx": "file_type_cheader",
        "m": "file_type_objectivec",
        "mm": "file_type_objectivec",
        "lua": "file_type_lua",
        "dart": "file_type_dartlang",
        "ex": "file_type_elixir",
        "exs": "file_type_elixir",
        "pl": "file_type_perl",
        "pm": "file_type_perl",
        "hs": "file_type_haskell",
        "elm": "file_type_elm",
        "clj": "file_type_clojure",
        "cljs": "file_type_clojure",
        "groovy": "file_type_groovy",
        "gradle": "file_type_gradle",

        // Shell
        "sh": "file_type_shell",
        "bash": "file_type_shell",
        "zsh": "file_type_shell",
        "fish": "file_type_shell",
        "ps1": "file_type_powershell",

        // Data / config
        "json": "file_type_json",
        "jsonc": "file_type_json",
        "yaml": "file_type_yaml",
        "yml": "file_type_yaml",
        "xml": "file_type_xml",
        "toml": "file_type_toml",
        "ini": "file_type_ini",
        "conf": "file_type_config",
        "config": "file_type_config",

        // Docs
        "md": "file_type_markdown",
        "markdown": "file_type_markdown",
        "txt": "file_type_text",
        "rtf": "file_type_text",
        "log": "file_type_log",
        "pdf": "file_type_pdf",

        // Media
        "png": "file_type_image",
        "jpg": "file_type_image",
        "jpeg": "file_type_image",
        "gif": "file_type_image",
        "svg": "file_type_image",
        "webp": "file_type_image",
        "bmp": "file_type_image",
        "ico": "file_type_image",
        "heic": "file_type_image",
        "tiff": "file_type_image",
        "mp3": "file_type_audio",
        "wav": "file_type_audio",
        "aac": "file_type_audio",
        "flac": "file_type_audio",
        "ogg": "file_type_audio",
        "m4a": "file_type_audio",

        // Fonts
        "ttf": "file_type_font",
        "otf": "file_type_font",
        "woff": "file_type_font",
        "woff2": "file_type_font",

        // Databases / queries
        "sql": "file_type_sql",
        "graphql": "file_type_graphql",
        "gql": "file_type_graphql",

        // Misc
        "pem": "file_type_certificate",
        "crt": "file_type_certificate",
        "cer": "file_type_certificate",
        "key": "file_type_key",
        "zip": "file_type_binary",
        "tar": "file_type_binary",
        "gz": "file_type_binary",
        "bz2": "file_type_binary",
        "7z": "file_type_binary",
        "rar": "file_type_binary",
        "dmg": "file_type_binary",
        "exe": "file_type_binary",
        "app": "file_type_binary",
    ]
}

#if os(macOS)
import AppKit

/// Decoded SVG icons shared by every row of the file tree, so a row does not look its icon up in
/// the bundle and decode it on every `body` pass. Misses are cached too, so a name with no SVG does
/// not go back to the bundle either.
@MainActor
public enum FileIconCache {
    private final class Entry {
        let image: NSImage?
        init(_ image: NSImage?) { self.image = image }
    }

    private static let cache = NSCache<NSString, Entry>()

    public static func image(named name: String) -> NSImage? {
        let key = name as NSString
        if let entry = cache.object(forKey: key) { return entry.image }
        let image = loadFromBundle(name)
        cache.setObject(Entry(image), forKey: key)
        return image
    }

    private static func loadFromBundle(_ name: String) -> NSImage? {
        if let url = Bundle.main.url(forResource: name, withExtension: "svg", subdirectory: "FileIcons"),
           let image = NSImage(contentsOf: url) {
            return image
        }
        return NSImage(named: name)
    }
}
#endif

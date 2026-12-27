// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// A folder of an engine's machine, which may run any system: its path in pieces, as the engine
/// writes it. A `\` separates folders only in a Windows path; elsewhere it may be in a name.
nonisolated struct EngineFolderPath: Equatable, Sendable {
    /// What the path starts with: `/`, a drive (`C:\`) or a shared folder (`\\server\share\`).
    let root: String
    /// The folders from the root down to this one; empty for the root itself.
    let names: [String]
    let isWindows: Bool

    init(_ path: String) {
        let drive = path.prefix(2)
        if drive.count == 2, drive.last == ":", drive.first?.isLetter == true {
            isWindows = true
            root = drive + "\\"
            names = Self.names(path.dropFirst(2))
        } else if path.hasPrefix("\\\\") {
            isWindows = true
            let all = Self.names(path[...])
            root = "\\\\" + all.prefix(2).map { $0 + "\\" }.joined()
            names = Array(all.dropFirst(2))
        } else {
            isWindows = false
            root = path.hasPrefix("/") ? "/" : ""
            names = path.split(separator: "/").map(String.init)
        }
    }

    private init(root: String, names: [String], isWindows: Bool) {
        self.root = root
        self.names = names
        self.isWindows = isWindows
    }

    private static func names(_ path: Substring) -> [String] {
        path.split { $0 == "\\" || $0 == "/" }.map(String.init)
    }

    var path: String { root + names.joined(separator: isWindows ? "\\" : "/") }

    /// The folder's own name; a root's is the root.
    var name: String { names.last ?? root }

    /// This folder and the ones above it, from the root down.
    var ancestry: [EngineFolderPath] {
        (0...names.count).map { EngineFolderPath(root: root, names: Array(names.prefix($0)), isWindows: isWindows) }
    }

    func isInside(_ folder: EngineFolderPath) -> Bool {
        root == folder.root && names.starts(with: folder.names)
    }

    /// The path as it is shown: `~` for the home it is in.
    func abbreviated(home: EngineFolderPath?) -> String {
        guard let home, isInside(home) else { return path }
        return (["~"] + names.dropFirst(home.names.count)).joined(separator: isWindows ? "\\" : "/")
    }

    /// The path of a folder inside `path`, as the engine takes it on every system: the path, a
    /// `/` and the name.
    static func child(_ name: String, of path: String) -> String {
        path.hasSuffix("/") || path.hasSuffix("\\") && EngineFolderPath(path).isWindows ? path + name : "\(path)/\(name)"
    }
}

extension URL {
    /// File-system initializers and standardizedFileURL can decompose Unicode on Apple
    /// platforms. Keep the engine's spelling in the URL itself, including for URL keys.
    nonisolated init(enginePath path: String, isDirectory: Bool = false) {
        var components = URLComponents()
        if path.hasPrefix("/") {
            components.scheme = "file"
            components.host = ""
        }
        components.path = isDirectory && !path.hasSuffix("/") && !path.isEmpty ? path + "/" : path
        // URLComponents escapes the entire path and the authority is always empty.
        self = components.url!
    }

    nonisolated func engineChild(_ name: String, isDirectory: Bool = false) -> URL {
        URL(enginePath: EngineFolderPath.child(name, of: path), isDirectory: isDirectory)
    }

    /// `value` from this folder: absolute as it is, else inside it. An absolute Windows path is
    /// written with `/` between its folders, as the files of the tree are (`EngineFolderPath.child`),
    /// so a file is one URL however it is reached, and its last component is its name.
    nonisolated func resolvingEnginePath(_ value: String) -> URL {
        let folder = EngineFolderPath(path), file = EngineFolderPath(value)
        if folder.isWindows, file.isWindows {
            guard file.isInside(folder) else { return URL(enginePath: file.root + file.names.joined(separator: "/")) }
            return engineChild(file.names.dropFirst(folder.names.count).joined(separator: "/"))
        }
        return (value.hasPrefix("/") ? URL(enginePath: value) : engineChild(value)).standardized
    }
}

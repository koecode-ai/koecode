// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Types and scripts shared by the webview MCP tools. The embedded web preview lives on iOS
// (iPhone/iPad); the Mac delegates the tools over RPC to the device that has the browser open.

import Foundation

// MARK: - Captured entries

/// A console message captured by the interceptor injected in the web view. `url` is optional:
/// iOS does not always give the frame's information.
struct ConsoleLogEntry: Hashable, Sendable {
    let level: String
    let message: String
    let url: String
    let timestamp: Date
}

// MARK: - Interceptor scripts

/// Injected in `WKUserContentController` when the web view is created, to fill the console buffer
/// that `webview_console_logs` reads.
enum WebViewInterceptorScripts {
    /// Keeps the buffer bounded on noisy pages.
    static let maxConsoleEntries = 1000

    /// The registered message handler's name: the injected script and the Swift code share it.
    static let consoleHandlerName = "koeConsole"

    static let console: String = """
    (function() {
      if (window.__koeConsoleInstalled) return;
      window.__koeConsoleInstalled = true;
      var post = function(level, args) {
        try {
          var parts = [];
          for (var i = 0; i < args.length; i++) {
            var a = args[i];
            if (a === null) { parts.push('null'); continue; }
            if (a === undefined) { parts.push('undefined'); continue; }
            if (typeof a === 'object') {
              try { parts.push(JSON.stringify(a)); }
              catch (e) { parts.push(String(a)); }
            } else {
              parts.push(String(a));
            }
          }
          window.webkit.messageHandlers.koeConsole.postMessage({
            level: level,
            message: parts.join(' ')
          });
        } catch (e) {}
      };
      ['log', 'info', 'warn', 'error', 'debug'].forEach(function(level) {
        var orig = console[level];
        console[level] = function() {
          post(level, arguments);
          if (orig) orig.apply(console, arguments);
        };
      });
      window.addEventListener('error', function(e) {
        post('error', [(e.message || 'Error') + ' at ' + (e.filename || '?') + ':' + (e.lineno || '?')]);
      });
      window.addEventListener('unhandledrejection', function(e) {
        var reason = e.reason && e.reason.message ? e.reason.message : String(e.reason);
        post('error', ['Unhandled promise rejection: ' + reason]);
      });
    })();
    """
}

// MARK: - Filtering helpers

/// The filters of the console buffer, in one place so that the optional parameters (`level`,
/// `pattern`…) mean the same everywhere.
enum WebViewBufferFiltering {

    static func filterConsole(
        _ entries: [ConsoleLogEntry],
        level: String?,
        pattern: String?,
        limit: Int
    ) -> [ConsoleLogEntry] {
        var result = entries
        if let level {
            result = result.filter { $0.level == level }
        }
        if let pattern, let regex = try? NSRegularExpression(pattern: pattern) {
            result = result.filter { entry in
                let range = NSRange(entry.message.startIndex..., in: entry.message)
                return regex.firstMatch(in: entry.message, range: range) != nil
            }
        }
        if result.count > limit {
            result = Array(result.suffix(limit))
        }
        return result
    }

    static func serializeConsole(_ entries: [ConsoleLogEntry]) -> [[String: Any]] {
        let formatter = ISO8601DateFormatter()
        formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return entries.map { entry in
            [
                "level": entry.level,
                "message": entry.message,
                "timestamp": formatter.string(from: entry.timestamp),
            ]
        }
    }
}

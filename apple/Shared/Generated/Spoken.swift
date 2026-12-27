// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts swift`.

import Foundation

/// The phrases of the voice, one function per key of ../assets/texts/source/spoken.<lang>.arb that reaches an
/// Apple platform (assets/texts/README.md, «The voice»). Each says its phrase in the voice's language, read from
/// the table the build puts into the bundle, spoken.json, through SpokenTable: a language without the phrase, or
/// a code that is not a language of the voice, already has its fallback there.
nonisolated public enum Spoken {
    /// Compacting session.
    public static func compactingSession(language: String) -> String {
        SpokenTable.shared.text("spoken_compacting_session", language: language)
    }

    /// Message not sent.
    public static func messageNotSent(language: String) -> String {
        SpokenTable.shared.text("spoken_message_not_sent", language: language)
    }

    /// I need permission to run.
    public static func permissionBash(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_bash", language: language)
    }

    /// I need permission to run: {detail}.
    public static func permissionBashDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_bash_detail", language: language, arguments: ["detail": detail])
    }

    /// I need permission to edit.
    public static func permissionEdit(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_edit", language: language)
    }

    /// I need permission to edit {detail}.
    public static func permissionEditDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_edit_detail", language: language, arguments: ["detail": detail])
    }

    /// I need permission to search files.
    public static func permissionGlob(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_glob", language: language)
    }

    /// I need permission to search files with {detail}.
    public static func permissionGlobDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_glob_detail", language: language, arguments: ["detail": detail])
    }

    /// I need permission to search content.
    public static func permissionGrep(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_grep", language: language)
    }

    /// I need permission to search content: {detail}.
    public static func permissionGrepDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_grep_detail", language: language, arguments: ["detail": detail])
    }

    /// I didn't understand. {options}
    public static func permissionNotUnderstood(options: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_not_understood", language: language, arguments: ["options": options])
    }

    /// Say: allow or cancel.
    public static func permissionOptions(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_options", language: language)
    }

    /// Say: allow, cancel, or always.
    public static func permissionOptionsAlways(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_options_always", language: language)
    }

    /// I need permission for {tool}.
    public static func permissionOther(tool: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_other", language: language, arguments: ["tool": tool])
    }

    /// I need permission for {tool}: {detail}.
    public static func permissionOtherDetail(tool: String, detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_other_detail", language: language, arguments: ["tool": tool, "detail": detail])
    }

    /// I need permission to read.
    public static func permissionRead(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_read", language: language)
    }

    /// I need permission to read {detail}.
    public static func permissionReadDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_read_detail", language: language, arguments: ["detail": detail])
    }

    /// I need permission to run a task.
    public static func permissionTask(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_task", language: language)
    }

    /// I need permission to access a website.
    public static func permissionWebfetch(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_webfetch", language: language)
    }

    /// I need permission to access {detail}.
    public static func permissionWebfetchDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_webfetch_detail", language: language, arguments: ["detail": detail])
    }

    /// I need permission to search the web.
    public static func permissionWebsearch(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_websearch", language: language)
    }

    /// I need permission to search the web: {detail}.
    public static func permissionWebsearchDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_websearch_detail", language: language, arguments: ["detail": detail])
    }

    /// I need permission to write.
    public static func permissionWrite(language: String) -> String {
        SpokenTable.shared.text("spoken_permission_write", language: language)
    }

    /// I need permission to write {detail}.
    public static func permissionWriteDetail(detail: String, language: String) -> String {
        SpokenTable.shared.text("spoken_permission_write_detail", language: language, arguments: ["detail": detail])
    }

    /// Speak now
    public static func speakNow(language: String) -> String {
        SpokenTable.shared.text("spoken_speak_now", language: language)
    }

    /// Hello, this is a voice test in English.
    public static func testPhrase(language: String) -> String {
        SpokenTable.shared.text("spoken_test_phrase", language: language)
    }

    /// You said: {text}
    public static func testResponse(text: String, language: String) -> String {
        SpokenTable.shared.text("spoken_test_response", language: language, arguments: ["text": text])
    }
}

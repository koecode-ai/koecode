// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared locale resolution for SpeechTranscriber.
// Used by SharedAudioCapture (streaming) and SharedASRService (batch).

import AVFoundation
import Foundation
import Speech
import os

/// Why this device cannot recognize what the person says, in words for them.
enum SpeechRecognitionProblem: Error, LocalizedError {
    case notAvailable
    case languageUnsupported(Locale)
    case modelNotDownloaded(Locale)

    var errorDescription: String? {
        switch self {
        case .notAvailable: L10n.voiceNotAvailable
        case .languageUnsupported(let locale): L10n.voiceLanguageUnsupported(language: Self.name(of: locale))
        case .modelNotDownloaded(let locale): L10n.voiceLanguageNotDownloaded(language: Self.name(of: locale))
        }
    }

    private static func name(of locale: Locale) -> String {
        let code = locale.language.languageCode?.identifier ?? locale.identifier
        return Locale.current.localizedString(forLanguageCode: code) ?? code
    }
}

/// What `SharedASRService` asks of the system; the tests give their own.
@MainActor
struct SpeechSystem {
    /// The permission SFSpeechRecognizer needs, asked to the person the first time.
    var authorize: () async -> Bool
    var transcriberLocale: (String?) async throws -> Locale
    var installModel: (Locale) async throws -> Void
    var fallback: (Locale) -> (any OnDeviceSpeechRecognizer)?

    static let live = SpeechSystem(
        authorize: {
            await withCheckedContinuation { continuation in
                SFSpeechRecognizer.requestAuthorization { continuation.resume(returning: $0 == .authorized) }
            }
        },
        transcriberLocale: { try await SpeechLocaleResolver.resolve(userLanguage: $0) },
        installModel: { try await SpeechLocaleResolver.ensureModelInstalled(for: $0) },
        fallback: { SFSpeechRecognizer(locale: $0) })
}

@MainActor
protocol OnDeviceSpeechRecognizer {
    var locale: Locale { get }
    var isAvailable: Bool { get }
    var supportsOnDeviceRecognition: Bool { get }
    func text(of request: SFSpeechRecognitionRequest) async throws -> String?
}

extension SFSpeechRecognizer: OnDeviceSpeechRecognizer {
    func text(of request: SFSpeechRecognitionRequest) async throws -> String? {
        try await withCheckedThrowingContinuation { continuation in
            recognitionTask(with: request) { result, error in
                if let error {
                    continuation.resume(throwing: error)
                } else if let result, result.isFinal {
                    let text = result.bestTranscription.formattedString
                        .trimmingCharacters(in: .whitespacesAndNewlines)
                    continuation.resume(returning: text.isEmpty ? nil : text)
                }
            }
        }
    }
}

/// Resolves the best available locale for SpeechTranscriber.
/// Priority: user's configured language (cloud.ttsLanguage) > Locale.current
enum SpeechLocaleResolver {

    /// Checks if SpeechTranscriber is available on this device
    static var isAvailable: Bool {
        get async { SpeechTranscriber.isAvailable }
    }

    /// The locale to recognize for the user's language; with no region of its own, the system's when it is the same
    /// language.
    static func wanted(_ userLanguage: String?) -> Locale {
        guard let userLanguage else { return .current }
        let wanted = Locale(identifier: userLanguage)
        let isSystems = wanted.region == nil && wanted.language.languageCode == Locale.current.language.languageCode
        return isSystems ? .current : wanted
    }

    /// Resolves the best available locale for SpeechTranscriber
    /// - Parameter userLanguage: User's configured language (e.g. "es", "en"), or nil for system default
    /// - Returns: Validated locale supported by SpeechTranscriber
    /// - Throws: `SpeechRecognitionProblem` if the device doesn't support SpeechTranscriber, or it the language
    static func resolve(userLanguage: String? = nil) async throws -> Locale {
        guard SpeechTranscriber.isAvailable else {
            Logger.audioCapture.error("SpeechTranscriber not available on this device")
            throw SpeechRecognitionProblem.notAvailable
        }

        let supportedLocales = await SpeechTranscriber.supportedLocales
        let supportedBCP47 = Set(supportedLocales.map { $0.identifier(.bcp47) })
        Logger.audioCapture.debug("Supported speech locales: \(supportedBCP47)")

        let baseLocale = userLanguage.map { Locale(identifier: $0) } ?? Locale.current
        let langCode = baseLocale.language.languageCode?.identifier ?? "en"

        if let userLanguage {
            Logger.audioCapture.info("User configured language: \(userLanguage, privacy: .public)")
        }

        // 1. Exact match (e.g., es-ES)
        if supportedBCP47.contains(baseLocale.identifier(.bcp47)) {
            Logger.audioCapture.info("Speech locale: \(baseLocale.identifier(.bcp47), privacy: .public)")
            return baseLocale
        }

        // 2. Language-only (e.g., es)
        let langLocale = Locale(identifier: langCode)
        if supportedBCP47.contains(langLocale.identifier(.bcp47)) {
            Logger.audioCapture.info("Speech locale (language only): \(langCode, privacy: .public)")
            return langLocale
        }

        // 3. System locale's region (e.g., user config is "es" but system is es_ES → prefer es-ES)
        let systemLocale = Locale.current
        if systemLocale.language.languageCode?.identifier == langCode,
           supportedBCP47.contains(systemLocale.identifier(.bcp47)) {
            Logger.audioCapture.info("Speech locale (system region): \(systemLocale.identifier(.bcp47), privacy: .public)")
            return systemLocale
        }

        // 4. Any regional variant (e.g., es-MX for es)
        if let match = supportedLocales.first(where: {
            $0.language.languageCode?.identifier == langCode
        }) {
            Logger.audioCapture.info("Speech locale (variant): \(match.identifier(.bcp47), privacy: .public)")
            return match
        }

        Logger.audioCapture.warning("No speech locale for '\(langCode, privacy: .public)'")
        throw SpeechRecognitionProblem.languageUnsupported(baseLocale)
    }

    // MARK: - Unified Languages (TTS ∩ ASR)

    /// Cached intersection of TTS and ASR supported languages
    @MainActor private static var _unifiedLanguages: [(code: String, name: String)]?

    /// Languages supported by both TTS and ASR.
    /// Computed once and cached for the lifetime of the app.
    @MainActor static func unifiedLanguages() async -> [(code: String, name: String)] {
        if let cached = _unifiedLanguages { return cached }

        // Get ASR language codes (2-letter)
        var asrLanguageCodes = Set<String>()
        if SpeechTranscriber.isAvailable {
            let supported = await SpeechTranscriber.supportedLocales
            asrLanguageCodes = Set(supported.compactMap { $0.language.languageCode?.identifier })
        }

        // TTS languages from AVSpeechSynthesisVoice
        let ttsLanguages = ttsAvailableLanguages()

        let unified: [(code: String, name: String)]
        if asrLanguageCodes.isEmpty {
            // Fallback: if ASR unavailable, show all TTS languages
            unified = ttsLanguages
        } else {
            unified = ttsLanguages.filter { asrLanguageCodes.contains($0.code) }
        }

        Logger.audioCapture.info("Unified languages: \(unified.map(\.code))")
        _unifiedLanguages = unified
        return unified
    }

    /// Synchronous access to cached unified languages. Returns nil if not yet computed.
    @MainActor static var cachedUnifiedLanguages: [(code: String, name: String)]? {
        _unifiedLanguages
    }

    /// Available TTS languages derived from system voices (sorted by localized name)
    private static func ttsAvailableLanguages() -> [(code: String, name: String)] {
        let voices = AVSpeechSynthesisVoice.speechVoices()
        var seen = Set<String>()
        var languages: [(code: String, name: String)] = []
        for voice in voices {
            let langBase = String(voice.language.prefix(2))
            guard !seen.contains(langBase) else { continue }
            seen.insert(langBase)
            let name = Locale.current.localizedString(forLanguageCode: langBase)?.capitalized ?? langBase.uppercased()
            languages.append((code: langBase, name: name))
        }
        return languages.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }

    // MARK: - Model Installation

    /// Ensures the speech model is installed for the given locale, downloading if needed
    /// - Throws: `SpeechRecognitionProblem.modelNotDownloaded`; the download can be tried again.
    static func ensureModelInstalled(for locale: Locale) async throws {
        let installedLocales = await SpeechTranscriber.installedLocales
        let installedBCP47 = Set(installedLocales.map { $0.identifier(.bcp47) })
        Logger.audioCapture.debug("Installed locales: \(installedBCP47)")

        guard !installedBCP47.contains(locale.identifier(.bcp47)) else { return }

        Logger.audioCapture.info("Downloading speech model for \(locale.identifier, privacy: .public)...")
        let transcriber = SpeechTranscriber(locale: locale, preset: .transcription)
        do {
            if let downloader = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
                try await downloader.downloadAndInstall()
            }
        } catch {
            Logger.audioCapture.error("Speech model not downloaded: \(error, privacy: .public)")
            throw SpeechRecognitionProblem.modelNotDownloaded(locale)
        }
        Logger.audioCapture.info("Speech model downloaded")
    }
}

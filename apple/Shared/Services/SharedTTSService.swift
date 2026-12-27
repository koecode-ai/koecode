// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Unified TTS service for iOS and macOS
// Uses Apple TTS (AVSpeechSynthesizer) and plays through AVAudioPlayerNode

import Foundation
import AVFoundation
import Combine
import os

@MainActor
protocol ConversationLanguage: AnyObject {
    var ttsLanguage: String? { get set }
}

extension CloudSettingsService: ConversationLanguage {}

/// Text-to-speech for iOS and macOS. Plays through the AVAudioEngine of `SharedAudioCapture`.
@MainActor
@Observable
public class SharedTTSService {
    // MARK: - Dependencies

    /// Plays the synthesized speech.
    @ObservationIgnored
    public weak var audioCapture: (any SpeechOutput)?

    /// For observers that use Combine (ActionDispatcher).
    @ObservationIgnored
    private let isSpeakingSubject = PassthroughSubject<Bool, Never>()

    // MARK: - Observable State

    public var isLoading = false
    public var loadingProgress: String = ""
    public var errorMessage: String?
    public private(set) var isSpeaking = false {
        didSet {
            if isSpeaking != oldValue {
                isSpeakingSubject.send(isSpeaking)
            }
        }
    }

    /// Whether everything spoken since `isSpeaking` became true sounded to its end. Set before it becomes false.
    @ObservationIgnored
    private(set) var playedToTheEnd = false

    private let cloud: any ConversationLanguage

    // MARK: - Settings

    private let defaults: UserDefaults
    private var voices: [String: String] {
        didSet { defaults.set(voices, forKey: "tts_voices_by_language") }
    }

    public var selectedVoice: String {
        get { voices[selectedLanguage] ?? "system-default-\(selectedLanguage)" }
        set { voices[selectedLanguage] = newValue }
    }

    public var koeVoice: String {
        get { voices["koe.\(selectedLanguage)"] ?? "" }
        set { voices["koe.\(selectedLanguage)"] = newValue }
    }

    public var voiceSpeed: Float {
        didSet { defaults.set(voiceSpeed, forKey: "tts_voice_speed") }
    }

    public var selectedLanguage: String {
        get {
            return cloud.ttsLanguage ?? defaultLanguage
        }
        set { cloud.ttsLanguage = newValue }
    }

    private var defaultLanguage: String {
        let systemLanguage = Locale.current.language.languageCode?.identifier ?? "en"
        let available = Self.availableLanguages
        if available.contains(where: { $0.code == systemLanguage }) {
            return systemLanguage
        }
        return "en"
    }

    // MARK: - Available Options

    /// Whether the system's voices are loaded: `speechVoices()` is slow.
    public var isVoicesReady: Bool = false

    /// Loads the system's voices off the main thread. Call it from the view's `.task`.
    public func warmUpVoices() async {
        guard !isVoicesReady else { return }
        await Task.detached {
            _ = Self.availableLanguages
        }.value
        _ = provider.availableVoices
        isVoicesReady = true
    }

    /// The languages of the voices installed on the device.
    public nonisolated static let availableLanguages: [(code: String, name: String)] = {
        let voices = AVSpeechSynthesisVoice.speechVoices()
        var seen = Set<String>()
        var languages: [(code: String, name: String)] = []

        for voice in voices {
            let langBase = String(voice.language.prefix(2))
            guard !seen.contains(langBase) else { continue }
            seen.insert(langBase)

            let name = Locale.current.localizedString(forLanguageCode: langBase)?.capitalized
                ?? langBase.uppercased()
            languages.append((code: langBase, name: name))
        }

        return languages.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }()

    // MARK: - Provider

    private let provider: any TTSProvider

    /// The available voices in the selected language.
    public var currentAvailableVoices: [TTSVoice] {
        let language = selectedLanguage
        return provider.availableVoices.filter { $0.language == language }
    }

    // MARK: - Callbacks

    /// `speak()` dropped the text without any audio (empty once sanitized). The FSM would
    /// otherwise wait for a start and an end that never come.
    @ObservationIgnored
    public var onSpeakSkipped: (() -> Void)?

    // MARK: - Speech Queue

    private var speechQueue: [(text: String, asKoe: Bool)] = []
    private var currentSpeechTask: Task<Void, Never>?

    /// `stop()` increments it, so what an old task still reports (a cancelled synthesis, a dropped
    /// playback) does not touch the state of a later `speak()`.
    private var speechGeneration = 0

    // MARK: - Initialization

    public convenience init(provider: (any TTSProvider)? = nil) {
        self.init(provider: provider, defaults: .standard, cloud: CloudSettingsService.shared)
    }

    init(provider: (any TTSProvider)? = nil, defaults: UserDefaults,
         cloud: any ConversationLanguage) {
        self.cloud = cloud
        self.provider = provider ?? AppleTTSProvider()
        self.defaults = defaults
        self.voices = defaults.dictionary(forKey: "tts_voices_by_language") as? [String: String] ?? [:]

        // Each device has its own speed.
        let savedSpeed = defaults.float(forKey: "tts_voice_speed")
        self.voiceSpeed = savedSpeed != 0 ? savedSpeed : 1.0

        // Older versions kept a single voice: give it to the language it speaks.
        for (key, prefix) in [("tts_selected_voice", ""), ("tts_koe_voice", "koe.")] {
            guard let id = defaults.string(forKey: key) else { continue }
            if !id.isEmpty {
                let language = id.hasPrefix("system-default-") && id != "system-default-auto"
                    ? String(id.dropFirst("system-default-".count))
                    : AVSpeechSynthesisVoice(identifier: id).map { String($0.language.prefix(2)) } ?? selectedLanguage
                if voices[prefix + language] == nil {
                    voices[prefix + language] = id
                    defaults.set(voices, forKey: "tts_voices_by_language")
                }
            }
            defaults.removeObject(forKey: key)
        }

        // An audio interruption stops the speech (iOS only).
        #if os(iOS)
        NotificationCenter.default.addObserver(
            forName: AVAudioSession.interruptionNotification,
            object: nil,
            queue: .main
        ) { [weak self] notification in
            guard let typeValue = notification.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt,
                  AVAudioSession.InterruptionType(rawValue: typeValue) == .began else { return }
            Task { @MainActor [weak self] in
                guard let self = self, self.isSpeaking else { return }
                Logger.tts.debug("Audio interruption began, stopping TTS")
                self.stop()
            }
        }
        #endif
    }

    // MARK: - Debug capture

    /// The TTS queue in the FSM debug capture (`fsm: "tts"`): the voice FSM
    /// only sees the first utterance start and the queue running dry.
    private func trace(_ event: @autoclosure () -> String, to: @autoclosure () -> String = "", effects: @autoclosure () -> [String] = []) {
        ViewDebugRelay.emit(
            fsm: "tts",
            from: self.isSpeaking ? "speaking(q=\(self.speechQueue.count))" : "idle(q=\(self.speechQueue.count))",
            event: event(),
            to: to(),
            effects: effects()
        )
    }

    /// The callers of `stop()`, for the debug capture.
    private static func callers() -> [String] {
        Thread.callStackSymbols.dropFirst(2).prefix(4).map { line in
            line.split(separator: " ", omittingEmptySubsequences: true).dropFirst(3).prefix(1).joined()
        }
    }

    // MARK: - Speech

    public func speak(_ text: String) {
        speak(text, asKoe: false)
    }

    /// `asKoe` speaks with Koe's voice when the user chose one.
    public func speak(_ text: String, asKoe: Bool) {
        let sanitizedText = MarkdownSanitizer.stripTagsForSpeech(text)
        let trimmedText = sanitizedText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmedText.isEmpty else {
            Logger.tts.debug("Empty text, skipping")
            notifySpeakSkipped()
            return
        }

        let isActuallyPlaying = audioCapture?.isTTSPlaying ?? false

        let textPreview = String(trimmedText.prefix(40))
        Logger.tts.debug("speak() called, isSpeaking=\(self.isSpeaking), isActuallyPlaying=\(isActuallyPlaying), queueSize=\(self.speechQueue.count), text=\(textPreview)...")

        // Queue while it synthesizes too (isSpeaking true, isTTSPlaying still false): the provider
        // handles one synthesis at a time.
        if isActuallyPlaying || isSpeaking {
            Logger.tts.debug("Speech in progress, queueing text")
            speechQueue.append((trimmedText, asKoe))
            trace("speak(\(trimmedText.count)ch)", to: "queued")
        } else {
            trace("speak(\(trimmedText.count)ch)", to: "start")
            Logger.tts.debug("Starting new speech, setting isSpeaking=true")
            playedToTheEnd = true
            isSpeaking = true
            let generation = speechGeneration
            currentSpeechTask = Task {
                await synthesizeAndPlay(trimmedText, asKoe: asKoe, generation: generation)
            }
        }
    }

    public func stop() {
        trace("stop", effects: Self.callers())
        speechGeneration += 1
        currentSpeechTask?.cancel()
        currentSpeechTask = nil
        // Cancelling the Task neither stops AVSpeechSynthesizer nor resumes its continuation.
        provider.cancelSynthesis()
        audioCapture?.stopTTSPlayback()
        speechQueue.removeAll()
        playedToTheEnd = false
        isSpeaking = false
    }

    /// Tells that `speak()` dropped the text, on the next pass of the run loop: the FSM may be running
    /// its effects and must not be re-entered.
    private func notifySpeakSkipped() {
        Task { @MainActor [weak self] in
            self?.onSpeakSkipped?()
        }
    }

    // MARK: - State Properties

    public var isReady: Bool {
        !isLoading && errorMessage == nil
    }

    public var isTtsAvailable: Bool {
        provider.isAvailable
    }

    public var hasPendingTTS: Bool {
        isSpeaking || !speechQueue.isEmpty
    }

    // MARK: - Warmup

    /// Synthesizes a word so the first real one starts sooner.
    public func warmup() async {
        Logger.tts.debug("Warming up TTS...")

        guard provider.isAvailable else {
            Logger.tts.debug("Provider not available for warmup")
            return
        }

        let warmupText = selectedLanguage == "es" ? "hola" : "hello"
        do {
            _ = try await provider.synthesize(text: warmupText, voice: selectedVoice, speed: voiceSpeed)
            Logger.tts.debug("TTS warmup complete")
        } catch {
            Logger.tts.error("TTS warmup failed: \(error, privacy: .public)")
        }
    }

    // MARK: - Private Methods

    private func synthesizeAndPlay(_ text: String, asKoe: Bool, generation: Int) async {
        let speakPreview = String(text.prefix(50))
        Logger.tts.debug("Speaking: \(speakPreview)...")

        guard provider.isAvailable else {
            Logger.tts.debug("Provider not available")
            await processNextInQueue(generation: generation, played: false)
            return
        }

        do {
            let voiceToUse = voice(for: text, asKoe: asKoe)

            let buffer = try await provider.synthesize(
                text: text,
                voice: voiceToUse,
                speed: voiceSpeed
            )

            guard !Task.isCancelled, generation == speechGeneration else {
                Logger.tts.debug("Speech cancelled during synthesis, skipping playback")
                return
            }

            trace("play(\(text.count)ch, \(String(format: "%.1f", Double(buffer.frameLength) / max(buffer.format.sampleRate, 1)))s)")
            await playBuffer(buffer, generation: generation)

        } catch {
            Logger.tts.error("TTS error: \(error, privacy: .public)")
            await processNextInQueue(generation: generation, played: false)
        }
    }

    private func playBuffer(_ buffer: AVAudioPCMBuffer, generation: Int) async {
        guard let audioCapture = audioCapture else {
            Logger.tts.error("playBuffer: no audioCapture reference")
            await processNextInQueue(generation: generation, played: false)
            return
        }

        Logger.tts.debug("Playing TTS via AVAudioPlayerNode, frames: \(buffer.frameLength)")

        audioCapture.playSpeech(buffer) { [weak self] played in
            Logger.tts.debug("TTS playback finished")
            Task { @MainActor in
                self?.trace("played", effects: generation == self?.speechGeneration ? [] : ["stale"])
                await self?.processNextInQueue(generation: generation, played: played)
            }
        }
    }

    /// `played`: the one before it sounded to its end.
    private func processNextInQueue(generation: Int, played: Bool) async {
        // After a stop(), a late completion must not advance the queue nor clear isSpeaking.
        guard generation == speechGeneration else {
            Logger.tts.debug("processNextInQueue: stale generation, ignoring")
            return
        }
        if !played { playedToTheEnd = false }
        Logger.tts.debug("processNextInQueue called, queue size: \(self.speechQueue.count)")
        if !speechQueue.isEmpty {
            let next = speechQueue.removeFirst()
            trace("dequeue(\(next.text.count)ch)")
            await synthesizeAndPlay(next.text, asKoe: next.asKoe, generation: generation)
        } else {
            Logger.tts.debug("Setting isSpeaking = false")
            isSpeaking = false
        }
    }

    /// The voice for the text: Koe's, the chosen one, or the system's for the text's language.
    func voice(for text: String, asKoe: Bool) -> String {
        if asKoe, !koeVoice.isEmpty {
            return koeVoice
        }
        if selectedVoice == "system-default-auto" {
            let langCode = String(LocaleHelper.languageCodeForText(text).prefix(2))
            return "system-default-\(langCode)"
        }
        return selectedVoice
    }
}

// MARK: - TTSServiceProtocol Conformance

extension SharedTTSService: TTSServiceProtocol {
    public var isSpeakingPublisher: AnyPublisher<Bool, Never> {
        isSpeakingSubject.eraseToAnyPublisher()
    }
}

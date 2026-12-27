// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared speech recognition (ASR) service
// Uses Apple SpeechTranscriber (iOS 26+ / macOS 26+) for transcription
// with SFSpeechRecognizer as a fallback on devices without support, always on the device

import Foundation
import Combine
import Speech
@preconcurrency import AVFoundation
import os

/// Speech recognition of recorded audio. It does not capture the audio.
@MainActor
@Observable
public class SharedASRService {
    // MARK: - Observable Properties

    public var isLoading = false
    public var loadingProgress = ""
    public var isTranscribing = false
    public var lastTranscription = ""
    public var errorMessage: String?
    public private(set) var isInitialized = false

    // MARK: - Private Properties

    /// Locale for speech recognition (device language)
    private var speechLocale: Locale

    /// SpeechTranscriber recognizes; without it, SFSpeechRecognizer.
    private(set) var usesSpeechTranscriber = false

    /// Why SpeechTranscriber does not recognize.
    @ObservationIgnored private var problem: SpeechRecognitionProblem?
    /// The download of SpeechTranscriber's model, tried again.
    @ObservationIgnored private(set) var modelRetry: Task<Void, Never>?
    @ObservationIgnored private let system: SpeechSystem

    // MARK: - Initialization

    public convenience init() { self.init(system: .live) }

    init(system: SpeechSystem) {
        self.system = system
        self.speechLocale = Locale.current
    }

    /// Prepares the speech model. SpeechTranscriber needs no speech recognition permission, only its fallback does.
    /// - Parameter userLanguage: User's preferred language code (e.g., "es", "en"), or nil for system default
    public func initialize(userLanguage: String? = nil) async {
        guard !isInitialized && !isLoading else { return }

        isLoading = true
        errorMessage = nil

        do {
            let startTime = CFAbsoluteTimeGetCurrent()

            loadingProgress = L10n.initializingVoiceRecognition

            // Resolve speech locale and download model if needed
            speechLocale = SpeechLocaleResolver.wanted(userLanguage)
            do {
                speechLocale = try await system.transcriberLocale(userLanguage)
                loadingProgress = L10n.downloadingVoiceModels
                try await system.installModel(speechLocale)
                problem = nil
                usesSpeechTranscriber = true
            } catch let reason as SpeechRecognitionProblem {
                problem = reason
                usesSpeechTranscriber = false
                // Without it on the device either, or without its permission, the person is told why. The system's
                // question says that the speech is sent to Apple: it is asked only when the fallback is to be used.
                _ = try onDeviceRecognizer()
                guard await system.authorize() else { throw reason }
                Logger.asr.info("SpeechTranscriber not available, using SFSpeechRecognizer on the device")
            }

            let totalTime = CFAbsoluteTimeGetCurrent() - startTime
            loadingProgress = ""
            isLoading = false
            isInitialized = true
            let totalTimeStr = String(format: "%.2f", totalTime)
            Logger.asr.info("ASR initialized in \(totalTimeStr, privacy: .public)s (speechTranscriber=\(self.usesSpeechTranscriber))")

        } catch {
            errorMessage = error.localizedDescription
            loadingProgress = ""
            isLoading = false
            Logger.asr.error("Error: \(error, privacy: .public)")
        }
    }

    // MARK: - Transcription

    /// Transcribes audio samples.
    /// - Parameter samples: Float32 audio, 16 kHz mono.
    /// - Parameter addPadding: Adds silence at the start, so short words are recognized better.
    /// - Returns: The text, or nil on an error.
    public func transcribe(_ samples: [Float], addPadding: Bool = false) async -> String? {
        guard isReady else {
            Logger.asr.error("ASR not initialized")
            return nil
        }

        guard !samples.isEmpty else {
            Logger.asr.debug("No audio to transcribe")
            return nil
        }

        isTranscribing = true
        errorMessage = nil
        defer { isTranscribing = false }

        var samplesToTranscribe = samples
        if addPadding {
            let paddingSamples = 32000 // 2 seconds at 16kHz
            let silence = [Float](repeating: 0.0, count: paddingSamples)
            samplesToTranscribe = silence + samples
            Logger.asr.debug("Added \(paddingSamples) samples of padding (2s)")
        }

        Logger.asr.debug("Transcribing \(samplesToTranscribe.count) samples...")

        do {
            let text: String?

            if usesSpeechTranscriber {
                text = try await transcribeWithSpeechTranscriber(samplesToTranscribe)
            } else {
                retryModel()
                text = try await transcribeWithSFSpeechRecognizer(samplesToTranscribe)
            }

            if let text, !text.isEmpty {
                lastTranscription = text
                Logger.asr.debug("Transcription: \(text)")
                return text
            } else {
                Logger.asr.debug("Empty transcription")
                return nil
            }
        } catch let problem as SpeechRecognitionProblem {
            Logger.asr.error("Not recognized on the device: \(String(reflecting: problem), privacy: .public)")
            errorMessage = problem.localizedDescription
            return nil
        } catch {
            Logger.asr.error("Transcription error: \(error, privacy: .public)")
            errorMessage = L10n.transcriptionError(detail: error.localizedDescription)
            return nil
        }
    }

    // MARK: - SpeechTranscriber (iOS 26+ / macOS 26+)

    private func transcribeWithSpeechTranscriber(_ samples: [Float]) async throws -> String? {
        guard let pcmBuffer = createPCMBuffer(from: samples) else {
            throw ASRError.bufferCreationFailed
        }

        // Write buffer to temporary file for batch transcription
        let tempURL = FileManager.default.temporaryDirectory
            .appendingPathComponent(UUID().uuidString + ".wav")
        defer { try? FileManager.default.removeItem(at: tempURL) }

        let outputFile = try AVAudioFile(forWriting: tempURL, settings: pcmBuffer.format.settings)
        try outputFile.write(from: pcmBuffer)
        let inputFile = try AVAudioFile(forReading: tempURL)

        let transcriber = SpeechTranscriber(locale: speechLocale, preset: .transcription)

        // Start collecting results BEFORE creating analyzer (WWDC pattern)
        // Results are emitted during analyzer processing; must be consumed concurrently
        async let transcription = transcriber.results.reduce("") { accumulated, result in
            accumulated + String(result.text.characters)
        }

        // Create analyzer from audio file - processes and finishes automatically
        let _ = try await SpeechAnalyzer(
            inputAudioFile: inputFile,
            modules: [transcriber],
            finishAfterFile: true
        )

        let finalText = try await transcription
        return finalText.isEmpty ? nil : finalText.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    // MARK: - SFSpeechRecognizer Fallback

    /// The fallback, only when it can recognize the person's language on the device: with a language it does not have
    /// it takes the keyboard's, and without the language's model it would send the audio to Apple.
    private func onDeviceRecognizer() throws -> any OnDeviceSpeechRecognizer {
        guard let recognizer = system.fallback(speechLocale),
              recognizer.locale.language.languageCode == speechLocale.language.languageCode,
              recognizer.supportsOnDeviceRecognition else { throw problem ?? .languageUnsupported(speechLocale) }
        return recognizer
    }

    /// The model that could not be downloaded is tried again without making the person wait; once it is here,
    /// SpeechTranscriber recognizes what they say next.
    private func retryModel() {
        guard modelRetry == nil, case .modelNotDownloaded(let locale) = problem else { return }
        modelRetry = Task { [weak self, system] in
            let installed = (try? await system.installModel(locale)) != nil
            guard let self else { return }
            modelRetry = nil
            // Voice may have been turned off, or on in another language, meanwhile.
            guard installed, isInitialized, speechLocale == locale else { return }
            problem = nil
            usesSpeechTranscriber = true
        }
    }

    private func transcribeWithSFSpeechRecognizer(_ samples: [Float]) async throws -> String? {
        guard let pcmBuffer = createPCMBuffer(from: samples) else {
            throw ASRError.bufferCreationFailed
        }

        let recognizer = try onDeviceRecognizer()
        guard recognizer.isAvailable else { throw SpeechRecognitionProblem.notAvailable }

        let request = SFSpeechAudioBufferRecognitionRequest()
        // Honored only with `supportsOnDeviceRecognition`, checked above.
        request.requiresOnDeviceRecognition = true
        request.shouldReportPartialResults = false
        request.append(pcmBuffer)
        request.endAudio()

        return try await recognizer.text(of: request)
    }

    // MARK: - Audio Buffer Helpers

    /// Converts Float32 samples at 16kHz mono to AVAudioPCMBuffer
    private func createPCMBuffer(from samples: [Float]) -> AVAudioPCMBuffer? {
        guard let format = AVAudioFormat(
            commonFormat: .pcmFormatFloat32,
            sampleRate: 16000,
            channels: 1,
            interleaved: false
        ) else { return nil }

        let frameCount = AVAudioFrameCount(samples.count)
        guard let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frameCount) else { return nil }
        buffer.frameLength = frameCount

        guard let channelData = buffer.floatChannelData?[0] else { return nil }
        samples.withUnsafeBufferPointer { src in
            channelData.update(from: src.baseAddress!, count: samples.count)
        }

        return buffer
    }

    // MARK: - Properties

    public var isReady: Bool {
        isInitialized && !isLoading
    }

    /// Frees the recognizer. With SpeechTranscriber there is little to free: it recognizes out of
    /// process.
    public func unload() {
        lastTranscription = ""
        isInitialized = false
        Logger.asr.info("ASR resources released")
    }
}

// MARK: - Errors

private enum ASRError: Error, LocalizedError {
    case bufferCreationFailed

    var errorDescription: String? {
        switch self {
        case .bufferCreationFailed:
            return "Failed to create audio buffer"
        }
    }
}

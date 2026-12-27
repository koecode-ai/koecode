// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// TTS provider using Apple's native system (AVSpeechSynthesizer)
// Returns Float32 AVAudioPCMBuffer directly, with no intermediate WAV step.

import Foundation
import AVFoundation

/// Text-to-speech with the system's own voices (AVSpeechSynthesizer): no models to download.
public class AppleTTSProvider: NSObject, TTSProvider, AVSpeechSynthesizerDelegate {
    private nonisolated(unsafe) let synthesizer = AVSpeechSynthesizer()
    /// The Float32 samples received from the synthesizer so far.
    private var floatSamples: [Float] = []
    private var sampleRate: Double = 22050
    private var completion: ((Result<AVAudioPCMBuffer, Error>) -> Void)?
    /// The utterance being synthesized. The delegate's callbacks compare against it: a late
    /// didFinish or didCancel of an earlier synthesis must not resume this one's continuation.
    private var currentUtterance: AVSpeechUtterance?

    public let id = "apple"
    public let displayName = L10n.ttsProviderApple

    public var isAvailable: Bool { true }

    /// Cached: speechVoices() is slow and does not change while the app runs.
    private var _cachedVoices: [TTSVoice]?
    private let cacheLock = NSLock()

    public var availableVoices: [TTSVoice] {
        cacheLock.lock()
        defer { cacheLock.unlock() }
        if let cached = _cachedVoices { return cached }
        let voices = buildVoiceList()
        _cachedVoices = voices
        return voices
    }

    private func buildVoiceList() -> [TTSVoice] {
        let allVoices = AVSpeechSynthesisVoice.speechVoices()

        // Languages with several regions (es-ES and es-MX give "es" two).
        var regionsPerLanguage: [String: Set<String>] = [:]
        for voice in allVoices {
            let langBase = String(voice.language.prefix(2))
            regionsPerLanguage[langBase, default: []].insert(voice.language)
        }

        // By quality: premium, enhanced, default.
        let sortedVoices = allVoices.sorted { a, b in
            qualityOrder(a.quality) > qualityOrder(b.quality)
        }

        var voices: [TTSVoice] = []
        var languagesSeen = Set<String>()
        var voiceIdsSeen = Set<String>()

        for voice in sortedVoices {
            let langBase = String(voice.language.prefix(2))

            // Each language starts with the system's default voice.
            if !languagesSeen.contains(langBase) {
                languagesSeen.insert(langBase)
                voices.append(TTSVoice(
                    id: "system-default-\(langBase)",
                    name: L10n.voiceDefault,
                    language: langBase,
                    provider: id
                ))
            }

            guard !voiceIdsSeen.contains(voice.identifier) else { continue }
            voiceIdsSeen.insert(voice.identifier)

            // Tell the regions of a language apart (Spain, Mexico).
            let hasMultipleRegions = (regionsPerLanguage[langBase]?.count ?? 0) > 1
            let displayName: String
            if hasMultipleRegions,
               let regionCode = Locale(identifier: voice.language).region?.identifier,
               let regionName = Locale.current.localizedString(forRegionCode: regionCode) {
                displayName = "\(voice.name) (\(regionName))"
            } else {
                displayName = voice.name
            }

            voices.append(TTSVoice(
                id: voice.identifier,
                name: displayName,
                language: langBase,
                provider: id
            ))
        }

        return voices
    }

    private func qualityOrder(_ quality: AVSpeechSynthesisVoiceQuality) -> Int {
        switch quality {
        case .premium: return 3
        case .enhanced: return 2
        default: return 1
        }
    }

    public override init() {
        super.init()
        synthesizer.delegate = self
    }

    /// Cancels the synthesis in course. The didCancel that follows resumes the pending continuation
    /// with a failure; cancelling the Task that waits in synthesize() alone would leave it suspended.
    public func cancelSynthesis() {
        synthesizer.stopSpeaking(at: .immediate)
    }

    public func synthesize(text: String, voice: String, speed: Float) async throws -> AVAudioPCMBuffer {
        return try await withCheckedThrowingContinuation { continuation in
            // The caller serializes its requests, but never leave an earlier continuation suspended.
            if let previous = self.completion {
                self.completion = nil
                previous(.failure(TTSError.synthesisError("Superseded by a new synthesis")))
            }

            floatSamples = []
            sampleRate = 22050

            let utterance = AVSpeechUtterance(string: text)

            if voice.starts(with: "system-default-") {
                let langCode = String(voice.dropFirst("system-default-".count))
                utterance.voice = AVSpeechSynthesisVoice(language: langCode)
            } else {
                utterance.voice = AVSpeechSynthesisVoice(identifier: voice)
            }

            // The rate goes from 0.0 to 1.0, with 0.5 as the default.
            utterance.rate = AVSpeechUtteranceDefaultSpeechRate * speed

            self.currentUtterance = utterance
            self.completion = { result in
                continuation.resume(with: result)
            }

            synthesizer.write(utterance) { [weak self] buffer in
                guard let self = self else { return }

                guard let pcmBuffer = buffer as? AVAudioPCMBuffer,
                      let floatData = pcmBuffer.floatChannelData else {
                    return
                }

                // The synthesizer decides the sample rate.
                if self.floatSamples.isEmpty {
                    self.sampleRate = pcmBuffer.format.sampleRate
                }

                let frameCount = Int(pcmBuffer.frameLength)
                if frameCount > 0 {
                    let channelData = floatData[0]
                    let samples = UnsafeBufferPointer(start: channelData, count: frameCount)
                    self.floatSamples.append(contentsOf: samples)
                }
            }
        }
    }

    // MARK: - AVSpeechSynthesizerDelegate

    public func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer, didFinish utterance: AVSpeechUtterance) {
        // A callback of a synthesis already replaced.
        guard utterance === currentUtterance else { return }
        currentUtterance = nil

        guard !floatSamples.isEmpty else {
            completion?(.failure(TTSError.synthesisError("No audio data produced")))
            completion = nil
            return
        }

        guard let format = AVAudioFormat(
            commonFormat: .pcmFormatFloat32,
            sampleRate: sampleRate,
            channels: 1,
            interleaved: false
        ) else {
            completion?(.failure(TTSError.synthesisError("Could not create audio format")))
            completion = nil
            return
        }

        let frameCount = AVAudioFrameCount(floatSamples.count)
        guard let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: frameCount) else {
            completion?(.failure(TTSError.synthesisError("Could not create audio buffer")))
            completion = nil
            return
        }
        buffer.frameLength = frameCount

        floatSamples.withUnsafeBufferPointer { src in
            buffer.floatChannelData![0].update(from: src.baseAddress!, count: floatSamples.count)
        }

        completion?(.success(buffer))
        completion = nil
    }

    public func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer, didCancel utterance: AVSpeechUtterance) {
        // A late cancellation of an utterance already replaced.
        guard utterance === currentUtterance else { return }
        currentUtterance = nil
        completion?(.failure(TTSError.synthesisError("Speech cancelled")))
        completion = nil
    }
}

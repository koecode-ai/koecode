// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared protocol for Text-to-Speech providers

import Foundation
import AVFoundation

/// A text-to-speech engine.
public protocol TTSProvider {
    var id: String { get }

    var displayName: String { get }

    /// Whether it can speak now (its models are loaded, for one that has them).
    var isAvailable: Bool { get }

    var availableVoices: [TTSVoice] { get }

    /// Synthesizes the text.
    /// - Parameters:
    ///   - text: The text to say.
    ///   - voice: The voice's id.
    ///   - speed: The speaking rate (1.0 is normal).
    /// - Returns: The audio, as a Float32 buffer.
    func synthesize(text: String, voice: String, speed: Float) async throws -> AVAudioPCMBuffer

    /// Ends the synthesis in course, which throws.
    func cancelSynthesis()
}

/// Where the synthesized speech sounds: the app's audio engine (`SharedAudioCapture`).
@MainActor
public protocol SpeechOutput: AnyObject {
    var isTTSPlaying: Bool { get }
    /// `completion` tells whether it sounded to its end.
    func playSpeech(_ buffer: AVAudioPCMBuffer, completion: @escaping @Sendable (Bool) -> Void)
    func stopTTSPlayback()
}

extension SharedAudioCapture: SpeechOutput {
    public func playSpeech(_ buffer: AVAudioPCMBuffer, completion: @escaping @Sendable (Bool) -> Void) {
        playTTSAudio(buffer, completion: completion)
    }
}

/// A voice a provider offers.
public struct TTSVoice: Identifiable, Hashable, Sendable {
    public let id: String
    public let name: String
    public let language: String
    public let provider: String

    public init(id: String, name: String, language: String, provider: String) {
        self.id = id
        self.name = name
        self.language = language
        self.provider = provider
    }

    public func hash(into hasher: inout Hasher) {
        hasher.combine(id)
        hasher.combine(provider)
    }

    public static func == (lhs: TTSVoice, rhs: TTSVoice) -> Bool {
        lhs.id == rhs.id && lhs.provider == rhs.provider
    }
}

public enum TTSError: Error, LocalizedError {
    case notAvailable
    case synthesisError(String)

    public var errorDescription: String? {
        switch self {
        case .notAvailable:
            return "TTS provider not available"
        case .synthesisError(let msg):
            return "Synthesis error: \(msg)"
        }
    }
}

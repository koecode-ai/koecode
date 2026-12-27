// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Central container of the services shared between iOS and macOS.
// All services are created here and passed by dependency injection.

import Foundation
import Combine

/// The services iOS and macOS share.
@MainActor
@Observable
public class SharedServices {

    // MARK: - Security Services

    public let certificateService: CertificateService
    #if os(iOS)
    /// The Bonjour browser of the pairing screens; the Mac has none.
    public let macBrowser = MacBrowser()
    #endif

    // MARK: - Handlers (level 1)

    /// Set by `configure(appState:)`.
    public private(set) var chatEventHandler: ChatEventHandler!
    public let headphoneService: HeadphoneControlService

    // MARK: - Voice Services (level 2)

    public let ttsService: SharedTTSService
    public let asrService: SharedASRService
    public let audioCapture: SharedAudioCapture
    public let feedbackSounds: FeedbackSounds

    // MARK: - Managers (levels 3 and 4)

    public let voiceManager: VoiceServicesContainer

    // MARK: - Initialization

    /// `certificateService` is nil for the app's own store; the iPhone's demo scenes pass theirs.
    public init(certificateService: CertificateService? = nil) {
        self.certificateService = certificateService ?? CertificateService()

        // Level 1: handlers (`chatEventHandler` waits for `configure(appState:)`)
        self.headphoneService = HeadphoneControlService()

        // Level 2: voice services
        self.ttsService = SharedTTSService()
        self.asrService = SharedASRService()
        self.audioCapture = SharedAudioCapture()
        self.feedbackSounds = FeedbackSounds()

        // Levels 3 and 4: managers
        self.voiceManager = VoiceServicesContainer(
            audioCapture: audioCapture,
            asrService: asrService,
            ttsService: ttsService,
            headphoneService: headphoneService,
            feedbackSounds: feedbackSounds
        )

        feedbackSounds.configure(audioCapture: audioCapture)
    }

    /// Gives the chat handler the app's state. MacOSServices and iOSServices call it once they have
    /// created their AppState.
    public func configure(appState: AppState) {
        self.chatEventHandler = ChatEventHandler(appState: appState)
    }

    /// For tests.
    public init(
        certificateService: CertificateService,
        chatEventHandler: ChatEventHandler,
        headphoneService: HeadphoneControlService,
        ttsService: SharedTTSService,
        asrService: SharedASRService,
        audioCapture: SharedAudioCapture,
        feedbackSounds: FeedbackSounds,
        voiceManager: VoiceServicesContainer
    ) {
        self.certificateService = certificateService
        self.chatEventHandler = chatEventHandler
        self.headphoneService = headphoneService
        self.ttsService = ttsService
        self.asrService = asrService
        self.audioCapture = audioCapture
        self.feedbackSounds = feedbackSounds
        self.voiceManager = voiceManager
    }
}

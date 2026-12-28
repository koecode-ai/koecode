// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared audio capture + VAD + streaming transcription service
// Uses Silero VAD (FluidAudio) for voice detection and Apple SpeechTranscriber
// for transcription in a unified pipeline

import Foundation
@preconcurrency import AVFoundation
import Combine
import Darwin
import FluidAudio
import Speech
import os
#if os(macOS)
import CoreAudio
import AppKit
#elseif os(iOS)
import UIKit
#endif

/// Audio capture with voice detection (Silero VAD, from FluidAudio) and streaming transcription
/// (Apple's SpeechTranscriber).
@MainActor
@Observable
public class SharedAudioCapture {

    // MARK: - Observable Properties

    public var isRecording = false
    public var isSpeechDetected = false {
        didSet {
            if isSpeechDetected != oldValue {
                isSpeechDetectedSubject.send(isSpeechDetected)
            }
        }
    }
    public var audioLevel: Float = 0.0 {
        didSet {
            audioLevelSubject.send(audioLevel)
        }
    }
    public var hasPermission = false
    public var isVadReady = false
    public var errorMessage: String?

    /// While paused, audio is still captured but not fed to the analyzer.
    public var isPaused = false {
        didSet { tapPipeline.setPaused(isPaused) }
    }

    // MARK: - Combine Subjects (for VoiceServicesContainer)

    @ObservationIgnored
    private let audioLevelSubject = PassthroughSubject<Float, Never>()

    @ObservationIgnored
    private let isSpeechDetectedSubject = PassthroughSubject<Bool, Never>()

    public var audioLevelPublisher: AnyPublisher<Float, Never> {
        audioLevelSubject.eraseToAnyPublisher()
    }

    public var isSpeechDetectedPublisher: AnyPublisher<Bool, Never> {
        isSpeechDetectedSubject.eraseToAnyPublisher()
    }

    public var config: VoiceDetectionConfig = .default

    // MARK: - Callbacks

    /// The utterance is over and its text is in `pendingTranscription`. The samples are always
    /// empty: the audio was transcribed while it streamed.
    public var onAudioReady: (([Float]) -> Void)?

    public var onSpeechStart: (() -> Void)?

    public var onSpeechEnd: (() -> Void)?

    /// The speech told by `onSpeechStart` was dropped (no words in it, or too short): no `onAudioReady` will come.
    public var onSpeechDiscarded: (() -> Void)?

    /// Audio was interrupted: another app, a route change or a silent failure.
    public var onAudioInterrupted: (() -> Void)?

    /// Audio is back after an interruption.
    public var onAudioRecovered: (() -> Void)?

    /// Recovery failed for good (retries used up, or another app holds the microphone). Without it
    /// the voice FSM would wait for `.audioRecovered` forever with a dead microphone.
    public var onAudioRecoveryFailed: ((String) -> Void)?

    /// iOS only: the Bluetooth headphones went away, no other Bluetooth device took over and the
    /// `stopVoiceOnHeadphonesLoss` setting is on. The adapter turns voice mode off instead of going
    /// on through the iPhone's speaker.
    public var onBluetoothHeadphonesLost: (() -> Void)?

    /// Persistent silence started or ended: true when the capture is alive but has delivered only
    /// zeros for over 10 s (microphone muted at the source, lid closed, Bluetooth voice link not
    /// open), false at the first audible buffer. The UI marks the microphone button; the capture is
    /// not restarted (see `checkWatchdog`).
    public var onHearingSilenceChanged: ((Bool) -> Void)?

    // MARK: - Transcription

    /// Finished transcription, read and cleared by VoiceServicesAdapter.
    public var pendingTranscription: String?

    /// Final segments of the current utterance.
    private var currentTranscription = ""

    // MARK: - Speech State Machine

    private enum SpeechState {
        case idle
        case speaking         // Silero VAD detected speech, transcriber accumulating
        case gracePeriod      // Silero speechEnd fired, waiting for timer or re-trigger
    }

    private var speechState: SpeechState = .idle
    private var speechStartTime: Date?
    /// Speech in the current utterance without its pauses (the grace periods). It decides whether
    /// this is a dictation (`VoiceDetectionConfig.silenceToEnd`).
    private var voicedDuration: TimeInterval = 0
    /// Start of the current stretch of speech, added to `voicedDuration` when it ends.
    private var voicedSegmentStart: Date?
    /// Closes the utterance at `config.maxUtteranceDuration`.
    private var maxUtteranceTask: Task<Void, Never>?
    private var silenceTask: Task<Void, Never>?
    /// When speech was last confirmed.
    private var lastSpeechConfirmedAt: Date?
    /// Last volatile text from transcriber (fallback if no isFinal received before drain)
    private(set) var lastVolatileText = ""

    // MARK: - Silero VAD Properties

    private var vadManager: VadManager?

    /// Off-main stage that owns everything the tap touches per buffer:
    /// converters, pre-speech ring, VAD chunking and inference, level meter
    /// and watchdog clocks. This class only configures it and receives its
    /// events on the main actor (see AudioTapPipeline.swift).
    @ObservationIgnored
    let tapPipeline = AudioTapPipeline()

    // MARK: - SpeechAnalyzer Properties

    private var speechAnalyzer: SpeechAnalyzer?
    private var speechTranscriber: SpeechTranscriber?
    private var analyzerContinuation: AsyncStream<AnalyzerInput>.Continuation?

    /// Task for consuming transcriber results
    private var transcriberResultsTask: Task<Void, Never>?

    /// Hardware format stored for recreating per-utterance analyzers
    private var storedHardwareFormat: AVAudioFormat?
    /// Resolved locale for SpeechTranscriber (validated + reserved via AssetInventory)
    private var resolvedLocale: Locale?
    /// The engine's voice terms of the session the voice speaks to. Kept apart from the
    /// permission mode so that leaving it brings the terms back, and read only when an
    /// utterance analyzer is created: a change never touches the utterance in flight.
    @ObservationIgnored private var sessionTerms: [String] = []
    /// The language of the permission words while a session waits for a permission.
    @ObservationIgnored private var permissionLanguage: String?

    /// The contextual strings of the next utterance analyzer.
    var analyzerContextStrings: [String] {
        SpeechContextStrings.compose(
            permissionWords: permissionLanguage.map(SpeechContextStrings.permissionWords) ?? [],
            sessionTerms: sessionTerms
        )
    }

    // MARK: - Audio Engine Properties

    /// Only main uses it, and `deinit`, which nothing else runs beside: `nonisolated(unsafe)` is for the latter.
    @ObservationIgnored
    nonisolated(unsafe) var audioEngine: AVAudioEngine?
    var audioConverter: AVAudioConverter?

    // MARK: - Audio Playback (feedback tones, played by the engine)
    var playerNode: AVAudioPlayerNode?
    var readyToneBuffer: AVAudioPCMBuffer?
    var sentToneBuffer: AVAudioPCMBuffer?
    var toolToneBuffer: AVAudioPCMBuffer?
    var processingToneBuffer: AVAudioPCMBuffer?
    var reconnectToneBuffer: AVAudioPCMBuffer?
    var sessionDoneToneBuffer: AVAudioPCMBuffer?
    var listeningClosedToneBuffer: AVAudioPCMBuffer?
    var bluetoothWakeBuffer: AVAudioPCMBuffer?  // Near-silence that wakes the Bluetooth output
    var toneFormat: AVAudioFormat?

    /// Whether the first tone has played: only that one needs the Bluetooth wake-up.
    var hasPlayedFirstTone = false

    @ObservationIgnored
    let toneQueue = DispatchQueue(label: DiagnosticNames.queueLabel("tone-playback"), qos: .userInitiated)

    /// Serial queue for the engine's life cycle: create, read formats, tap, start, stop, graph
    /// changes. CoreAudio HAL calls can block for seconds on a Bluetooth device that is going away
    /// (AirPods being taken off), which on the main thread would freeze the app. Being serial, it
    /// also keeps the old engine's teardown and the new one's start from competing for the HAL's
    /// locks.
    @ObservationIgnored
    let audioEngineQueue = DispatchQueue(label: DiagnosticNames.queueLabel("audio-engine"), qos: .userInitiated)

    // MARK: - TTS Playback (its own node, apart from the feedback tones)
    var ttsPlayerNode: AVAudioPlayerNode?
    /// Whether TTS is playing, through this node or the temporary engine.
    public internal(set) var isTTSPlaying = false {
        didSet { isTTSPlayingMirror = isTTSPlaying }
    }

    /// Copy of `isTTSPlaying` the tap thread can read without the main actor. During a take the
    /// microphone is ducked while TTS plays through a speaker (see `MicSegmentForwarder`):
    /// otherwise the agent's voice, picked up by the microphone, is heard as an echo over its own
    /// clean track.
    private nonisolated var isTTSPlayingMirror: Bool {
        get { takeState.withLockUnchecked { $0.isTTSPlaying } }
        set { takeState.withLockUnchecked { $0.isTTSPlaying = newValue } }
    }

    /// Whether the output can reach the microphone through the air (a speaker). Read from the tap
    /// thread, like `isTTSPlayingMirror`, to decide if the microphone is ducked while TTS plays.
    /// With headphones there is no echo to avoid and ducking would only remove the ambient sound of
    /// the take. Refreshed when the session is configured and on each route change (iOS); on macOS
    /// it stays true.
    private nonisolated var outputCanLeakIntoMicMirror: Bool {
        get { takeState.withLockUnchecked { $0.outputCanLeakIntoMic } }
        set { takeState.withLockUnchecked { $0.outputCanLeakIntoMic = newValue } }
    }

    @ObservationIgnored
    let ttsQueue = DispatchQueue(label: DiagnosticNames.queueLabel("tts-playback"), qos: .userInitiated)
    /// Temporary engine that plays TTS when the main engine is not running.
    var playbackOnlyEngine: AVAudioEngine?
    var playbackOnlyPlayer: AVAudioPlayerNode?

    /// TTS playback generation. `stopTTSPlayback()` increments it to invalidate pending
    /// completions: `node.stop()` flushes them, and after a quick stop and speak a late one would
    /// end the new utterance. `finishTTSPlayback` also uses it to run once, for the completion or
    /// the timeout.
    var ttsPlaybackGeneration = 0
    var ttsPlaybackCompleted = true
    /// Its engine was taken down, or did not start: stopping a player completes what it had left as if it had sounded.
    var ttsPlaybackCut = false

    // MARK: - Take Recording

    /// Audio-only writer of the open take. It is nil when a video pipeline is registered
    /// (`SessionVideoRecordingHook.appendMic`): mic and agent audio then go to its hooks, so a take
    /// never has two writers.
    nonisolated var currentTakeWriter: TakeAudioOnlyWriter? {
        get { takeState.withLockUnchecked { $0.writer } }
        set { _ = exchangeTakeWriter(for: newValue) }
    }

    /// Takes the writer out, for the one who closes its take: main and the engine queue can both be
    /// closing it, and only one gets it.
    nonisolated func takeCurrentWriter() -> TakeAudioOnlyWriter? { exchangeTakeWriter(for: nil) }

    /// The writer that leaves is released by the caller, outside the lock the audio threads take.
    private nonisolated func exchangeTakeWriter(for writer: TakeAudioOnlyWriter?) -> TakeAudioOnlyWriter? {
        takeState.withLockUnchecked { state in
            defer { state.writer = writer }
            return state.writer
        }
    }

    /// Formats noted when the taps are installed, so that `openNewSegmentFiles` can create a take's
    /// writer without asking the engine again.
    nonisolated var recordingTapFormat: AVAudioFormat? {
        get { takeState.withLockUnchecked { $0.tapFormat } }
        set { takeState.withLockUnchecked { $0.tapFormat = newValue } }
    }
    nonisolated var recordingOutputFormat: AVAudioFormat? {
        get { takeState.withLockUnchecked { $0.outputFormat } }
        set { takeState.withLockUnchecked { $0.outputFormat = newValue } }
    }

    /// What main, `audioEngineQueue` and the tap threads share of the take. A lock, for the reasons
    /// `SessionVideoRecordingHook.appendMic` gives: a tap thread that reads the writer while another
    /// thread replaces it could keep one already freed. Out of the observation, so that a tap thread
    /// never enters the observation registrar.
    @ObservationIgnored
    private nonisolated let takeState = OSAllocatedUnfairLock(uncheckedState: TakeState())

    private nonisolated struct TakeState {
        var writer: TakeAudioOnlyWriter?
        var tapFormat: AVAudioFormat?
        var outputFormat: AVAudioFormat?
        var isTTSPlaying = false
        var outputCanLeakIntoMic = true
    }

    @ObservationIgnored
    private var cancellables = Set<AnyCancellable>()

    /// Checks that the tap is still working. The clocks it reads (last tap callback, last audible
    /// buffer) and the persistent silence flag live in `tapPipeline`.
    private var watchdogTimer: Timer?

    /// `engine.start()` failed because another app holds the microphone (hog mode, FaceTime).
    /// Retrying does not help: the user has to be told and the device released.
    var micHeldByOtherApp = false

    /// The user muted the mic (`AppState.isMicMuted`, which `VoiceServicesAdapter` hands here). On the iPhone the
    /// capture's input is then muted for the whole app (`AVAudioApplication.setInputMuted`): the audio IO keeps
    /// running, so iOS keeps the app alive in the background with the `audio` mode, and with it the engine's
    /// connection and the Live Activity's buttons, but the app no longer records, the orange dot goes off and the
    /// buffers arrive as silence. Stopping the capture would turn the dot off too, but then nothing would keep the
    /// app alive and iOS would not let it start recording again from the background.
    var inputMuted = false {
        didSet {
            guard inputMuted != oldValue else { return }
            if inputMuted { discardMutedUtterance() }
            applyInputMute()
        }
    }

    /// Whether the app's input is muted for the system: only while the capture runs, so a voice turned off leaves
    /// the app's input as it found it, and not while a take is open, whose mic track keeps the ambient sound
    /// (`MicSegmentForwarder`: a take records everything around).
    nonisolated static func systemInputMuted(userMuted: Bool, capturing: Bool, takeOpen: Bool = false) -> Bool {
        userMuted && capturing && !takeOpen
    }

    /// The watchdog's silence is not a fault while the user muted the mic: the silence is the mute's.
    nonisolated static func watchesSilence(inputMuted: Bool) -> Bool {
        !inputMuted
    }

    /// Sets the app's input mute as `systemInputMuted` says, on the audio queue after whatever the engine is doing.
    /// `takeOpen`: a take about to open or close, which the queue has not marked yet.
    func applyInputMute(takeOpen: Bool? = nil) {
        let muted = Self.systemInputMuted(userMuted: inputMuted, capturing: audioEngine != nil,
                                          takeOpen: takeOpen ?? Self.hasOpenSegment)
        // The silence of a muted input is not a dead microphone; when it is unmuted the clock starts again.
        tapPipeline.resetWatchdogClocks()
        clearSilenceSignal()
        #if os(iOS)
        audioEngineQueue.async {
            do {
                try AVAudioApplication.shared.setInputMuted(muted)
                Logger.audioCapture.info("Input muted: \(muted, privacy: .public)")
            } catch {
                Logger.audioCapture.error("setInputMuted(\(muted, privacy: .public)) failed: \(error.localizedDescription, privacy: .public)")
            }
        }
        #endif
    }

    #if os(macOS)
    /// Listener for changes of the default input device. `nonisolated(unsafe)` so that `deinit` can
    /// remove it.
    @ObservationIgnored
    private nonisolated(unsafe) var deviceChangeListenerBlock: AudioObjectPropertyListenerBlock?

    /// Device the per-device listeners are on, needed to remove them from the right one when the
    /// default input changes or recording stops.
    @ObservationIgnored
    private nonisolated(unsafe) var observedInputDeviceID: AudioDeviceID?

    /// Listener for `kAudioDevicePropertyDeviceIsAlive` on the input device in use. It catches
    /// sudden disconnections (USB unplugged, Bluetooth lost) that do not always change the default
    /// input device.
    @ObservationIgnored
    private nonisolated(unsafe) var deviceIsAliveListenerBlock: AudioObjectPropertyListenerBlock?

    /// Listener for `kAudioDevicePropertyNominalSampleRate` on the input device in use. AirPods
    /// drop from 48 kHz to 16 kHz when opening the microphone moves them from A2DP to HFP, which
    /// leaves the installed tap out of step, and `AVAudioEngineConfigurationChange` does not always
    /// arrive.
    @ObservationIgnored
    private nonisolated(unsafe) var deviceSampleRateListenerBlock: AudioObjectPropertyListenerBlock?
    #endif

    // MARK: - Dependencies

    var cloud: CloudSettingsService { CloudSettingsService.shared }

    // MARK: - Initialization

    /// Audio route FSM: it governs the capture's life cycle on both platforms (starts, restarts,
    /// interruptions, Bluetooth, sleep and wake). The notification handlers only translate; the
    /// decisions are in its transition table.
    let routeController = AudioRouteController()

    /// `startRecording()` calls waiting for the outcome of the start the FSM runs through
    /// `.startCapture`.
    var startWaiters: [CheckedContinuation<Void, Never>] = []

    /// When the last successful start ended. Setting up the session and the input makes the system
    /// emit route and device notifications (route change `.override`, device or sample rate change
    /// on macOS) that are an echo of our own configuration, not a handoff, and would restart the
    /// capture for nothing. The translators drop the ones that land right after a start. A real
    /// disconnection in that window is still caught by DeviceIsAlive (macOS) and the watchdog,
    /// which are never filtered.
    var lastStartCompletedAt: Date?

    /// The window is shorter on iOS than on macOS, where the HAL's cascade lasts 1 to 3 s.
    private func isWithinStartSettleWindow(_ seconds: TimeInterval) -> Bool {
        guard let last = lastStartCompletedAt else { return false }
        return Date().timeIntervalSince(last) < seconds
    }

    /// Start cycle generation. `performStartCapture` is asynchronous and can take seconds on
    /// Bluetooth hardware, outside the controller's timers, so their cancellation on a state change
    /// does not cover it. A stop or a new `.startCapture` increments this counter and invalidates
    /// any start in flight. Otherwise an old start could publish its engine over the new one (two
    /// live engines) or send its outcome to the wrong cycle (FSM in `.failed` with the microphone
    /// capturing).
    var startGeneration = 0

    public init() {
        tapPipeline.setHandlers(
            onLevel: { [weak self] level in self?.audioLevel = level },
            onAudibleAgain: { [weak self] in
                // Audio is back after a signalled silence (e.g. lid reopened):
                // withdraw the warning without user intervention
                self?.onHearingSilenceChanged?(false)
            },
            onVadEvent: { [weak self] event in self?.handleVadEvent(event) }
        )
        updatePermissionStatus()
        setupAudioRouteChangeObserver()
        routeController.delegate = self
        routeController.debugMode = true
        routeController.debugRouteSnapshot = { [weak self] in
            self?.debugRouteDescription()
        }
        #if os(macOS)
        setupSleepWakeObservers()
        #endif
    }

    deinit {
        // `removeTap` and `stop` are HAL calls that can block, so they go to the audio queue.
        if let engine = audioEngine {
            audioEngineQueue.async {
                engine.inputNode.removeTap(onBus: 0)
                engine.stop()
            }
        }
        #if os(macOS)
        removeDeviceChangeListener()
        removeDeviceAliveListener()
        #endif
    }

    // MARK: - Audio Route Change Handling

    private func setupAudioRouteChangeObserver() {
        #if os(iOS)
        NotificationCenter.default.addObserver(
            forName: AVAudioSession.routeChangeNotification,
            object: nil,
            queue: .main
        ) { [weak self] notification in
            let reason = notification.userInfo?[AVAudioSessionRouteChangeReasonKey] as? UInt
            let previousRoute = notification.userInfo?[AVAudioSessionRouteChangePreviousRouteKey] as? AVAudioSessionRouteDescription
            Task { @MainActor [weak self] in
                self?.handleRouteChange(reason: reason, previousRoute: previousRoute)
            }
        }

        NotificationCenter.default.addObserver(
            forName: AVAudioSession.interruptionNotification,
            object: nil,
            queue: .main
        ) { [weak self] notification in
            let typeValue = notification.userInfo?[AVAudioSessionInterruptionTypeKey] as? UInt
            let optionsValue = notification.userInfo?[AVAudioSessionInterruptionOptionKey] as? UInt
            let reasonValue = notification.userInfo?[AVAudioSessionInterruptionReasonKey] as? UInt
            Task { @MainActor [weak self] in
                self?.handleInterruption(type: typeValue, options: optionsValue, reason: reasonValue)
            }
        }

        // Restart the audio on return to the foreground if an interruption stopped it.
        NotificationCenter.default.addObserver(
            forName: UIApplication.didBecomeActiveNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.handleBecameActive()
            }
        }

        // Audio server reset (mediaserverd crashed): every session and engine object becomes
        // invalid and no other notification covers it.
        NotificationCenter.default.addObserver(
            forName: AVAudioSession.mediaServicesWereResetNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.handleMediaServicesReset()
            }
        }

        NotificationCenter.default.addObserver(
            forName: .AVAudioEngineConfigurationChange,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            DispatchQueue.main.async {
                guard let self = self else { return }
                Task { @MainActor in
                    await self.handleEngineConfigurationChange()
                }
            }
        }
        #elseif os(macOS)
        setupDeviceChangeListener()
        #endif
    }

    #if os(macOS)
    /// Installs the listener for changes of the default input device.
    private func setupDeviceChangeListener() {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDefaultInputDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        // When Bluetooth disconnects, macOS sends a chain of notifications for 1 to 3 s (default
        // device, device removed, sample rate), which the FSM merges into one restart with its
        // `.coalesce` timer. The echo of our own start is dropped here (see
        // `lastStartCompletedAt`).
        deviceChangeListenerBlock = { [weak self] (numberAddresses: UInt32, addresses: UnsafePointer<AudioObjectPropertyAddress>) in
            Logger.audioCapture.debug("macOS: Input device changed notification received")
            DispatchQueue.main.async {
                guard let self else { return }
                if self.isWithinStartSettleWindow(2.0) {
                    Logger.audioCapture.debug("macOS: Ignoring device change (echo of our own start config)")
                    return
                }
                self.routeController.send(.inputDeviceChanged)
            }
        }

        guard let listenerBlock = deviceChangeListenerBlock else { return }

        let status = AudioObjectAddPropertyListenerBlock(
            AudioObjectID(kAudioObjectSystemObject),
            &address,
            DispatchQueue.main,
            listenerBlock
        )

        if status == noErr {
            Logger.audioCapture.info("macOS: Device change listener installed")
        } else {
            Logger.audioCapture.error("macOS: Failed to install device change listener: \(status, privacy: .public)")
        }

        // Bluetooth changes may show up only as an engine configuration change.
        NotificationCenter.default.addObserver(
            forName: .AVAudioEngineConfigurationChange,
            object: nil,
            queue: nil
        ) { [weak self] _ in
            DispatchQueue.main.async {
                guard let self = self else { return }
                Task { @MainActor in
                    await self.handleEngineConfigurationChangeMacOS()
                }
            }
        }
    }

    /// Translates the engine's configuration change on macOS. Unlike on iOS, a capture is always
    /// restarted: the engine can claim to be running on a device that is gone (AirPods
    /// disconnected). So it sends the same event as the HAL listeners, not iOS's conditional
    /// `engineConfigChanged`.
    private func handleEngineConfigurationChangeMacOS() async {
        Logger.audioCapture.debug("macOS: Engine configuration changed")

        // The temporary TTS engine (voice inactive) dies with the device change too, and its
        // `.dataPlayedBack` completion might never come. Stopping it fires the pending handlers (or
        // the timeout of `finishTTSPlayback` steps in), so `isTTSPlaying` does not stay true with
        // the TTS queue stuck.
        if !routeController.state.isActive, let pbEngine = playbackOnlyEngine, !pbEngine.isRunning {
            Logger.audioCapture.warning("macOS: Config change killed playback-only engine, cleaning up")
            let pbPlayer = playbackOnlyPlayer
            playbackOnlyPlayer = nil
            playbackOnlyEngine = nil
            ttsPlaybackCut = true
            DispatchQueue.global(qos: .utility).async {
                pbPlayer?.stop()
                pbEngine.stop()
            }
            return
        }

        // Echo of our own start, which reconfigures the engine (see `lastStartCompletedAt`).
        if isWithinStartSettleWindow(2.0) {
            Logger.audioCapture.debug("macOS: Ignoring config change (echo of our own start config)")
            return
        }

        routeController.send(.inputDeviceChanged)
    }

    /// `nonisolated` so that `deinit` can call it.
    private nonisolated func removeDeviceChangeListener() {
        guard let listenerBlock = deviceChangeListenerBlock else { return }

        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDefaultInputDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        AudioObjectRemovePropertyListenerBlock(
            AudioObjectID(kAudioObjectSystemObject),
            &address,
            DispatchQueue.main,
            listenerBlock
        )

        deviceChangeListenerBlock = nil
        Logger.audioCapture.info("macOS: Device change listener removed")
    }

    /// The default input device, or nil if there is none (no microphone connected).
    func currentDefaultInputDeviceID() -> AudioDeviceID? {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDefaultInputDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )
        var deviceID: AudioDeviceID = 0
        var size = UInt32(MemoryLayout<AudioDeviceID>.size)
        let status = AudioObjectGetPropertyData(
            AudioObjectID(kAudioObjectSystemObject),
            &address,
            0,
            nil,
            &size,
            &deviceID
        )
        guard status == noErr, deviceID != 0 else {
            if status != noErr {
                Logger.audioCapture.error("macOS: Failed to read default input device: \(status, privacy: .public)")
            }
            return nil
        }
        return deviceID
    }

    /// Watches the input device in use: whether it is alive and its sample rate. When it dies (USB
    /// unplugged, Bluetooth lost, driver restarted) the capture is restarted, since the default
    /// input device listener does not always fire then.
    private func registerDeviceAliveListener() {
        removeDeviceAliveListener()

        guard let deviceID = currentDefaultInputDeviceID() else {
            Logger.audioCapture.warning("macOS: No default input device to observe alive state")
            return
        }

        var address = AudioObjectPropertyAddress(
            mSelector: kAudioDevicePropertyDeviceIsAlive,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        let listenerBlock: AudioObjectPropertyListenerBlock = { [weak self] (_, _) in
            // Runs on `audioEngineQueue`: reading the property goes to the HAL and can block just
            // when the device is dying.
            var isAlive: UInt32 = 0
            var propSize = UInt32(MemoryLayout<UInt32>.size)
            var addr = AudioObjectPropertyAddress(
                mSelector: kAudioDevicePropertyDeviceIsAlive,
                mScope: kAudioObjectPropertyScopeGlobal,
                mElement: kAudioObjectPropertyElementMain
            )
            let status = AudioObjectGetPropertyData(deviceID, &addr, 0, nil, &propSize, &isAlive)
            let deviceDied = (status == noErr && isAlive == 0)

            DispatchQueue.main.async {
                guard let self = self else { return }
                // A listener on a device we no longer use can still fire: AirPods die in their case
                // seconds after macOS has moved the input to the built-in microphone. Only the
                // device being observed may trigger a restart.
                guard deviceID == self.observedInputDeviceID else {
                    Logger.audioCapture.info("macOS: DeviceIsAlive event from device \(deviceID, privacy: .public) (observing \(self.observedInputDeviceID ?? 0, privacy: .public)), ignoring")
                    return
                }
                if deviceDied {
                    Logger.audioCapture.warning("macOS: Input device \(deviceID, privacy: .public) no longer alive, restarting audio...")
                    self.routeController.send(.inputDeviceDied)
                } else {
                    Logger.audioCapture.debug("macOS: DeviceIsAlive property changed (alive=\(isAlive, privacy: .public)), ignoring")
                }
            }
        }

        let status = AudioObjectAddPropertyListenerBlock(
            deviceID,
            &address,
            audioEngineQueue,
            listenerBlock
        )

        if status == noErr {
            deviceIsAliveListenerBlock = listenerBlock
            observedInputDeviceID = deviceID
            Logger.audioCapture.info("macOS: DeviceIsAlive listener installed on device \(deviceID, privacy: .public)")
        } else {
            Logger.audioCapture.error("macOS: Failed to install DeviceIsAlive listener: \(status, privacy: .public)")
        }

        // AirPods going from A2DP to HFP change the hardware format without an
        // `AVAudioEngineConfigurationChange`: watch the sample rate as well.
        var rateAddress = AudioObjectPropertyAddress(
            mSelector: kAudioDevicePropertyNominalSampleRate,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        let rateListenerBlock: AudioObjectPropertyListenerBlock = { [weak self] (_, _) in
            DispatchQueue.main.async {
                guard let self else { return }
                // The restart reinstalls the tap with the new format. The change our own start
                // causes is dropped (see `lastStartCompletedAt`).
                if self.isWithinStartSettleWindow(2.0) {
                    Logger.audioCapture.debug("macOS: Ignoring sample rate change (echo of our own start config)")
                    return
                }
                Logger.audioCapture.info("macOS: Input device sample rate changed")
                self.routeController.send(.sampleRateChanged)
            }
        }

        let rateStatus = AudioObjectAddPropertyListenerBlock(
            deviceID,
            &rateAddress,
            DispatchQueue.main,
            rateListenerBlock
        )

        if rateStatus == noErr {
            deviceSampleRateListenerBlock = rateListenerBlock
            Logger.audioCapture.debug("macOS: SampleRate listener installed on device \(deviceID, privacy: .public)")
        } else {
            Logger.audioCapture.error("macOS: Failed to install SampleRate listener: \(rateStatus, privacy: .public)")
        }
    }

    /// Removes the per-device listeners (DeviceIsAlive and sample rate). `nonisolated` so that
    /// `deinit` can call it.
    nonisolated func removeDeviceAliveListener() {
        guard let deviceID = observedInputDeviceID else {
            return
        }

        if let listenerBlock = deviceIsAliveListenerBlock {
            var address = AudioObjectPropertyAddress(
                mSelector: kAudioDevicePropertyDeviceIsAlive,
                mScope: kAudioObjectPropertyScopeGlobal,
                mElement: kAudioObjectPropertyElementMain
            )
            // Must be the queue given to `AudioObjectAddPropertyListenerBlock`.
            let status = AudioObjectRemovePropertyListenerBlock(deviceID, &address, audioEngineQueue, listenerBlock)
            if status != noErr {
                // A listener left behind keeps sending DeviceIsAlive events of an old device; its
                // handler ignores them.
                Logger.audioCapture.warning("macOS: Failed to remove DeviceIsAlive listener from device \(deviceID, privacy: .public): \(status, privacy: .public)")
            }
            deviceIsAliveListenerBlock = nil
        }

        if let rateBlock = deviceSampleRateListenerBlock {
            var rateAddress = AudioObjectPropertyAddress(
                mSelector: kAudioDevicePropertyNominalSampleRate,
                mScope: kAudioObjectPropertyScopeGlobal,
                mElement: kAudioObjectPropertyElementMain
            )
            AudioObjectRemovePropertyListenerBlock(deviceID, &rateAddress, DispatchQueue.main, rateBlock)
            deviceSampleRateListenerBlock = nil
        }

        observedInputDeviceID = nil
        Logger.audioCapture.debug("macOS: Per-device listeners removed")
    }
    #endif

    #if os(iOS)
    /// Bluetooth ports treated as headphones or hands-free.
    static let bluetoothPortTypes: Set<AVAudioSession.Port> = [.bluetoothHFP, .bluetoothA2DP, .bluetoothLE]

    /// Outputs that cannot reach the microphone through the air. Any other (speaker, receiver,
    /// external USB) may leak and keeps the anti-echo duck. HFP is left out because a car's
    /// hands-free is HFP and its speakers do feed the microphone. Known gap: an A2DP loudspeaker
    /// counts as sealed and gets no duck.
    private static let sealedOutputPortTypes: Set<AVAudioSession.Port> = [.headphones, .bluetoothA2DP, .bluetoothLE]

    /// Refreshes `outputCanLeakIntoMicMirror` from the current route. Never call it from the tap
    /// thread: querying AVAudioSession is too slow there.
    private func refreshOutputLeakMirror() {
        let outputs = AVAudioSession.sharedInstance().currentRoute.outputs
        let leaks = outputs.isEmpty || outputs.contains { !Self.sealedOutputPortTypes.contains($0.portType) }
        if leaks != outputCanLeakIntoMicMirror {
            Logger.audioCapture.info("Duck anti-eco del mic: \(leaks ? "activo (salida por altavoz)" : "desactivado (salida por auriculares)")")
        }
        outputCanLeakIntoMicMirror = leaks
    }

    func availableBluetoothInputs() -> [AVAudioSessionPortDescription] {
        (AVAudioSession.sharedInstance().availableInputs ?? [])
            .filter { Self.bluetoothPortTypes.contains($0.portType) }
    }

    /// Prefers the available Bluetooth input, but only if it is the only one. With several
    /// (typically AirPods and a car's hands-free), pinning one overrides iOS's automatic routing,
    /// which knows whether the AirPods are being worn. In that case any earlier choice is
    /// cleared, because it persists in the session and each engine restart would go back to the
    /// AirPods after the user moved to the car.
    func selectBluetoothInputIfAvailable(_ audioSession: AVAudioSession) {
        // The session has just been configured: update the duck's flag before the tap delivers its
        // first buffer.
        refreshOutputLeakMirror()
        guard let availableInputs = audioSession.availableInputs else {
            Logger.audioCapture.debug("iOS: No available inputs found")
            return
        }

        let inputDescriptions = availableInputs.map { "\($0.portName) (\($0.portType.rawValue))" }.joined(separator: ", ")
        Logger.audioCapture.debug("iOS: Available inputs: \(inputDescriptions)")

        let bluetoothTypes: Set<AVAudioSession.Port> = [.bluetoothHFP, .bluetoothA2DP, .bluetoothLE]
        let bluetoothInputs = availableInputs.filter { bluetoothTypes.contains($0.portType) }

        // Camera glasses do not compete as the everyday microphone: with AirPods and glasses
        // connected, leaving the choice to iOS can end on the iPhone's microphone, useless away
        // from the phone. So they are left out when another candidate remains; glasses alone are
        // still chosen. In recording mode they stay in the list, so with several devices the
        // preferred input is cleared: a microphone off Bluetooth is better there, since hands-free
        // audio throttles the glasses' own video.
        let nonCameraInputs = bluetoothInputs.filter { !WearableCameraDevices.isKnownCamera(portName: $0.portName) }
        // Logged because the match compares the Meta SDK's `Device.name` with the port's `portName`
        // and nothing guarantees they agree. An empty excluded list with the glasses connected
        // means the rule is doing nothing.
        if bluetoothInputs.count > 1 {
            let excluded = bluetoothInputs.filter { WearableCameraDevices.isKnownCamera(portName: $0.portName) }.map(\.portName)
            Logger.audioCapture.info("Micros BT: \(bluetoothInputs.map(\.portName).joined(separator: ", "), privacy: .public) — excluidas como cámara: [\(excluded.joined(separator: ", "), privacy: .public)]")
        }
        let candidates: [AVAudioSessionPortDescription]
        if Self.recordingModeArmed || nonCameraInputs.isEmpty {
            candidates = bluetoothInputs
        } else {
            candidates = nonCameraInputs
        }

        guard candidates.count <= 1 else {
            do {
                try audioSession.setPreferredInput(nil)
                Logger.audioCapture.info("iOS: Multiple Bluetooth inputs (\(candidates.count) candidatos de \(bluetoothInputs.count)), clearing preference so iOS routes automatically")
            } catch {
                Logger.audioCapture.error("iOS: Failed to clear preferred input: \(error, privacy: .public)")
            }
            return
        }

        if let bluetoothInput = candidates.first {
            do {
                try audioSession.setPreferredInput(bluetoothInput)
                Logger.audioCapture.info("iOS: Selected Bluetooth input: \(bluetoothInput.portName, privacy: .public) (\(bluetoothInput.portType.rawValue, privacy: .public))")
            } catch {
                Logger.audioCapture.error("iOS: Failed to set Bluetooth input: \(error, privacy: .public)")
            }
        } else {
            Logger.audioCapture.debug("iOS: No Bluetooth input available, using default")
        }
    }

    /// Translates a route change into one FSM event. The policy (the last device to connect wins,
    /// cooldown, merging the cascade, freezing after a Bluetooth loss) is in the transition table.
    private func handleRouteChange(reason reasonValue: UInt?, previousRoute: AVAudioSessionRouteDescription?) {
        // The route has already changed when the notification arrives: this only reflects it.
        refreshOutputLeakMirror()
        guard let reasonValue = reasonValue,
              let reason = AVAudioSession.RouteChangeReason(rawValue: reasonValue) else {
            return
        }

        Logger.audioCapture.notice("Route change: \(reason.rawValue) (\(self.routeChangeReasonName(reason)))")

        switch reason {
        case .newDeviceAvailable:
            // Compared with the known inputs to find the newcomer, for the "last one wins" policy.
            // Sent at once: `send` updates the known inputs synchronously, so a second notification
            // of the same cascade compares against the current set. The delay before restarting is
            // the coalesce timer's. Preferring the newcomer is already safe because it came from
            // `availableInputs`.
            let bluetoothInputs = availableBluetoothInputs()
            let justArrived = bluetoothInputs.first { !routeController.context.knownBluetoothInputUIDs.contains($0.uid) }
            routeController.send(.routeNewDeviceAvailable(
                justArrivedUID: justArrived?.uid,
                snapshotUIDs: Set(bluetoothInputs.map(\.uid))
            ))

        case .oldDeviceUnavailable, .override:
            // Echo of our own start, not a handoff (see `lastStartCompletedAt`).
            if isWithinStartSettleWindow(1.0) {
                Logger.audioCapture.debug("Ignoring route loss (echo of our own start config)")
                break
            }
            // Synchronous, to freeze restarts before `AVAudioEngineConfigurationChange` (the engine
            // dies with the route) triggers one while the category still allows HFP. A port only
            // counts as gone if it left the active route: an `.override` during a start arrives
            // with the AirPods still routed, and taking it for a loss would turn voice off with the
            // audio working. In a real disconnection the notification arrives with the new route
            // already in place.
            let currentRoute = AVAudioSession.sharedInstance().currentRoute
            let currentPortUIDs = Set((currentRoute.inputs + currentRoute.outputs).map(\.uid))
            let leaverUIDs = previousRoute.map { route in
                Set((route.inputs + route.outputs)
                    .filter { Self.bluetoothPortTypes.contains($0.portType) }
                    .map(\.uid))
                    .subtracting(currentPortUIDs)
            } ?? []
            routeController.send(.routeDeviceLost(
                bluetoothLeaverUIDs: leaverUIDs,
                snapshotUIDs: Set(availableBluetoothInputs().map(\.uid))
            ))

        default:
            break
        }
    }

    private func routeChangeReasonName(_ reason: AVAudioSession.RouteChangeReason) -> String {
        switch reason {
        case .unknown: return "unknown"
        case .newDeviceAvailable: return "newDeviceAvailable"
        case .oldDeviceUnavailable: return "oldDeviceUnavailable"
        case .categoryChange: return "categoryChange"
        case .override: return "override"
        case .wakeFromSleep: return "wakeFromSleep"
        case .noSuitableRouteForCategory: return "noSuitableRouteForCategory"
        case .routeConfigurationChange: return "routeConfigurationChange"
        @unknown default: return "unknown(\(reason.rawValue))"
        }
    }

    /// Translates interruptions. `.routeDisconnected` (iOS 17+) is not a call: the route was taken
    /// from us (automatic switching). The table sends it to `settlingRouteLoss` instead of
    /// suspending to wait for an `.ended` that never comes.
    private func handleInterruption(type typeValue: UInt?, options optionsValue: UInt?, reason reasonValue: UInt?) {
        guard let typeValue = typeValue,
              let type = AVAudioSession.InterruptionType(rawValue: typeValue) else {
            return
        }

        let reasonCode = reasonValue.map { String($0) } ?? "unknown"
        Logger.audioCapture.notice("Interruption: \(type.rawValue) reason=\(reasonCode, privacy: .public) app=\(UIApplication.shared.applicationState.rawValue)")

        switch type {
        case .began:
            if isRecording {
                pauseProcessing()
            }
            let reason = reasonValue.flatMap { AVAudioSession.InterruptionReason(rawValue: $0) }
            let cause: AudioInterruptionCause = reason == .routeDisconnected ? .routeDisconnected : .call
            routeController.send(.interruptionBegan(cause: cause))

        case .ended:
            errorMessage = nil
            // `shouldResume` is only logged: the capture resumes either way.
            let shouldResume = optionsValue
                .map { AVAudioSession.InterruptionOptions(rawValue: $0).contains(.shouldResume) } ?? false
            Logger.audioCapture.debug("Interruption ended (shouldResume=\(shouldResume))")
            routeController.send(.interruptionEnded(
                shouldResume: shouldResume,
                appActive: UIApplication.shared.applicationState == .active
            ))

        @unknown default:
            break
        }
    }

    func logCaptureProgress(_ event: String) {
        let state = routeController.state.description
        let progress = tapPipeline.captureProgress
        let status = "route=\(state) running=\(audioEngine?.isRunning == true) paused=\(isPaused) muted=\(inputMuted)"
        let dataAvailable = UIApplication.shared.isProtectedDataAvailable
        Logger.audioCapture.notice("Voice \(event, privacy: .public) \(status, privacy: .public) dataAvailable=\(dataAvailable) \(progress, privacy: .public)")
    }

    private func handleBecameActive() {
        if routeController.state.isFrozen { logCaptureProgress("before recovery") }
        // iOS does not guarantee `.ended` (it may never come if the app was suspended during the
        // interruption): the table recovers a stuck suspension on return to the foreground.
        if routeController.send(.appBecameActive) {
            errorMessage = nil
        }
    }

    /// The system's audio server restarted (mediaserverd crashed). Every engine and the session
    /// configuration are invalid: rebuild whatever was active.
    private func handleMediaServicesReset() {
        Logger.audioCapture.warning("Media services were reset — rebuilding audio stack")

        // Clean up the temporary TTS engine without changing the playback generation: stopping the
        // player fires its pending completions (or the timeout of `finishTTSPlayback` steps in) and
        // the TTS queue goes on.
        if let pbEngine = playbackOnlyEngine {
            let pbPlayer = playbackOnlyPlayer
            playbackOnlyPlayer = nil
            playbackOnlyEngine = nil
            ttsPlaybackCut = true
            DispatchQueue.global(qos: .utility).async {
                pbPlayer?.stop()
                pbEngine.stop()
            }
        }

        routeController.send(.mediaServicesReset)
    }

    private func handleEngineConfigurationChange() async {
        Logger.audioCapture.notice("Engine configuration changed running=\(self.audioEngine?.isRunning == true)")

        // If the temporary TTS engine died with the route change, stop it so that its completions
        // fire. It is not part of the capture's life cycle, so the FSM is not involved.
        if !isRecording, let pbEngine = playbackOnlyEngine, !pbEngine.isRunning {
            Logger.audioCapture.warning("iOS: Config change killed playback-only engine, cleaning up")
            let pbPlayer = playbackOnlyPlayer
            playbackOnlyPlayer = nil
            playbackOnlyEngine = nil
            ttsPlaybackCut = true
            DispatchQueue.global(qos: .utility).async {
                pbPlayer?.stop()
                pbEngine.stop()
            }
            return
        }

        routeController.send(.engineConfigChanged(engineRunning: audioEngine?.isRunning ?? false))
    }
    #endif

    // MARK: - Audio Watchdog

    private func startWatchdog() {
        stopWatchdog()
        tapPipeline.resetWatchdogClocks()
        clearSilenceSignal()

        // `.common`: in the default mode the timer freezes while a menu or a drag holds the run
        // loop.
        let timer = Timer(timeInterval: 5.0, repeats: true) { [weak self] _ in
            Task { @MainActor [weak self] in
                self?.checkWatchdog()
            }
        }
        RunLoop.main.add(timer, forMode: .common)
        watchdogTimer = timer
        Logger.audioCapture.debug("Audio watchdog started")
    }

    func stopWatchdog() {
        watchdogTimer?.invalidate()
        watchdogTimer = nil
        clearSilenceSignal()
    }

    /// Withdraws the persistent silence signal if it was on.
    private func clearSilenceSignal() {
        if tapPipeline.clearSilenceSignaled() {
            onHearingSilenceChanged?(false)
        }
    }

    /// Restarts a dead tap and signals one that delivers only zeros.
    private func checkWatchdog() {
        // In any other state (restarting, suspended, settling) its findings are noise.
        guard routeController.state == .capturing else { return }

        let now = Date()
        let clocks = tapPipeline.watchdogClocks
        let elapsed = now.timeIntervalSince(clocks.lastTap)
        if elapsed > 5.0 {
            let elapsedStr = String(format: "%.1f", elapsed)
            Logger.audioCapture.warning("Audio watchdog: tap stale for \(elapsedStr)s, restarting...")
            routeController.send(.watchdogTapStale)
            return
        }

        // The tap is alive but delivers zeros: permission revoked while running, built-in
        // microphone off with the lid closed, or a suspended device. Even a very quiet room has an
        // RMS above 0, so a long stretch without one audible buffer is abnormal.
        guard Self.watchesSilence(inputMuted: inputMuted) else { return }
        let silentElapsed = now.timeIntervalSince(clocks.lastAudible)
        guard silentElapsed > 10.0 else { return }

        let silentStr = String(format: "%.1f", silentElapsed)
        Logger.audioCapture.warning("Audio watchdog: tap alive but silent for \(silentStr)s")

        // No notification tells that the microphone permission was revoked while running: only the
        // missing audio shows it.
        updatePermissionStatus()
        if !hasPermission {
            Logger.audioCapture.error("Microphone permission revoked while recording")
            errorMessage = L10n.noMicPermission
            routeController.send(.micPermissionRevoked)
            return
        }

        // Zeros with the permission in place cannot be told from a legitimate silence (muted in the
        // car, lid closed, Bluetooth voice link not open). Restarting fixes none of those and would
        // play the interruption and recovery tones in a loop, so the silence is only signaled. A
        // device left dead by sleep is covered by the stale tap check and `systemWillSleep`.
        if tapPipeline.markSilenceSignaled() {
            onHearingSilenceChanged?(true)
        }
    }

    // MARK: - System Sleep/Wake (macOS)

    #if os(macOS)
    /// Timer and AVAudioEngine behave unpredictably after a long sleep, so the engine is torn down
    /// before it.
    private func setupSleepWakeObservers() {
        // NSWorkspace posts these only on its own notification center, never on the default one.
        //
        // They arrive on the main thread and are handled synchronously
        // (`MainActor.assumeIsolated`): the tap has to stop before the system sleeps, or on waking
        // the watchdog would find a tap hours old and restart the audio.
        let workspaceCenter = NSWorkspace.shared.notificationCenter

        workspaceCenter.publisher(for: NSWorkspace.willSleepNotification)
            .sink { [weak self] _ in
                MainActor.assumeIsolated {
                    self?.handleSystemWillSleep(reason: "willSleep")
                }
            }
            .store(in: &cancellables)

        // Also arrives when the lid is closed without the system sleeping (clamshell). The built-in
        // microphone then delivers no useful audio and the AirPods may disconnect, so the engine is
        // torn down as for a sleep.
        workspaceCenter.publisher(for: NSWorkspace.screensDidSleepNotification)
            .sink { [weak self] _ in
                MainActor.assumeIsolated {
                    self?.handleSystemWillSleep(reason: "screensDidSleep")
                }
            }
            .store(in: &cancellables)

        workspaceCenter.publisher(for: NSWorkspace.didWakeNotification)
            .sink { [weak self] _ in
                MainActor.assumeIsolated {
                    self?.handleSystemDidWake()
                }
            }
            .store(in: &cancellables)

        // Fast user switching: the process stays alive but may no longer use the microphone.
        // Holding the device would block it for the other session and could leave the engine alive
        // but silent on return, so this is treated as a sleep. The user turns voice back on by
        // hand, as after a wake.
        workspaceCenter.publisher(for: NSWorkspace.sessionDidResignActiveNotification)
            .sink { [weak self] _ in
                MainActor.assumeIsolated {
                    self?.handleSystemWillSleep(reason: "sessionDidResignActive")
                }
            }
            .store(in: &cancellables)

        workspaceCenter.publisher(for: NSWorkspace.sessionDidBecomeActiveNotification)
            .sink { [weak self] _ in
                MainActor.assumeIsolated {
                    self?.handleSystemDidWake()
                }
            }
            .store(in: &cancellables)
    }

    /// Tears the engine down completely before the system sleeps. With the HAL suspended, an
    /// installed tap can deliver buffers whose memory is invalid on waking, and processing them
    /// crashes with EXC_BAD_ACCESS.
    private func handleSystemWillSleep(reason: String) {
        if isRecording {
            Logger.audioCapture.info("willSleep(\(reason, privacy: .public)): tearing down audio engine")

            stopWatchdog()

            // The device disappears during sleep and its listener must not trigger a restart with
            // the HAL suspended.
            removeDeviceAliveListener()

            stopAnalyzer()

            let capturedPlayer = playerNode
            let capturedTTSPlayer = ttsPlayerNode
            let capturedEngine = audioEngine

            // Removed synchronously, to stop the buffers at once: deferred to another queue, the
            // tap could still fire with invalid ones. That is why this teardown is not left to the
            // FSM's effect.
            capturedEngine?.inputNode.removeTap(onBus: 0)

            playerNode = nil
            ttsPlayerNode = nil
            audioEngine = nil
            isTTSPlaying = false
            ttsPlaybackCut = true
            isRecording = false
            audioLevel = 0

            // `stop` and `detach` block: they go to the engine's queue.
            if capturedPlayer != nil || capturedTTSPlayer != nil || capturedEngine != nil {
                audioEngineQueue.async {
                    capturedPlayer?.stop()
                    capturedTTSPlayer?.stop()
                    if let player = capturedPlayer {
                        capturedEngine?.detach(player)
                    }
                    if let ttsPlayer = capturedTTSPlayer {
                        capturedEngine?.detach(ttsPlayer)
                    }
                    capturedEngine?.stop()
                }
            }
        } else {
            Logger.audioCapture.info("willSleep(\(reason, privacy: .public)): not recording, nothing to tear down")
        }

        // The FSM freezes restarts (suspended). Its `teardownEngine` effect finds nothing left to
        // do.
        routeController.send(.systemWillSleep)
    }

    /// The FSM goes back to idle and the audio is not started again: voice mode was turned off on
    /// sleep (`VoiceServicesAdapter.handleSystemWillSleep`) and the user turns it back on.
    private func handleSystemDidWake() {
        Logger.audioCapture.info("System did wake")
        routeController.send(.systemDidWake)
    }
    #endif

    // MARK: - VAD Initialization

    /// Loads Silero VAD and prepares SpeechTranscriber: checks that the locale is supported,
    /// downloads its model if needed and reserves it in AssetInventory.
    public func initializeVAD() async throws {
        guard !isVadReady else { return }

        let startTime = CFAbsoluteTimeGetCurrent()
        Logger.audioCapture.info("Initializing Silero VAD + SpeechTranscriber...")

        // Initialize Silero VAD (~1MB model, auto-downloads on first use)
        let vad = try await VadManager()
        self.vadManager = vad
        tapPipeline.attachVad(vad)
        Logger.audioCapture.info("Silero VAD initialized (model ready)")

        // 1. Resolve locale
        let locale = try await SpeechLocaleResolver.resolve(userLanguage: cloud.ttsLanguage)
        self.resolvedLocale = locale

        // 2. Download model if not installed
        try await SpeechLocaleResolver.ensureModelInstalled(for: locale)

        // 3. Create transcriber
        let transcriber = LiveSpeechTranscriber.make(locale: locale)
        self.speechTranscriber = transcriber

        // 4. Reserve locale (prevents "unallocated locales" warning)
        try await AssetInventory.reserve(locale: locale)
        Logger.audioCapture.info("Locale reserved: \(locale.identifier(.bcp47), privacy: .public)")

        self.isVadReady = true
        let elapsed = CFAbsoluteTimeGetCurrent() - startTime
        let elapsedStr = String(format: "%.2f", elapsed)
        Logger.audioCapture.info("VAD initialized in \(elapsedStr, privacy: .public)s")
    }

    // MARK: - SpeechAnalyzer Lifecycle

    /// Starts the SpeechAnalyzer pipeline (called from startRecording)
    private func startAnalyzer(hardwareFormat: AVAudioFormat) async throws {
        guard let transcriber = speechTranscriber else {
            Logger.audioCapture.error("startAnalyzer: missing transcriber!")
            return
        }

        // Transcriber only (Silero VAD handles speech detection separately)
        let modules: [any SpeechModule] = [transcriber]
        Logger.audioCapture.debug("startAnalyzer: creating analyzer with transcriber only (Silero VAD for detection)")

        // Get best format for the analyzer considering hardware
        let analyzerFormat = await SpeechAnalyzer.bestAvailableAudioFormat(
            compatibleWith: modules,
            considering: hardwareFormat
        )

        if let analyzerFormat {
            Logger.audioCapture.debug("Analyzer format: \(analyzerFormat.sampleRate)Hz, \(analyzerFormat.channelCount)ch")
        } else {
            Logger.audioCapture.warning("bestAvailableAudioFormat returned nil!")
        }

        // Compute max pre-speech buffers based on config.preSpeechPadding
        // Tap buffer is typically 4096 frames at hardware rate
        let analyzerRate = analyzerFormat?.sampleRate ?? hardwareFormat.sampleRate
        let framesPerTap = 4096.0 * (analyzerRate / hardwareFormat.sampleRate)
        let preSpeechFrames = config.preSpeechPadding * analyzerRate
        let maxPreSpeechBuffers = max(1, Int(ceil(preSpeechFrames / framesPerTap)))
        Logger.audioCapture.debug("Pre-speech buffer: \(maxPreSpeechBuffers) buffers (\(self.config.preSpeechPadding)s)")

        // The pipeline converts from the format each buffer brings
        tapPipeline.configure(AudioTapPipeline.Config(
            analyzerFormat: analyzerFormat,
            maxPreSpeechBuffers: maxPreSpeechBuffers
        ))

        // Store hardware format for per-utterance analyzer recreation
        self.storedHardwareFormat = hardwareFormat

        // Create first utterance analyzer
        try await createUtteranceAnalyzer()

        Logger.audioCapture.debug("SpeechAnalyzer pipeline started (Silero VAD active)")
    }

    /// Creates a fresh SpeechTranscriber + SpeechAnalyzer for a single utterance.
    /// Uses the swift-scribe pattern: SpeechAnalyzer(modules:) + start(inputSequence:) + finalizeAndFinishThroughEndOfInput()
    /// Each utterance gets its own transcriber to avoid text accumulation across utterances.
    private func createUtteranceAnalyzer() async throws {
        let (analyzer, inputSequence) = prepareUtteranceAnalyzer()
        try await startUtteranceAnalyzer(analyzer, inputSequence)
    }

    private func prepareUtteranceAnalyzer() -> (SpeechAnalyzer, AsyncStream<AnalyzerInput>) {
        let locale = resolvedLocale ?? Locale.current
        let transcriber = LiveSpeechTranscriber.make(locale: locale)
        self.speechTranscriber = transcriber

        let (inputSequence, continuation) = AsyncStream<AnalyzerInput>.makeStream()
        self.analyzerContinuation = continuation
        tapPipeline.setAnalyzerContinuation(continuation)

        // Init analyzer with modules (no inputSequence at init)
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        self.speechAnalyzer = analyzer

        // Start results consumer BEFORE starting analyzer
        transcriberResultsTask = Task { [weak self] in
            Logger.audioCapture.debug("Transcriber results task started")
            do {
                var resultCount = 0
                for try await result in transcriber.results {
                    resultCount += 1
                    let text = String(result.text.characters)
                    if result.isFinal {
                        Logger.audioCapture.debug("Transcriber #\(resultCount): final '\(text)'")
                    }
                    guard let self, self.speechAnalyzer === analyzer else { break }
                    self.handleTranscriberResult(text: text, isFinal: result.isFinal)
                }
                Logger.audioCapture.debug("Transcriber results stream ended after \(resultCount) results")
            } catch {
                if !Task.isCancelled {
                    Logger.audioCapture.error("SpeechTranscriber error: \(error, privacy: .public)")
                }
            }
        }

        return (analyzer, inputSequence)
    }

    private func startUtteranceAnalyzer(_ analyzer: SpeechAnalyzer, _ inputSequence: AsyncStream<AnalyzerInput>) async throws {
        // Does not block: the analyzer works in the background. With a timeout, because after
        // losing the device `start()` may never return and would leave the FSM in `.restarting` for
        // good. The error reaches the capture's start and becomes `startFailed`, which the table
        // retries.
        try await withThrowingTaskGroup(of: Void.self) { group in
            group.addTask {
                try await analyzer.start(inputSequence: inputSequence)
            }
            group.addTask {
                try await Task.sleep(nanoseconds: 10_000_000_000) // 10s timeout
                Logger.audioCapture.error("SpeechAnalyzer.start timed out (10s)")
                throw CancellationError()
            }
            try await group.next()
            group.cancelAll()
        }

        // Every utterance gets the context of the moment it starts: the session's terms, plus the
        // permission words while a permission is pending. With none, the analyzer runs without a
        // context.
        let contextStrings = analyzerContextStrings
        Logger.audioCapture.info("Utterance analyzer context: \(contextStrings.count) strings (permission mode: \(self.permissionLanguage != nil))")
        if !contextStrings.isEmpty {
            await Self.applyContext(contextStrings, to: analyzer)
        }

        Logger.audioCapture.debug("Utterance analyzer ready (swift-scribe pattern)")
    }

    /// Tears down the current utterance analyzer with proper drain.
    /// Signals end-of-input, waits for analyzer to process remaining audio and emit final results,
    /// then cancels the results consumer. This ensures we get isFinal for the last segment.
    /// Returns false if a pause or a restart replaced the analyzer during the drain.
    private func teardownUtteranceAnalyzer() async -> Bool {
        let draining = speechAnalyzer
        // 1. Signal no more audio input. Buffers already queued in the
        // pipeline may still yield into the finished stream; they are
        // dropped there, which is what finish() means.
        tapPipeline.setAnalyzerContinuation(nil)
        if let continuation = analyzerContinuation {
            continuation.finish()
        }
        analyzerContinuation = nil

        // 2. Wait for analyzer to process remaining audio (with timeout protection)
        if let analyzer = speechAnalyzer {
            do {
                try await withThrowingTaskGroup(of: Void.self) { group in
                    group.addTask {
                        try await analyzer.finalizeAndFinishThroughEndOfInput()
                    }
                    group.addTask {
                        try await Task.sleep(nanoseconds: 5_000_000_000) // 5s timeout
                        throw CancellationError()
                    }
                    // First to finish wins, cancel the other
                    try await group.next()
                    group.cancelAll()
                }
                Logger.audioCapture.debug("Analyzer finalized (remaining audio drained)")
            } catch is CancellationError {
                Logger.audioCapture.warning("Analyzer finalization timed out (5s), forcing teardown")
            } catch {
                Logger.audioCapture.error("Analyzer finalize error: \(error, privacy: .public)")
            }
        }

        guard speechAnalyzer === draining else { return false }
        // 3. Cancel results consumer (final results already received by now)
        transcriberResultsTask?.cancel()
        transcriberResultsTask = nil
        speechAnalyzer = nil
        return true
    }

    /// Stops the SpeechAnalyzer pipeline and resets VAD state
    func stopAnalyzer() {
        transcriberResultsTask?.cancel()
        transcriberResultsTask = nil
        silenceTask?.cancel()
        silenceTask = nil

        analyzerContinuation?.finish()
        analyzerContinuation = nil
        speechAnalyzer = nil
        storedHardwareFormat = nil
        lastVolatileText = ""

        // Drops converters, buffers and the analyzer feed, resets VAD state
        tapPipeline.reset()

        speechState = .idle
        resetUtteranceTiming()
        currentTranscription = ""
        LiveTranscript.shared.dropped()
    }

    // MARK: - Silero VAD Processing

    /// Handles Silero VAD events (speechStart / speechEnd). Inference runs in
    /// the pipeline; this is reached on the main actor.
    func handleVadEvent(_ event: VadStreamEvent) {
        guard !isPaused else { return }

        switch event.kind {
        case .speechStart:
            switch speechState {
            case .idle:
                speechState = .speaking
                speechStartTime = Date()
                voicedDuration = 0
                voicedSegmentStart = speechStartTime
                startMaxUtteranceTimer()
                currentTranscription = ""

                isSpeechDetected = true

                // Flush pre-speech ring to the analyzer and feed live from now on
                tapPipeline.beginLiveFeed()

                onSpeechStart?()
                Logger.audioCapture.notice("Speech started (Silero VAD)")

            case .gracePeriod:
                // Speech resumed during grace period — cancel timer, back to speaking
                silenceTask?.cancel()
                silenceTask = nil
                speechState = .speaking
                voicedSegmentStart = Date()
                isSpeechDetected = true
                Logger.audioCapture.debug("Speech resumed during grace period (Silero VAD)")

            case .speaking:
                break // Already speaking
            }

        case .speechEnd:
            guard speechState == .speaking else { return }
            closeVoicedSegment()
            speechState = .gracePeriod
            isSpeechDetected = false
            Logger.audioCapture.debug("Speech end detected (Silero VAD), starting grace period")
            startSilenceTimer()
        }
    }

    // MARK: - Speech State Machine (transcriber text accumulation, driven by Silero VAD)

    /// Handles SpeechTranscriber result — accumulates text during active speech
    func handleTranscriberResult(text: String, isFinal: Bool) {
        guard !isPaused else { return }

        // Only accumulate text when speech is active (speaking or grace period)
        guard speechState == .speaking || speechState == .gracePeriod else { return }

        if isFinal {
            let trimmedText = text.trimmingCharacters(in: .whitespaces)
            guard !trimmedText.isEmpty else { return }
            if currentTranscription.isEmpty {
                currentTranscription = trimmedText
            } else {
                currentTranscription += " " + trimmedText
            }
            lastVolatileText = ""
            Logger.audioCapture.debug("Final segment: '\(trimmedText)'")
        } else {
            // Keep latest volatile text as fallback (in case no isFinal arrives before drain)
            lastVolatileText = text
        }
        LiveTranscript.shared.update(currentTranscription + " " + lastVolatileText)
    }

    /// Starts the silence grace period timer (after Silero speechEnd)
    private func startSilenceTimer() {
        silenceTask?.cancel()
        // In recording mode the shorter silence applies, since a long wait shows on video. A
        // dictation still waits its minimum. Decided per timer, so it follows the mode.
        let silenceDuration = config.silenceToEnd(
            voicedSeconds: voicedDuration,
            recordingModeArmed: Self.recordingModeArmed
        )

        silenceTask = Task { [weak self] in
            do {
                try await Task.sleep(nanoseconds: UInt64(silenceDuration * 1_000_000_000))
            } catch {
                return // Cancelled
            }

            guard let self = self else { return }
            await self.confirmSpeechEnd()
        }
    }

    private func closeVoicedSegment() {
        guard let start = voicedSegmentStart else { return }
        voicedDuration += Date().timeIntervalSince(start)
        voicedSegmentStart = nil
    }

    private func resetUtteranceTiming() {
        speechStartTime = nil
        voicedDuration = 0
        voicedSegmentStart = nil
        maxUtteranceTask?.cancel()
        maxUtteranceTask = nil
    }

    private func startMaxUtteranceTimer() {
        maxUtteranceTask?.cancel()
        let limit = config.maxUtteranceDuration
        maxUtteranceTask = Task { [weak self] in
            do {
                try await Task.sleep(nanoseconds: UInt64(limit * 1_000_000_000))
            } catch {
                return
            }
            await self?.confirmUtteranceAtCap()
        }
    }

    /// The utterance reached `maxUtteranceDuration` with the VAD still hearing
    /// speech (or noise taken for it): it is confirmed with what was transcribed.
    /// What is said afterwards is lost while the agent works, as on Android.
    private func confirmUtteranceAtCap() async {
        // Cleared before confirming so `resetUtteranceTiming` does not cancel
        // this task: a cancelled task would cut short the analyzer's drain.
        maxUtteranceTask = nil
        guard !isPaused, speechState != .idle else { return }
        silenceTask?.cancel()
        silenceTask = nil
        closeVoicedSegment()
        speechState = .gracePeriod
        isSpeechDetected = false
        Logger.audioCapture.info("Utterance reached the \(Int(self.config.maxUtteranceDuration))s cap, confirming")
        await confirmSpeechEnd()
    }

    /// Confirms speech end after grace period timer expires
    /// Tears down the utterance analyzer, collects isFinal + volatile text,
    /// delivers it, and creates a fresh analyzer for the next utterance
    private func confirmSpeechEnd() async {
        guard speechState == .gracePeriod else { return }

        // Not cancelled when it is the caller (it clears itself first): during
        // the drain below the state is still gracePeriod, and the cap must not
        // confirm the same utterance twice.
        maxUtteranceTask?.cancel()
        maxUtteranceTask = nil

        let duration = speechStartTime.map { Date().timeIntervalSince($0) } ?? 0

        // Keep gracePeriod during drain so handleTranscriberResult accepts isFinal from finalizeAndFinish
        isSpeechDetected = false
        silenceTask = nil
        lastSpeechConfirmedAt = Date()

        // Teardown current utterance analyzer (drain remaining audio for final results)
        guard await teardownUtteranceAnalyzer() else { return }

        speechState = .idle

        guard duration >= config.minSpeechDuration else {
            let durationStr = String(format: "%.2f", duration)
            Logger.audioCapture.debug("Speech too short (\(durationStr)s), discarding")
            currentTranscription = ""
            lastVolatileText = ""
            LiveTranscript.shared.dropped()
            resetUtteranceTiming()
            // Before the analyzer is made: speech may start again meanwhile.
            onSpeechDiscarded?()
            try? await createUtteranceAnalyzer()
            return
        }

        // Append any pending volatile text (last segment that never got isFinal)
        if !lastVolatileText.isEmpty {
            let trimmedVolatile = lastVolatileText.trimmingCharacters(in: .whitespaces)
            if !trimmedVolatile.isEmpty {
                if currentTranscription.isEmpty {
                    currentTranscription = trimmedVolatile
                } else {
                    currentTranscription += " " + trimmedVolatile
                }
                Logger.audioCapture.debug("Appended volatile fallback: '\(trimmedVolatile)'")
            }
        }
        lastVolatileText = ""

        var finalText = currentTranscription.trimmingCharacters(in: .whitespacesAndNewlines)

        // Strip leading periods/commas (artifact from gated audio — transcriber has no prior context)
        while let first = finalText.first, first == "." || first == "," {
            finalText.removeFirst()
        }
        finalText = finalText.trimmingCharacters(in: .whitespacesAndNewlines)

        // Discard transcriptions that are only punctuation (noise/echo artifacts)
        let textWithoutPunctuation = finalText.trimmingCharacters(in: .punctuationCharacters.union(.whitespacesAndNewlines))
        #if os(iOS)
        if UIApplication.shared.applicationState != .active {
            Logger.audioCapture.notice("Background transcription usable=\(!textWithoutPunctuation.isEmpty) dataAvailable=\(UIApplication.shared.isProtectedDataAvailable)")
        }
        #endif
        if textWithoutPunctuation.isEmpty {
            let durationStr = String(format: "%.2f", duration)
            Logger.audioCapture.debug("Speech discarded (punctuation only, \(durationStr)s): '\(finalText)'")
            currentTranscription = ""
            LiveTranscript.shared.dropped()
            resetUtteranceTiming()
            onSpeechDiscarded?()
            try? await createUtteranceAnalyzer()
            return
        }

        let durationStr = String(format: "%.2f", duration)
        Logger.audioCapture.debug("Speech confirmed (\(durationStr)s): \(finalText)")

        onSpeechEnd?()

        if !finalText.isEmpty {
            // The bubble shows the text as it will be sent, until the voice FSM sends or drops it.
            LiveTranscript.shared.update(finalText)
            pendingTranscription = finalText
            onAudioReady?([])  // Trigger FSM .speechEnded → .transcribeAudio
        }

        currentTranscription = ""
        resetUtteranceTiming()

        // Create fresh analyzer for the next utterance
        do {
            try await createUtteranceAnalyzer()
        } catch {
            Logger.audioCapture.error("Failed to create utterance analyzer: \(error, privacy: .public)")
        }
    }

    // MARK: - Contextual Strings

    /// The engine's voice terms of the session the voice now speaks to. They apply from the
    /// next utterance analyzer: the utterance in flight keeps its context, so a rename or a
    /// session switch mid-sentence never cuts or restarts it.
    public func setSessionTerms(_ terms: [String]) {
        guard terms != sessionTerms else { return }
        sessionTerms = terms
        Logger.audioCapture.debug("Session voice terms: \(terms.count), from the next utterance")
    }

    /// Permission mode: the localized permission words go before the session's terms.
    /// Unlike the terms, it also applies to the analyzer in flight, since the answer to the
    /// permission may be the utterance that is starting right now.
    public func setPermissionContext(language: String?) {
        guard let language else { return }
        permissionLanguage = language
        applyContextToCurrentAnalyzer()
    }

    /// Leaves the permission mode: the context goes back to the session's terms alone.
    public func clearPermissionContext() {
        permissionLanguage = nil
        applyContextToCurrentAnalyzer()
    }

    private func applyContextToCurrentAnalyzer() {
        guard let analyzer = speechAnalyzer else { return }
        let strings = analyzerContextStrings
        Task {
            await Self.applyContext(strings, to: analyzer)
            Logger.audioCapture.debug("Context of the current analyzer: \(strings.count) strings")
        }
    }

    /// Sets `strings` as the analyzer's contextual strings, or no context at all when there
    /// are none (never an empty list under a tag). A failure only costs the bias, so it is
    /// logged and the utterance goes on.
    private static func applyContext(_ strings: [String], to analyzer: SpeechAnalyzer) async {
        let context = AnalysisContext()
        if !strings.isEmpty {
            context.contextualStrings = [.general: strings]
        }
        do {
            try await analyzer.setContext(context)
        } catch {
            Logger.audioCapture.error("SpeechAnalyzer.setContext failed (\(strings.count) strings): \(error, privacy: .public)")
        }
    }

    // MARK: - Permissions

    private func updatePermissionStatus() {
        #if os(macOS)
        let status = AVCaptureDevice.authorizationStatus(for: .audio)
        hasPermission = (status == .authorized)
        #else
        hasPermission = AVAudioApplication.shared.recordPermission == .granted
        #endif
    }

    public func requestPermission() async -> Bool {
        #if os(macOS)
        return await withCheckedContinuation { continuation in
            AVCaptureDevice.requestAccess(for: .audio) { granted in
                Task { @MainActor in
                    self.hasPermission = granted
                    continuation.resume(returning: granted)
                }
            }
        }
        #else
        return await withCheckedContinuation { continuation in
            AVAudioApplication.requestRecordPermission { granted in
                Task { @MainActor in
                    self.hasPermission = granted
                    continuation.resume(returning: granted)
                }
            }
        }
        #endif
    }

    // MARK: - Recording Control

    /// Starts recording. Returns once the start has succeeded or failed.
    public func startRecording() async {
        guard hasPermission else {
            errorMessage = L10n.noMicPermission
            return
        }

        guard isVadReady else {
            errorMessage = L10n.vadNotInitialized
            return
        }

        guard !isRecording else {
            Logger.audioCapture.debug("Already recording, skipping start")
            return
        }

        // The FSM runs the start (`.startCapture` effect); its outcome is awaited here. The
        // effect's Task cannot run until this synchronous scope releases the main actor, so the
        // append is always in time.
        await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
            if routeController.send(.startRequested(origin: .user)) {
                startWaiters.append(continuation)
            } else {
                // Not startable now (restart or suspension in progress): the FSM already has the
                // capture in hand, so the caller is not held.
                continuation.resume()
            }
        }
    }

    /// Starts the session and the engine. Call it only from the FSM's `.startCapture` effect, which
    /// has already applied the Bluetooth cooldown in `allowBluetooth`. `generation` ties the start
    /// to its cycle: if another supersedes it while waiting for the hardware, the engine is torn
    /// down without being published (see `startGeneration`).
    func performStartCapture(allowBluetooth: Bool, generation: Int? = nil) async {
        guard hasPermission else {
            errorMessage = L10n.noMicPermission
            return
        }

        guard isVadReady else {
            errorMessage = L10n.vadNotInitialized
            return
        }

        guard !isRecording else {
            Logger.audioCapture.debug("Already recording, skipping start")
            return
        }

        do {
            // `setCategory` and `setActive` can block for seconds (a change of Bluetooth route), so
            // they run off the main thread.
            #if os(iOS)
            Logger.audioCapture.debug("iOS: Configuring audio session...")
            // Without Bluetooth (reclaim cooldown) clearing the preferred input is not enough: every
            // `setActive(true)` with HFP allowed counts as a claim for automatic switching, and iOS
            // would take the AirPods back from the other device. Without HFP in the category it
            // cannot.
            //
            // `.bluetoothHighQualityRecording` asks for wideband audio on the accessories that
            // support it, instead of HFP's telephone quality. It is unrelated to the microphone
            // modes (Voice Isolation, Wide Spectrum), which only the user can choose, in Control
            // Center. The mode stays `.default` because `.voiceChat` plays quieter.
            let sessionOptions: AVAudioSession.CategoryOptions = allowBluetooth
                ? [.defaultToSpeaker, .allowBluetoothHFP, .bluetoothHighQualityRecording]
                : [.defaultToSpeaker]

            // On the serial `audioEngineQueue`: after a quick stop and start, concurrent queues
            // could run the stop's `setActive(false)` after this `setActive(true)` and deactivate
            // the session under the new engine.
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                audioEngineQueue.async {
                    do {
                        let audioSession = AVAudioSession.sharedInstance()
                        try audioSession.setCategory(.playAndRecord, mode: .default, options: sessionOptions)
                        try audioSession.setActive(true, options: .notifyOthersOnDeactivation)
                        continuation.resume()
                    } catch {
                        continuation.resume(throwing: error)
                    }
                }
            }

            let audioSession = AVAudioSession.sharedInstance()
            if allowBluetooth {
                selectBluetoothInputIfAvailable(audioSession)
            } else {
                // Let iOS choose the route.
                try? audioSession.setPreferredInput(nil)
                Logger.audioCapture.info("iOS: Starting without Bluetooth selection (reclaim cooldown active)")
            }

            Logger.audioCapture.info("iOS: Audio session configured")
            #endif

            #if os(macOS)
            // Without any input device (a Mac mini with no microphone) the input node can report a
            // canonical format that looks valid; it would pass the check below and `installTap`
            // would raise an NSException that Swift cannot catch. Ask the HAL before touching the
            // engine.
            guard currentDefaultInputDeviceID() != nil else {
                errorMessage = L10n.micNotAvailable
                Logger.audioCapture.error("macOS: No default input device — aborting capture start")
                return
            }
            #endif

            // A new engine each time, so its formats are never stale. All its HAL work (reading
            // formats, installing the tap, starting) runs on `audioEngineQueue`, because it can
            // block for seconds with a Bluetooth device in transition.
            let engine = AVAudioEngine()

            let (hardwareInputFormat, initialOutputFormat) = await readInputFormats(of: engine)
            var hardwareFormat = initialOutputFormat
            Logger.audioCapture.debug("Hardware format: \(hardwareFormat.sampleRate)Hz, \(hardwareFormat.channelCount) ch (input scope: \(hardwareInputFormat.sampleRate)Hz, \(hardwareInputFormat.channelCount) ch)")

            guard Self.isUsableHardwareFormat(hardwareFormat), Self.isUsableHardwareFormat(hardwareInputFormat) else {
                errorMessage = L10n.micNotAvailable
                Logger.audioCapture.error("Invalid hardware format!")
                return
            }

            // Start SpeechAnalyzer pipeline
            if speechTranscriber != nil {
                try await startAnalyzer(hardwareFormat: hardwareFormat)
            }

            // Read the format again just before installing the tap: with Bluetooth the device may
            // have changed since the first read, and the tap would get a mismatched or invalid
            // format.
            let (freshInputFormat, freshFormat) = await readInputFormats(of: engine)
            if Self.isUsableHardwareFormat(freshFormat) && Self.isUsableHardwareFormat(freshInputFormat) && freshFormat != hardwareFormat {
                Logger.audioCapture.info("Hardware format changed: \(hardwareFormat.sampleRate)Hz/\(hardwareFormat.channelCount)ch → \(freshFormat.sampleRate)Hz/\(freshFormat.channelCount)ch")
                hardwareFormat = freshFormat
                if speechTranscriber != nil {
                    stopAnalyzer()
                    try await startAnalyzer(hardwareFormat: hardwareFormat)
                }
            }

            // During Bluetooth transitions the input node's own format can be invalid, which makes
            // `installTap` raise an NSException. The standard format (Float32, deinterleaved) is
            // always compatible.
            guard let tapFormat = AVAudioFormat(
                standardFormatWithSampleRate: hardwareFormat.sampleRate,
                channels: hardwareFormat.channelCount
            ) else {
                Logger.audioCapture.error("Failed to create standard format for tap")
                errorMessage = L10n.micNotAvailable
                return
            }

            // Only CPU work, no HAL: done before building the graph.
            let playback = makeTonePlaybackResources()

            // The tap only copies the buffer and queues it in the pipeline. Everything a restart
            // changes at the same time (converters, pre-speech audio, continuation) lives on the
            // pipeline's serial queue: touched from the tap thread it would be a use after free on
            // a disconnection, and on main every UI stall would delay the VAD.
            let pipeline = tapPipeline
            let tapBlock: AVAudioNodeTapBlock = { buffer, _ in
                pipeline.ingest(buffer)
            }

            Logger.audioCapture.debug("Installing audio tap and starting engine...")
            try await startEngine(engine, tapFormat: tapFormat, tapBlock: tapBlock, playback: playback,
                                  inputMuted: Self.systemInputMuted(userMuted: inputMuted, capturing: true,
                                                                    takeOpen: Self.hasOpenSegment))

            // Superseded while starting (a stop, or the next cycle's start). Publishing this engine
            // would overwrite the current one (two live engines with two taps) or reopen the
            // microphone with voice already off, so it is torn down.
            if let generation, generation != startGeneration {
                Logger.audioCapture.info("Start superseded mid-bring-up (gen \(generation) != \(self.startGeneration)) — tearing down orphan engine")
                let orphan = engine
                audioEngineQueue.async {
                    orphan.inputNode.removeTap(onBus: 0)
                    orphan.stop()
                }
                return
            }

            // Published only once the start has succeeded.
            audioEngine = engine
            if let playback {
                playerNode = playback.player
                ttsPlayerNode = playback.ttsPlayer
                toneFormat = playback.format
                readyToneBuffer = playback.ready
                sentToneBuffer = playback.sent
                toolToneBuffer = playback.tool
                processingToneBuffer = playback.processing
                reconnectToneBuffer = playback.reconnect
                sessionDoneToneBuffer = playback.sessionDone
                listeningClosedToneBuffer = playback.listeningClosed
                bluetoothWakeBuffer = playback.wake
            }
            hasPlayedFirstTone = false
            // Muted before the engine starts (`startEngine`), and again now that the engine is published, so a
            // mute that changed meanwhile wins.
            applyInputMute()

            Logger.audioCapture.debug("Engine running: \(engine.isRunning)")

            #if os(iOS)
            if let silentBuffer = bluetoothWakeBuffer {
                Logger.audioCapture.debug("iOS: Playing silent buffer to activate audio graph")
                scheduleWake(silentBuffer)
            }
            #endif

            isRecording = true
            errorMessage = nil
            micHeldByOtherApp = false
            startWatchdog()

            #if os(macOS)
            // Detects an unplugged device without waiting for the watchdog.
            registerDeviceAliveListener()
            #endif

            #if os(iOS)
            let currentRoute = AVAudioSession.sharedInstance().currentRoute
            let inputNames = currentRoute.inputs.map { $0.portName }.joined(separator: ", ")
            let outputNames = currentRoute.outputs.map { $0.portName }.joined(separator: ", ")
            Logger.audioCapture.debug("iOS: Inputs: \(inputNames)")
            Logger.audioCapture.debug("iOS: Outputs: \(outputNames)")
            #endif

            Logger.audioCapture.info("Recording started and ready")
            // The rest of a start (handoff check, known Bluetooth inputs, ready tone after a
            // restart) is up to the FSM when it receives `startSucceeded`.

        } catch is EngineStartError {
            errorMessage = L10n.micNotAvailable
            Logger.audioCapture.error("Input device disappeared before tap install — aborting capture start")
        } catch {
            let nsError = error as NSError
            let status = OSStatus(nsError.code)
            Logger.audioCapture.error("Error starting audio: \(error, privacy: .public) (status=\(status, privacy: .public))")

            // Typical CoreAudio errors when another app holds the microphone (FaceTime, hog mode)
            // or the device is in a state where the AudioUnit cannot be initialized:
            //   -10875 kAudioUnitErr_FailedInitialization
            //   -10851 kAudioUnitErr_InvalidPropertyValue
            //   -10877 kAudioUnitErr_InvalidElement
            switch status {
            case -10875, -10851, -10877:
                errorMessage = L10n.micInUseByOtherApp
                micHeldByOtherApp = true
                // Not notified here: the FSM does it on `startFailed(micHeld:)`.
            default:
                errorMessage = L10n.errorStartingAudio(error: error.localizedDescription)
            }
        }
    }

    /// Stops recording. The returned samples are always empty.
    @discardableResult
    public func stopRecording() -> [Float] {
        stopWatchdog()

        // Invalidates any start in flight: when `performStartCapture` comes back from the hardware
        // it sees another generation and tears down without publishing, instead of reopening the
        // microphone after the stop.
        startGeneration += 1
        resumeStartWaiters()

        // Safety net: finish an audio-only take left open without `stopRecordingSegment()`, so that
        // no AVAssetWriter is left half written. A take with video is closed apart, through
        // `SessionVideoRecordingHook.recorder`.
        if let writer = takeCurrentWriter() {
            Self.hasOpenSegment = false
            SessionRecordingMixer.finalizeAudioOnlyTake(writer)
        }

        #if os(macOS)
        removeDeviceAliveListener()
        #endif

        stopAnalyzer()

        let capturedPlayer = playerNode
        let capturedTTSPlayer = ttsPlayerNode
        let capturedEngine = audioEngine
        playerNode = nil
        ttsPlayerNode = nil
        audioEngine = nil
        isTTSPlaying = false
        ttsPlaybackCut = true

        let capturedPBEngine = playbackOnlyEngine
        let capturedPBPlayer = playbackOnlyPlayer
        playbackOnlyEngine = nil
        playbackOnlyPlayer = nil

        // These calls can block on AVAudioEngine's internal lock, so they run on the engine's
        // serial queue and not on main.
        if capturedPlayer != nil || capturedTTSPlayer != nil || capturedEngine != nil {
            audioEngineQueue.async {
                capturedPlayer?.stop()
                capturedTTSPlayer?.stop()
                capturedEngine?.inputNode.removeTap(onBus: 0)
                if let player = capturedPlayer {
                    capturedEngine?.detach(player)
                }
                if let ttsPlayer = capturedTTSPlayer {
                    capturedEngine?.detach(ttsPlayer)
                }
                capturedEngine?.stop()

                capturedPBPlayer?.stop()
                capturedPBEngine?.stop()
            }
        }
        // With no capture the app's input is not muted (`systemInputMuted`), after the teardown on the same queue.
        applyInputMute()

        // Cancels the FSM's pending timers, so no restart fires later. Unless the FSM was already
        // idle, it also deactivates the iOS session even if the engine is gone: otherwise a car's
        // hands-free believes a call is still active. The serial queue runs that after the teardown
        // above.
        routeController.send(.stopRequested)

        audioConverter = nil
        readyToneBuffer = nil
        sentToneBuffer = nil
        toolToneBuffer = nil
        processingToneBuffer = nil
        reconnectToneBuffer = nil
        sessionDoneToneBuffer = nil
        listeningClosedToneBuffer = nil
        bluetoothWakeBuffer = nil
        toneFormat = nil
        hasPlayedFirstTone = false

        isRecording = false
        audioLevel = 0
        isSpeechDetected = false
        pendingTranscription = nil  // Clear on full stop to avoid phantom messages

        Logger.audioCapture.info("Recording stopped")

        return []
    }

    /// Drops the engine when the app no longer needs audio.
    public func releaseEngine() {
        if isRecording {
            _ = stopRecording()
        }
        audioEngine = nil
        Logger.audioCapture.info("Audio engine released")
    }

    /// Freezes the capture and returns what has been transcribed so far (final segments plus the
    /// last volatile one). For when the context of the capture disappears mid-sentence, such as a
    /// session switch before the VAD hears silence: pausing alone would lose that audio.
    ///
    /// It does not wait for SpeechAnalyzer to drain, which would race with the activation of the
    /// new session on the same engine. The words after the last result are lost, but most of the
    /// message is kept.
    ///
    /// Returns nil if the speech is shorter than `minSpeechDuration` or the text is empty or only
    /// punctuation, as in `confirmSpeechEnd`.
    @discardableResult
    public func snapshotCurrentUtterance() -> String? {
        let stateStr = String(describing: speechState)
        Logger.audioCapture.debug("snapshotCurrentUtterance called, speechState=\(stateStr, privacy: .public)")
        guard speechState == .speaking || speechState == .gracePeriod else {
            Logger.audioCapture.debug("snapshot skipped: speechState is \(stateStr, privacy: .public)")
            return nil
        }

        // Stop feeding the analyzer at once.
        isPaused = true
        silenceTask?.cancel()
        silenceTask = nil

        let duration = speechStartTime.map { Date().timeIntervalSince($0) } ?? 0

        var accumulated = currentTranscription
        let volatile = lastVolatileText.trimmingCharacters(in: .whitespaces)
        if !volatile.isEmpty {
            accumulated = accumulated.isEmpty ? volatile : (accumulated + " " + volatile)
        }
        Logger.audioCapture.debug("snapshot accumulated='\(accumulated, privacy: .public)' duration=\(String(format: "%.2f", duration))s currentTranscription='\(self.currentTranscription, privacy: .public)' volatile='\(self.lastVolatileText, privacy: .public)'")

        // Ready for the next capture.
        speechState = .idle
        isSpeechDetected = false
        currentTranscription = ""
        lastVolatileText = ""
        resetUtteranceTiming()
        lastSpeechConfirmedAt = Date()

        tapPipeline.endLiveFeed()

        // Rebuild the utterance analyzer without holding the caller.
        Task { [weak self] in
            guard let self else { return }
            guard await self.teardownUtteranceAnalyzer() else { return }
            try? await self.createUtteranceAnalyzer()
        }

        guard duration >= config.minSpeechDuration else {
            let durationStr = String(format: "%.2f", duration)
            Logger.audioCapture.debug("Snapshot discarded (too short: \(durationStr)s)")
            return nil
        }

        var finalText = accumulated.trimmingCharacters(in: .whitespacesAndNewlines)
        while let first = finalText.first, first == "." || first == "," {
            finalText.removeFirst()
        }
        finalText = finalText.trimmingCharacters(in: .whitespacesAndNewlines)

        let textWithoutPunctuation = finalText.trimmingCharacters(in: .punctuationCharacters.union(.whitespacesAndNewlines))
        if textWithoutPunctuation.isEmpty {
            Logger.audioCapture.debug("Snapshot discarded (punctuation only): '\(finalText)'")
            return nil
        }

        let durationStr = String(format: "%.2f", duration)
        Logger.audioCapture.debug("Snapshot preserved (\(durationStr)s): \(finalText)")
        return finalText
    }

    /// Muting also drops an utterance already confirmed and not yet taken.
    private func discardMutedUtterance() {
        pendingTranscription = nil
        LiveTranscript.shared.dropped()
        pauseProcessing()
    }

    /// Pauses the processing; audio is still captured, for the tones. Drops the utterance in
    /// progress, if any, with its words: a pause is a gap in the audio, so what is heard after it
    /// is a new utterance.
    public func pauseProcessing() {
        isPaused = true
        silenceTask?.cancel()
        silenceTask = nil
        isSpeechDetected = false
        tapPipeline.discardHeardAudio()
        if speechState != .idle { discardUtterance() }
        Logger.audioCapture.debug("Processing paused")
    }

    /// Ends the utterance without draining its words into this or the next turn.
    private func discardUtterance() {
        speechState = .idle
        currentTranscription = ""
        lastVolatileText = ""
        resetUtteranceTiming()
        LiveTranscript.shared.dropped()
        guard let old = speechAnalyzer else { return }
        transcriberResultsTask?.cancel()
        analyzerContinuation?.finish()
        // Install the new input synchronously so even an immediate resume feeds only it.
        let (fresh, input) = prepareUtteranceAnalyzer()
        Task { await old.cancelAndFinishNow() }
        Task {
            guard speechAnalyzer === fresh else { return }
            do {
                try await startUtteranceAnalyzer(fresh, input)
            } catch {
                Logger.audioCapture.error("Failed to start analyzer after a discarded utterance: \(error, privacy: .public)")
            }
        }
    }

    public func resumeProcessing() {
        isPaused = false
        #if os(iOS)
        if UIApplication.shared.applicationState != .active { logCaptureProgress("resumed") }
        #endif
        Logger.audioCapture.debug("Processing resumed")
    }

    public func unloadVAD() {
        guard isVadReady else { return }
        stopAnalyzer()
        speechTranscriber = nil
        // Release reserved locale
        if let locale = resolvedLocale {
            Task {
                await AssetInventory.release(reservedLocale: locale)
                Logger.audioCapture.info("Locale released: \(locale.identifier(.bcp47), privacy: .public)")
            }
        }
        resolvedLocale = nil
        vadManager = nil
        tapPipeline.detachVad()
        isVadReady = false
        Logger.audioCapture.info("VAD unloaded")
    }

    // MARK: - Engine Lifecycle Helpers (audioEngineQueue)

    /// The input device does not exist or disappeared before installing the tap (with the hardware
    /// at 0 Hz `installTap` raises an NSException that Swift cannot catch).
    private enum EngineStartError: Error {
        case noInputDevice
    }

    /// Reads the input node's formats on the audio queue, since the HAL can block for seconds with
    /// a Bluetooth device in transition. The input scope is the hardware's real format (0 Hz and 0
    /// channels without a microphone). The output scope is the base of the tap's format, but
    /// without a microphone it can report a canonical format that looks valid (44.1 kHz, 2
    /// channels), so it does not tell whether there is one.
    private func readInputFormats(of engine: AVAudioEngine) async -> (hardware: AVAudioFormat, output: AVAudioFormat) {
        await withCheckedContinuation { continuation in
            audioEngineQueue.async {
                let node = engine.inputNode
                continuation.resume(returning: (node.inputFormat(forBus: 0), node.outputFormat(forBus: 0)))
            }
        }
    }

    #if os(iOS)
    /// Queues the wake's silence and returns. Synchronous on purpose: in an async function the compiler
    /// offers the `scheduleBuffer` that waits until the buffer has played, which would hold the start back.
    private func scheduleWake(_ buffer: AVAudioPCMBuffer) {
        playerNode?.scheduleBuffer(buffer, at: nil, options: [], completionHandler: nil)
    }
    #endif

    private nonisolated static func isUsableHardwareFormat(_ format: AVAudioFormat) -> Bool {
        format.sampleRate > 0 && !format.sampleRate.isNaN && format.channelCount > 0
    }

    /// Installs the tap, builds the playback graph and starts the engine, all on the audio queue:
    /// these are the calls that hold the HAL's locks longest.
    private func startEngine(
        _ engine: AVAudioEngine,
        tapFormat: AVAudioFormat,
        tapBlock: @escaping AVAudioNodeTapBlock,
        playback: TonePlaybackResources?,
        inputMuted: Bool
    ) async throws {
        try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
            audioEngineQueue.async { [self] in
                // Last check, on the queue that installs the tap: the device may have disappeared
                // during the async hops since the earlier ones, and `installTap` on invalid
                // hardware aborts the process instead of failing.
                guard Self.isUsableHardwareFormat(engine.inputNode.inputFormat(forBus: 0)) else {
                    continuation.resume(throwing: EngineStartError.noInputDevice)
                    return
                }

                // The input node takes one tap per bus, so in recording mode the take's forwarder
                // is chained before the transcription block. The take's file is opened and closed
                // later (`openNewSegmentFiles`), so a take can start at any time without
                // reinstalling the tap or restarting the engine.
                var inputBlock = tapBlock
                if Self.recordingModeArmed {
                    let recorder = MicSegmentForwarder(
                        isTTSPlaying: { [weak self] in self?.isTTSPlayingMirror ?? false },
                        outputCanLeakIntoMic: { [weak self] in self?.outputCanLeakIntoMicMirror ?? true },
                        onOutput: { [weak self] buffer, hostTime in
                            if let appendMic = SessionVideoRecordingHook.appendMic {
                                appendMic(buffer, hostTime)
                            } else {
                                self?.currentTakeWriter?.submitMic(buffer)
                            }
                        }
                    )
                    inputBlock = { buffer, time in
                        recorder.append(buffer)
                        tapBlock(buffer, time)
                    }
                    self.recordingTapFormat = tapFormat
                } else {
                    self.recordingTapFormat = nil
                }
                engine.inputNode.installTap(onBus: 0, bufferSize: 4096, format: tapFormat, block: inputBlock)

                if let playback {
                    engine.attach(playback.player)
                    engine.connect(playback.player, to: engine.mainMixerNode, format: playback.format)
                    // Its own node, to control TTS apart from the tones. The format is provisional:
                    // `playTTSAudio` reconnects it with the buffer's.
                    engine.attach(playback.ttsPlayer)
                    engine.connect(playback.ttsPlayer, to: engine.mainMixerNode, format: playback.format)
                }

                engine.prepare()
                #if os(iOS)
                // A capture started with the mic muted records nothing from its first buffer.
                if inputMuted { try? AVAudioApplication.shared.setInputMuted(true) }
                #endif
                do {
                    try engine.start()
                    playback?.player.play()
                    playback?.ttsPlayer.play()
                    self.installOutputRecordingTapIfArmed(on: engine)
                    // If the engine restarts mid-take (a route change), reopen the segment at once
                    // with a new stamp instead of losing the rest of the take.
                    if Self.recordingModeArmed && Self.hasOpenSegment {
                        self.openNewSegmentFiles()
                    }
                    continuation.resume()
                } catch {
                    engine.inputNode.removeTap(onBus: 0)
                    continuation.resume(throwing: error)
                }
            }
        }
    }
}

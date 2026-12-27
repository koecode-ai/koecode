// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What this device's notifications sound like, and the test notification of Settings ›
// Notifications. Which alerts there are is the engine's decision (`EngineAlertPresenter`).

import Foundation
import os
import UserNotifications

// MARK: - Preferences

/// Keep the existing key for waiting alerts so explicit choices survive upgrades.
enum NotificationPreferences {
    nonisolated static let soundKey = "notificationSound"
    nonisolated static let otherKey = "notificationOtherSound"
    nonisolated static let previewID = "koecode.sound-preview"

    nonisolated static func sound(_ defaults: UserDefaults = .standard, informational: Bool = false) -> NotificationSoundChoice {
        let key = informational ? otherKey : soundKey
        return NotificationSoundChoice(rawValue: defaults.string(forKey: key) ?? "") ?? (informational ? .soft : .chime)
    }

    @discardableResult
    static func prepare(_ waiting: NotificationSoundChoice = sound(),
                        _ other: NotificationSoundChoice = sound(informational: true)) -> Bool {
        let choices = [waiting, other]
        for choice in choices where choice.fileName != nil {
            guard NotificationSoundChoice.installTone(choice) else { return false }
        }
        #if os(iOS)
        if PushKeychain.bundleGroup != nil {
            guard let data = try? JSONEncoder().encode(choices.map { $0.fileName ?? $0.rawValue }) else { return false }
            return PushKeychain().setItem(data, account: SharedAlertSounds.account)
        }
        #endif
        return true
    }

    static func preview(_ choice: NotificationSoundChoice) async throws {
        guard let sound = choice.sound else { return }
        let content = UNMutableNotificationContent()
        content.sound = sound
        try await UNUserNotificationCenter.current().add(.init(identifier: previewID, content: content, trigger: nil))
    }
}

// MARK: - Sounds

/// The short list of alert sounds. Besides the system's own, a few tones the app writes once
/// into its `Library/Sounds`, where the notification center looks for named sounds on both
/// platforms (the app ships no sound files).
nonisolated enum NotificationSoundChoice: String, CaseIterable, Identifiable {
    case standard
    case chime
    case ping
    case soft
    case silent

    var id: String { rawValue }

    var displayName: String {
        switch self {
        case .standard: L10n.notificationSoundStandard
        case .chime: L10n.notificationSoundChime
        case .ping: L10n.notificationSoundPing
        case .soft: L10n.notificationSoundSoft
        case .silent: L10n.notificationSoundSilent
        }
    }

    /// The notes of a generated tone: (frequency in Hz, seconds).
    var notes: [(Double, Double)] {
        switch self {
        case .chime: [(784, 0.14), (1175, 0.30)]
        case .ping: [(1568, 0.22)]
        case .soft: [(523, 0.18), (659, 0.28)]
        case .standard, .silent: []
        }
    }

    var fileName: String? { notes.isEmpty ? nil : "koecode-\(rawValue).wav" }

    /// The sound for a notification's content; nil is silent.
    var sound: UNNotificationSound? {
        switch self {
        case .standard: return .default
        case .silent: return nil
        default:
            guard let fileName, Self.installTone(self) else { return .default }
            return UNNotificationSound(named: UNNotificationSoundName(fileName))
        }
    }

    static var soundsDirectory: URL? {
        FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask).first?
            .appendingPathComponent("Sounds", isDirectory: true)
    }

    /// Writes the tone's file unless it is there already; false when it cannot be written.
    @discardableResult
    static func installTone(_ choice: NotificationSoundChoice) -> Bool {
        guard let fileName = choice.fileName, let directory = soundsDirectory else { return false }
        let url = directory.appendingPathComponent(fileName)
        if FileManager.default.fileExists(atPath: url.path) { return true }
        do {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            try wav(notes: choice.notes).write(to: url, options: .atomic)
            return true
        } catch {
            Logger.notifications.error("Could not write tone \(fileName, privacy: .public): \(error.localizedDescription, privacy: .public)")
            return false
        }
    }

    /// A 16-bit mono PCM WAV of sine notes, each faded in and out so it does not click.
    static func wav(notes: [(Double, Double)], sampleRate: Int = 22_050) -> Data {
        var samples: [Int16] = []
        for (frequency, duration) in notes {
            let count = Int(Double(sampleRate) * duration)
            for i in 0..<count {
                let t = Double(i) / Double(sampleRate)
                let attack = min(1, Double(i) / (Double(sampleRate) * 0.01))
                let release = 1 - Double(i) / Double(count)
                let value = sin(2 * .pi * frequency * t) * attack * release * 0.6
                samples.append(Int16(value * Double(Int16.max)))
            }
        }
        var data = Data()
        func append<T: FixedWidthInteger>(_ value: T) { withUnsafeBytes(of: value.littleEndian) { data.append(contentsOf: $0) } }
        let byteCount = UInt32(samples.count * 2)
        data.append(contentsOf: Array("RIFF".utf8)); append(UInt32(36) + byteCount)
        data.append(contentsOf: Array("WAVE".utf8))
        data.append(contentsOf: Array("fmt ".utf8)); append(UInt32(16)); append(UInt16(1)); append(UInt16(1))
        append(UInt32(sampleRate)); append(UInt32(sampleRate * 2)); append(UInt16(2)); append(UInt16(16))
        data.append(contentsOf: Array("data".utf8)); append(byteCount)
        for sample in samples { append(sample) }
        return data
    }
}

// MARK: - Test notification

/// «Send a test notification» in Settings › Notifications. Every other notification the app shows
/// is an engine's alert (`EngineAlertPresenter`): the app decides none of its own.
enum AgentNotificationTest {
    static let identifier = "koecode.test"

    enum Result { case sent, denied, failed }

    /// Posts the test with the chosen sound; `denied` when the system has notifications off for
    /// the app.
    static func send() async -> Result {
        let center = UNUserNotificationCenter.current()
        let status = await center.notificationSettings().authorizationStatus
        if status == .denied { return .denied }
        if status == .notDetermined {
            let granted = (try? await center.requestAuthorization(options: [.alert, .sound, .badge])) ?? false
            if !granted { return .denied }
        }
        let content = UNMutableNotificationContent()
        content.title = L10n.appName
        content.body = L10n.notificationTestBody
        content.sound = NotificationPreferences.sound().sound
        do { try await center.add(UNNotificationRequest(identifier: identifier, content: content, trigger: nil)) }
        catch { return .failed }
        return .sent
    }
}

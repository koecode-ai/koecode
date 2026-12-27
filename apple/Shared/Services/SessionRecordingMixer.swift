// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Finishing and exporting recorded takes. Each take is mixed and compressed while it is recorded,
// by its own writer (`TakeAudioOnlyWriter` in RealtimeAudioMixer.swift, or `UnifiedWriter` in
// iOS/Services/SessionVideoRecorder.swift). This file closes it with extra execution time in the
// background (iOS) and copies the final file to the external folder the user chooses.

@preconcurrency import AVFoundation
import Foundation
import os
#if os(iOS)
import UIKit
#endif

enum SessionRecordingMixer {
    nonisolated static var recordingsDirectory: URL {
        FileManager.default.urls(for: .documentDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("SessionRecordings", isDirectory: true)
    }

    /// Closes an audio-only take and exports it. A take that goes through the iOS video pipeline is
    /// closed by `SessionVideoRecorder.stopRecording` instead.
    static func finalizeAudioOnlyTake(_ writer: TakeAudioOnlyWriter) {
        runProtectedInBackground {
            guard let audioURL = await writer.finish() else { return }
            Logger.audioCapture.info("Toma de audio finalizada: \(audioURL.lastPathComponent)")
            await muxWithScreenCaptureKitVideoIfPresent(audioURL: audioURL)
        }
    }

    // MARK: - Mux with a silent screen video (macOS)

    /// On macOS, looks for a silent screen video (`-ui.mov`) with a stamp close to the audio
    /// take's, waits a while for it to appear and settle and, if it does, puts the audio inside
    /// without re-encoding the video. Nothing in the macOS app records such a video at present.
    /// Without one, and always on iOS, the audio is exported alone.
    private static func muxWithScreenCaptureKitVideoIfPresent(audioURL: URL) async {
        #if os(macOS)
        guard audioURL.lastPathComponent.hasSuffix("-mix.m4a") else {
            SessionRecordingExporter.exportFinishedTake(audioURL)
            return
        }
        let stamp = String(audioURL.lastPathComponent.dropLast("-mix.m4a".count))
        if let videoURL = await waitForMatchingSilentVideo(stamp: stamp) {
            do {
                try await muxAudioIntoVideo(videoURL: videoURL, audioURL: audioURL)
                try? FileManager.default.removeItem(at: audioURL)
                SessionRecordingExporter.exportFinishedTake(videoURL)
                return
            } catch {
                Logger.audioCapture.error("Mux de vídeo mudo (macOS) falló para \(stamp, privacy: .public), exportando solo audio: \(error.localizedDescription)")
            }
        }
        #endif
        // Takes with video never come here on iOS: `UnifiedWriter` writes their audio.
        SessionRecordingExporter.exportFinishedTake(audioURL)
    }

    /// Tolerance between the stamps of the audio and the silent video, which come from two
    /// subsystems that start on their own, and how long to wait for the video to appear and settle.
    private static let videoStampTolerance: TimeInterval = 10
    private static let videoWaitTimeout: TimeInterval = 8
    private static let videoSettleThreshold: TimeInterval = 1

    private static func waitForMatchingSilentVideo(stamp: String) async -> URL? {
        let deadline = Date().addingTimeInterval(videoWaitTimeout)
        while Date() < deadline {
            if let url = findMatchingVideo(forStamp: stamp), isSettled(url) {
                return url
            }
            try? await Task.sleep(nanoseconds: 500_000_000)
        }
        return findMatchingVideo(forStamp: stamp)
    }

    /// Matches by time: the video has its own stamp (`SessionVideoRecordingHook.makeStamp`), apart
    /// from the audio's.
    private static func findMatchingVideo(forStamp stamp: String) -> URL? {
        guard let names = try? FileManager.default.contentsOfDirectory(atPath: recordingsDirectory.path),
              let audioDate = TakeStamp.date(from: stamp) else { return nil }
        var best: (url: URL, diff: TimeInterval)?
        for name in names where name.hasSuffix("-ui.mov") {
            let videoStamp = String(name.dropLast("-ui.mov".count))
            guard let videoDate = TakeStamp.date(from: videoStamp) else { continue }
            let diff = abs(videoDate.timeIntervalSince(audioDate))
            guard diff <= videoStampTolerance, best == nil || diff < best!.diff else { continue }
            best = (recordingsDirectory.appendingPathComponent(name), diff)
        }
        return best?.url
    }

    private static func isSettled(_ url: URL) -> Bool {
        guard let attrs = try? FileManager.default.attributesOfItem(atPath: url.path),
              let modified = attrs[.modificationDate] as? Date else { return false }
        return Date().timeIntervalSince(modified) > videoSettleThreshold
    }

    /// Puts the audio in the silent video's file without re-encoding the video (passthrough). Does
    /// nothing if the video already has an audio track.
    private static func muxAudioIntoVideo(videoURL: URL, audioURL: URL) async throws {
        let videoAsset = AVURLAsset(url: videoURL)
        guard try await videoAsset.loadTracks(withMediaType: .audio).isEmpty else { return }

        let audioAsset = AVURLAsset(url: audioURL)
        guard let videoTrack = try await videoAsset.loadTracks(withMediaType: .video).first,
              let audioTrack = try await audioAsset.loadTracks(withMediaType: .audio).first else {
            throw NSError(domain: "SessionRecordingMixer", code: 10,
                          userInfo: [NSLocalizedDescriptionKey: "Missing video or audio track for mux"])
        }

        let composition = AVMutableComposition()
        let videoDuration = try await videoAsset.load(.duration)
        let compVideoTrack = composition.addMutableTrack(withMediaType: .video, preferredTrackID: kCMPersistentTrackID_Invalid)
        try compVideoTrack?.insertTimeRange(CMTimeRange(start: .zero, duration: videoDuration), of: videoTrack, at: .zero)

        // The audio may be slightly longer or shorter than the video: cut it to the shorter of the
        // two.
        let audioDuration = try await audioAsset.load(.duration)
        let duration = min(videoDuration, audioDuration)
        let compAudioTrack = composition.addMutableTrack(withMediaType: .audio, preferredTrackID: kCMPersistentTrackID_Invalid)
        try compAudioTrack?.insertTimeRange(CMTimeRange(start: .zero, duration: duration), of: audioTrack, at: .zero)

        guard let export = AVAssetExportSession(asset: composition, presetName: AVAssetExportPresetPassthrough) else {
            throw NSError(domain: "SessionRecordingMixer", code: 11,
                          userInfo: [NSLocalizedDescriptionKey: "Cannot create export session"])
        }
        let tmpURL = videoURL.deletingLastPathComponent()
            .appendingPathComponent(".tmp-" + videoURL.lastPathComponent)
        try? FileManager.default.removeItem(at: tmpURL)
        try await export.export(to: tmpURL, as: .mov)

        _ = try FileManager.default.replaceItemAt(videoURL, withItemAt: tmpURL)
        Logger.audioCapture.info("Video muxed with audio: \(videoURL.lastPathComponent)")
    }

    /// Runs a take's asynchronous close (drain the mixer, `AVAssetWriter.finishWriting()`, export),
    /// then ends the progress signal (`SessionRecordingProgress`). On iOS it asks for background
    /// execution time: otherwise, sending the app to the background right after the take could
    /// suspend the process halfway. Overlapping takes are not told apart, see
    /// `SessionRecordingProgress`.
    static func runProtectedInBackground(_ work: @escaping () async -> Void) {
        #if os(iOS)
        var bgTask: UIBackgroundTaskIdentifier = .invalid
        bgTask = UIApplication.shared.beginBackgroundTask(withName: "SessionRecordingFinish") {
            Logger.audioCapture.warning("SessionRecordingFinish background task expired before finishing")
            UIApplication.shared.endBackgroundTask(bgTask)
            bgTask = .invalid
        }
        #endif
        Task {
            await work()
            #if os(iOS)
            if bgTask != .invalid {
                UIApplication.shared.endBackgroundTask(bgTask)
                bgTask = .invalid
            }
            #endif
            await MainActor.run {
                SessionRecordingProgress.shared.end()
            }
        }
    }
}

// MARK: - Export to an external folder

/// Copies each take's final file (`-mix.m4a` with audio, or `-ui.mov` with video and audio) to a
/// folder chosen by the user, typically one synced by iCloud or another cloud. Only takes recorded
/// after choosing the folder. Best effort: the local file in `SessionRecordings` is the source of
/// truth and a failure here is only logged.
public enum SessionRecordingExporter {
    private static let bookmarkKey = "recordingExportFolderBookmark"
    private static let pathKey = "recordingExportFolderPath"
    private static let cutoffKey = "recordingExportCutoffStamp"

    public static var isConfigured: Bool {
        UserDefaults.standard.data(forKey: bookmarkKey) != nil
    }

    /// Path to show in Settings (it gives no access on iOS).
    public static var displayPath: String? {
        UserDefaults.standard.string(forKey: pathKey)
    }

    /// Saves the destination folder. It also sets the cutoff: only takes recorded from now on are
    /// exported, so choosing a folder does not copy the earlier ones.
    public static func setFolder(_ url: URL) throws {
        try saveBookmark(url)
        UserDefaults.standard.set(TakeStamp.string(), forKey: cutoffKey)
    }

    public static func clearFolder() {
        UserDefaults.standard.removeObject(forKey: bookmarkKey)
        UserDefaults.standard.removeObject(forKey: pathKey)
        UserDefaults.standard.removeObject(forKey: cutoffKey)
    }

    /// On iOS the bookmark of a document picker URL keeps the security scope; the macOS app is not
    /// sandboxed and a plain bookmark is enough.
    private static func saveBookmark(_ url: URL) throws {
        let accessing = url.startAccessingSecurityScopedResource()
        defer { if accessing { url.stopAccessingSecurityScopedResource() } }
        let data = try url.bookmarkData()
        UserDefaults.standard.set(data, forKey: bookmarkKey)
        UserDefaults.standard.set(url.path, forKey: pathKey)
        Logger.audioCapture.info("Recording export folder set: \(url.path, privacy: .public)")
    }

    /// Resolves the saved bookmark, refreshing it if stale. Returns nil if no folder is set or the
    /// bookmark no longer resolves.
    public static func resolveFolder() -> URL? {
        guard let data = UserDefaults.standard.data(forKey: bookmarkKey) else { return nil }
        var stale = false
        guard let url = try? URL(resolvingBookmarkData: data, bookmarkDataIsStale: &stale) else { return nil }
        if stale { try? saveBookmark(url) }
        return url
    }

    /// True if a folder is set but cannot be reached (deleted, drive unmounted, permission lost),
    /// to warn in Settings.
    public static var isFolderUnavailable: Bool {
        guard isConfigured else { return false }
        guard let url = resolveFolder() else { return true }
        let accessing = url.startAccessingSecurityScopedResource()
        defer { if accessing { url.stopAccessingSecurityScopedResource() } }
        return (try? url.checkResourceIsReachable()) != true
    }

    /// Copies a take's final file to the chosen folder as it is. Does nothing if the destination
    /// already exists.
    static func exportFinishedTake(_ url: URL) {
        guard let folder = resolveFolder() else { return }
        let accessing = folder.startAccessingSecurityScopedResource()
        defer { if accessing { folder.stopAccessingSecurityScopedResource() } }
        guard (try? folder.checkResourceIsReachable()) == true else {
            Logger.audioCapture.warning("Recording export folder unreachable, skipping export")
            return
        }

        let cutoff = UserDefaults.standard.string(forKey: cutoffKey) ?? ""
        guard url.lastPathComponent.prefix(cutoff.count) >= cutoff else { return }
        let dest = folder.appendingPathComponent(url.lastPathComponent)
        guard !FileManager.default.fileExists(atPath: dest.path) else { return }

        var coordinatorError: NSError?
        var copyError: Error?
        NSFileCoordinator().coordinate(writingItemAt: dest, options: .forReplacing, error: &coordinatorError) { destURL in
            do {
                try FileManager.default.copyItem(at: url, to: destURL)
            } catch {
                copyError = error
            }
        }
        if let error = coordinatorError ?? (copyError as NSError?) {
            Logger.audioCapture.error("Recording export failed for \(url.lastPathComponent, privacy: .public): \(error.localizedDescription)")
        } else {
            Logger.audioCapture.info("Recording track exported: \(dest.lastPathComponent, privacy: .public)")
        }
    }
}

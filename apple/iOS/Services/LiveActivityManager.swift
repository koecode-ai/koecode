// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Manages the iOS Live Activity (Dynamic Island / Lock Screen) of the
// voice session.

import Foundation
import ActivityKit
import Combine
import os
import ImageIO
import SwiftUI
import UniformTypeIdentifiers

@MainActor
@Observable
class LiveActivityManager {

    private(set) var isActivityActive = false

    /// The activity of the session in voice mode. It changes at once, when the activity is asked for or ended: the
    /// system ends an activity later, and a session that takes over meanwhile (another session opened in voice mode)
    /// starts its own instead of finding the old one still current.
    private(set) var currentActivity: Activity<VoiceActivityAttributes>?
    private var sessionStartTime: Date?

    // What was last sent, to skip updates that change nothing.
    private var lastState: VoiceActivityAttributes.VoiceState?
    private var lastMessage: String?
    private var permissionRequestId: String?
    /// The mic's mute, which the activity says beside the state.
    private var micMuted = false
    private var sessionStatus: SessionStatusColor = .green

    /// Time without updates after which the activity is marked as stale.
    private let staleInterval: TimeInterval = 300

    // MARK: - Initialization

    init() {
        endActivities(except: nil)
    }

    /// Updates the voice mode activity; ActionDispatcher calls it on every state change.
    /// `permissionRequestId`: the request shown in `permission`, which the activity's buttons answer.
    func update(state: VoiceActivityAttributes.VoiceState, message: String? = nil, micMuted: Bool,
                permissionRequestId: String? = nil) {
        guard isActivityActive else { return }
        updateState(state, message: message, micMuted: micMuted, permissionRequestId: permissionRequestId)
    }

    /// The voice session's state as its title shows it, for the island's keyline. Kept without an activity, so the
    /// next one starts with it.
    func update(status: SessionStatusColor) {
        guard status != sessionStatus else { return }
        sessionStatus = status
        guard let activity = currentActivity else { return }
        push(to: activity)
    }

    // MARK: - Public API

    /// Starts the Live Activity, when voice mode turns on.
    func startActivity(sessionId: UUID, sessionName: String, projectName: String? = nil,
                       sessionIcon: VoiceActivityAttributes.SessionIcon? = nil, micMuted: Bool = false) {
        guard ActivityAuthorizationInfo().areActivitiesEnabled else {
            Logger.liveActivity.info("Live Activities not enabled")
            return
        }

        guard currentActivity == nil else {
            Logger.liveActivity.debug("Activity already active")
            return
        }

        sessionStartTime = Date()
        // Started with the mic already muted (another session opened in voice mode), it says so from the start.
        self.micMuted = micMuted

        let attributes = VoiceActivityAttributes(
            sessionId: sessionId.uuidString,
            sessionName: sessionName,
            projectName: projectName,
            startTime: sessionStartTime!,
            sessionIcon: sessionIcon
        )

        let initialState = VoiceActivityAttributes.ContentState(
            state: .listening,
            statusMessage: nil,
            duration: 0,
            status: sessionStatus,
            micMuted: micMuted
        )

        do {
            currentActivity = try Activity.request(
                attributes: attributes,
                content: .init(state: initialState, staleDate: Date().addingTimeInterval(staleInterval)),
                pushType: nil
            )
            isActivityActive = true
            Logger.liveActivity.info("Activity started")
            // An earlier one the app lost track of (it was closed during voice mode) goes.
            endActivities(except: currentActivity?.id)
        } catch {
            Logger.liveActivity.error("Error: \(error, privacy: .public)")
        }
    }

    func endActivity() {
        guard let activity = currentActivity else { return }

        let duration = sessionStartTime.map { Date().timeIntervalSince($0) } ?? 0

        let finalState = VoiceActivityAttributes.ContentState(
            state: .paused,
            statusMessage: L10n.sessionEnded,
            duration: duration,
            status: sessionStatus
        )

        currentActivity = nil
        isActivityActive = false
        sessionStartTime = nil
        lastState = nil
        lastMessage = nil
        permissionRequestId = nil
        micMuted = false
        Task {
            await activity.end(
                .init(state: finalState, staleDate: nil),
                dismissalPolicy: .immediate
            )
            Logger.liveActivity.info("Activity ended")
        }
    }

    /// Ends the voice activities other than `kept`: those an earlier run of the app left.
    private func endActivities(except kept: Activity<VoiceActivityAttributes>.ID?) {
        let others = Activity<VoiceActivityAttributes>.activities.filter { $0.id != kept }
        guard !others.isEmpty else { return }
        Task {
            for activity in others {
                await activity.end(
                    .init(state: VoiceActivityAttributes.ContentState(state: .paused, statusMessage: nil, duration: 0),
                          staleDate: nil),
                    dismissalPolicy: .immediate
                )
            }
        }
    }

    // MARK: - Session icon

    /// The session's icon for the activity (the Dynamic Island and the lock screen): its project's, drawn by the
    /// same view as the session's title (`ProjectIconView`). Nil without a project: the widget draws Koe's fox.
    /// Drawn at the largest size the widget shows it (the lock screen's), so it stays sharp there. ActivityKit takes
    /// 4 KB for the whole activity, and the system draws only PNG and JPEG there (`VoiceActivityAttributes.SessionIcon`):
    /// a PNG when that is small enough, otherwise a JPEG with the transparency apart in a small PNG, at the screen's
    /// 3x first and then lower, at a lower quality each time. Transparency that takes the whole budget by itself
    /// (noise in every pixel's) goes without it: the colours alone at 1x, on black.
    static func sessionIcon(of project: ProjectSummary?) -> VoiceActivityAttributes.SessionIcon? {
        guard let project else { return nil }
        let icon = ProjectIconView(project: project, size: VoiceActivityAttributes.sessionIconSize)
        var smallest: CGImage?
        for scale in [3.0, 2.0, 1.5, 1.0] {
            let renderer = ImageRenderer(content: icon)
            renderer.scale = scale
            guard let rendered = renderer.cgImage, let image = standardRange(rendered) else { continue }
            smallest = image
            if let png = imageData(image, type: .png), png.count <= iconBudget { return .init(image: png) }
            let mask = alphaMask(of: image)
            if mask.isTransparent, mask.png == nil { continue }
            for quality in [0.8, 0.6, 0.4] {
                if let jpeg = imageData(image, type: .jpeg, quality: quality),
                   jpeg.count + (mask.png?.count ?? 0) <= iconBudget {
                    return .init(image: jpeg, mask: mask.png)
                }
            }
        }
        guard let jpeg = smallest.flatMap({ imageData($0, type: .jpeg, quality: 0.4) }), jpeg.count <= iconBudget
        else { return nil }
        return .init(image: jpeg)
    }

    /// Whether the image has any transparency and, if so, its alpha as a grey PNG with that alpha, for the widget to
    /// mask a JPEG with (nil if it could not be made).
    private static func alphaMask(of image: CGImage) -> (isTransparent: Bool, png: Data?) {
        let width = image.width, height = image.height
        var pixels = [UInt8](repeating: 0, count: width * height * 4)
        guard let space = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(data: &pixels, width: width, height: height, bitsPerComponent: 8,
                                      bytesPerRow: width * 4, space: space,
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        else { return (true, nil) }
        context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        let alpha = stride(from: 3, to: pixels.count, by: 4).map { pixels[$0] }
        guard alpha.contains(where: { $0 < 255 }) else { return (false, nil) }
        // White with the icon's alpha, premultiplied: both bytes of each pixel are the alpha.
        var grey = alpha.flatMap { [$0, $0] }
        guard let maskContext = CGContext(data: &grey, width: width, height: height, bitsPerComponent: 8,
                                          bytesPerRow: width * 2, space: CGColorSpaceCreateDeviceGray(),
                                          bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue),
              let mask = maskContext.makeImage()
        else { return (true, nil) }
        return (true, imageData(mask, type: .png))
    }

    /// The image in 8 bits per channel and sRGB. A picture in wide colour (Display P3, as an iPhone's photos) renders
    /// in 16 bits, which would take twice the bytes.
    private static func standardRange(_ image: CGImage) -> CGImage? {
        guard let space = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(data: nil, width: image.width, height: image.height, bitsPerComponent: 8,
                                      bytesPerRow: 0, space: space,
                                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        else { return nil }
        context.draw(image, in: CGRect(x: 0, y: 0, width: image.width, height: image.height))
        return context.makeImage()
    }

    private static func imageData(_ image: CGImage, type: UTType, quality: Double? = nil) -> Data? {
        let data = NSMutableData()
        guard let destination = CGImageDestinationCreateWithData(data, type.identifier as CFString, 1, nil)
        else { return nil }
        let options = quality.map { [kCGImageDestinationLossyCompressionQuality: $0] as CFDictionary }
        CGImageDestinationAddImage(destination, image, options)
        return CGImageDestinationFinalize(destination) ? data as Data : nil
    }

    /// The icon's share of ActivityKit's 4 KB, leaving room for the names and the state. The attributes travel as
    /// JSON, so the image takes a third more there, in base64: 2 500 bytes take some 3 350.
    static let iconBudget = 2_500

    // MARK: - Private

    private func updateState(_ state: VoiceActivityAttributes.VoiceState, message: String?, micMuted: Bool,
                             permissionRequestId: String?) {
        guard let activity = currentActivity else { return }

        guard state != lastState || message != lastMessage || micMuted != self.micMuted
                || permissionRequestId != self.permissionRequestId else { return }

        lastState = state
        lastMessage = message
        self.micMuted = micMuted
        self.permissionRequestId = permissionRequestId
        push(to: activity)
    }

    /// The activity's content as it stands: the voice's state and message, and the session's state.
    private func push(to activity: Activity<VoiceActivityAttributes>) {
        let content = VoiceActivityAttributes.ContentState(
            state: lastState ?? .listening,
            statusMessage: lastMessage,
            duration: sessionStartTime.map { Date().timeIntervalSince($0) } ?? 0,
            status: sessionStatus,
            micMuted: micMuted,
            permissionRequestId: permissionRequestId
        )
        Task {
            await activity.update(.init(state: content, staleDate: Date().addingTimeInterval(staleInterval)))
        }
    }

}

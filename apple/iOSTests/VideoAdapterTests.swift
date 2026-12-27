// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CoreMedia
import XCTest
@testable import iOS

/// What the camera, the glasses and the overlay share to show and send their video.
@MainActor
final class VideoAdapterTests: XCTestCase {
    func testTheLayerFollowsItsViewAndIsReplaced() {
        let view = LayerPreview.ContainerView(frame: CGRect(x: 0, y: 0, width: 90, height: 160))
        let first = CALayer(), second = CALayer()
        view.hostedLayer = first
        XCTAssertEqual(first.frame, view.bounds)

        // The device turns.
        view.frame = CGRect(x: 0, y: 0, width: 160, height: 90)
        view.layoutIfNeeded()
        XCTAssertEqual(first.frame, CGRect(x: 0, y: 0, width: 160, height: 90))

        view.hostedLayer = second
        XCTAssertNil(first.superlayer)
        XCTAssertTrue(second.superlayer === view.layer)
        XCTAssertEqual(second.frame, view.bounds)
    }

    func testALayerAnotherViewTookStaysThere() {
        let bubble = LayerPreview.ContainerView(frame: .zero), page = LayerPreview.ContainerView(frame: .zero)
        let camera = CALayer()
        bubble.hostedLayer = camera
        page.hostedLayer = camera
        bubble.hostedLayer = CALayer()
        XCTAssertTrue(camera.superlayer === page.layer)
    }

    func testASampleKeepsItsImageAndItsTime() throws {
        var image: CVPixelBuffer?
        CVPixelBufferCreate(nil, 32, 18, kCVPixelFormatType_32BGRA, nil, &image)
        let time = CMTime(value: 1234, timescale: 600)
        let sample = try XCTUnwrap(VideoSampleBuffer.make(imageBuffer: XCTUnwrap(image), presentationTime: time))
        XCTAssertEqual(CMSampleBufferGetPresentationTimeStamp(sample), time)
        XCTAssertTrue(CMSampleBufferGetImageBuffer(sample) === image)
    }
}

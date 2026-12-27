// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The WebSocket frames `EngineTCPTransport` sends and reads over Network's
// `NWProtocolWebSocket` (the iPhone's TCP + mTLS link to an engine). The Unix
// socket has its own framing (`EngineWebSocketFraming`): Network's WebSocket
// cannot form a URL for a Unix endpoint.

import Foundation
import Network
import os

enum WebSocketFrameHelper {

    /// Sends binary data over the WebSocket
    /// - Parameters:
    ///   - data: The data to send
    ///   - connection: The WebSocket connection
    ///   - completion: Called with an optional error
    nonisolated static func sendBinary(
        _ data: Data,
        to connection: NWConnection,
        completion: (@Sendable (Error?) -> Void)? = nil
    ) {
        let metadata = NWProtocolWebSocket.Metadata(opcode: .binary)
        let context = NWConnection.ContentContext(
            identifier: "binary",
            metadata: [metadata]
        )

        connection.send(
            content: data,
            contentContext: context,
            isComplete: true,
            completion: .contentProcessed { error in
                completion?(error)
            }
        )
    }

    /// Sends one whole text message (UTF-8 already encoded in `data`).
    nonisolated static func sendText(
        _ data: Data,
        to connection: NWConnection,
        completion: (@Sendable (Error?) -> Void)? = nil
    ) {
        let metadata = NWProtocolWebSocket.Metadata(opcode: .text)
        let context = NWConnection.ContentContext(identifier: "text", metadata: [metadata])
        connection.send(content: data, contentContext: context, isComplete: true,
                        completion: .contentProcessed { error in completion?(error) })
    }

    /// Sends a close frame with `code`; `completion` runs once it is written.
    nonisolated static func sendClose(
        code: NWProtocolWebSocket.CloseCode = .protocolCode(.normalClosure),
        to connection: NWConnection,
        completion: (@Sendable (Error?) -> Void)? = nil
    ) {
        let metadata = NWProtocolWebSocket.Metadata(opcode: .close)
        metadata.closeCode = code
        let context = NWConnection.ContentContext(identifier: "close", metadata: [metadata])
        connection.send(content: nil, contentContext: context, isComplete: true,
                        completion: .contentProcessed { error in completion?(error) })
    }

    /// The numeric code of a received close frame, or nil when the frame carried none.
    nonisolated static func closeCode(from context: NWConnection.ContentContext?) -> UInt16? {
        guard let metadata = context?.protocolMetadata(definition: NWProtocolWebSocket.definition)
                as? NWProtocolWebSocket.Metadata, metadata.opcode == .close else {
            return nil
        }
        switch metadata.closeCode {
        case .protocolCode(let code):
            // 1005 «no status received» is how Network reports a close without a code.
            return code == .noStatusReceived ? nil : code.rawValue
        case .applicationCode(let code), .privateCode(let code):
            return code
        @unknown default:
            return nil
        }
    }

    /// Sends a WebSocket ping frame with a handler for the pong
    /// - Parameters:
    ///   - connection: The WebSocket connection
    ///   - queue: The queue of the pong handler
    ///   - onPong: Called when the pong arrives
    nonisolated static func sendPing(
        to connection: NWConnection,
        queue: DispatchQueue,
        onPong: @escaping @Sendable (Error?) -> Void
    ) {
        let metadata = NWProtocolWebSocket.Metadata(opcode: .ping)
        metadata.setPongHandler(queue, handler: onPong)

        let context = NWConnection.ContentContext(
            identifier: "ping",
            metadata: [metadata]
        )

        connection.send(
            content: Data(),
            contentContext: context,
            isComplete: true,
            completion: .contentProcessed { error in
                if let error = error {
                    Logger.engine.error("Error sending ping: \(error, privacy: .public)")
                }
            }
        )
    }

    /// WebSocket options, with or without auto-replying to pings
    /// - Parameter autoReplyPing: If true, pings are answered automatically
    /// - Returns: The configured WebSocket options
    nonisolated static func createOptions(autoReplyPing: Bool) -> NWProtocolWebSocket.Options {
        let options = NWProtocolWebSocket.Options()
        options.autoReplyPing = autoReplyPing
        return options
    }

    /// The opcode of a WebSocket message context
    /// - Parameter context: The received message's context
    /// - Returns: The message's opcode, if it is a WebSocket one
    nonisolated static func getOpcode(from context: NWConnection.ContentContext?) -> NWProtocolWebSocket.Opcode? {
        guard let metadata = context?.protocolMetadata(definition: NWProtocolWebSocket.definition)
                as? NWProtocolWebSocket.Metadata else {
            return nil
        }
        return metadata.opcode
    }
}

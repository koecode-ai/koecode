// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.koewire.Direction
import ai.koecode.koewire.Frame
import ai.koecode.koewire.MessageType
import java.io.File

/**
 * The contract fixtures of the KoeWire schema (`protocol/schema/koewire/fixtures`):
 * `<type>[@<variant>].msgpack`, the canonical MessagePack of each frame.
 * The fake engine replays the ones an engine sends ([FakeEngine.replayFixtures]).
 */
object ContractFixtures {
    /** Set by build.gradle.kts for the tests and `run`; scripts/fake-hosts.sh passes `--fixtures`. */
    const val DIR_PROPERTY = "koecode.koewire.fixturesDir"

    data class Fixture(val name: String, val frame: Frame)

    /** What [FakeEngine.replayFixtures] sent: fixture names, in order. */
    data class Replay(val events: List<String>, val streams: List<String>)

    enum class Kind {
        /** An event the engine sends: replayed with a new `seq`. */
        Event,

        /** A stream frame the engine sends (`terminal.out`, `voice.handoff`…): sent as it is. */
        Stream,

        /** A connection frame, a call or a result, or a frame only clients send: not replayed. */
        Other,
    }

    fun defaultDir(): File =
        File(System.getProperty(DIR_PROPERTY) ?: error("No fixtures folder: set -D$DIR_PROPERTY or --fixtures"))

    /** Every fixture of [dir], decoded, in name order. A fixture that does not decode fails. */
    fun load(dir: File = defaultDir()): List<Fixture> {
        val files = dir.listFiles { f -> f.isFile && f.name.endsWith(".msgpack") }
            ?: error("No fixtures folder at $dir")
        return files.sortedBy { it.name }.map { file ->
            val frame = Frame.decode(file.readBytes())
            frame.decodeError?.let { throw IllegalStateException("${file.name}: ${it.message}", it) }
            Fixture(file.name.removeSuffix(".msgpack"), frame)
        }
    }

    fun kindOf(frame: Frame): Kind {
        val type = frame.message.messageType
        val info = type.info ?: return Kind.Other
        if (info.direction == Direction.ClientToServer || info.area == "connection") return Kind.Other
        if (type == MessageType.Rpc || type == MessageType.RpcResult) return Kind.Other
        return if (info.ephemeral) Kind.Stream else Kind.Event
    }
}

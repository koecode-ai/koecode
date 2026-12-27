// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import java.io.File
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.test.fail
import org.junit.jupiter.api.Assumptions.assumeTrue

/**
 * The reference frames of `schema/koewire/fixtures`: `<type>.json` and
 * `<type>.msgpack`, or `<type>@<variant>.json/.msgpack` (types contain dots,
 * so the type is the part before `@`). Each `.msgpack` is the canonical
 * encoding of its `.json`: both must decode to the same frame, survive
 * re-encoding as MessagePack and as JSON, and our MessagePack must be the same
 * bytes. The params and results of `rpc@<method>` and `rpc_result@<method>`,
 * or `rpc@<method>@<case>` and `rpc_result@<method>@<case>` for a second
 * fixture of a method, are read with the method's typed helper;
 * `rpc_result@error` and `rpc_result@error_<case>` carry an error.
 */
class FixtureTest {
    /** Set by build.gradle.kts; the fallback is relative to the library folder. */
    private val fixturesDir = File(System.getProperty("koewire.fixturesDir") ?: "../../../schema/koewire/fixtures").canonicalFile

    /** Every method object of [RpcMethods], by wire name. */
    private val methods: Map<String, RpcMethod<*, *>> by lazy {
        RpcMethods::class.java.declaredClasses
            .mapNotNull { runCatching { it.getField("INSTANCE").get(null) }.getOrNull() as? RpcMethod<*, *> }
            .associateBy { it.name }
    }

    @Test
    fun everyRpcMethodHasATypedHelper() {
        assertEquals(RpcMethods.all.sorted(), methods.keys.sorted())
    }

    @Test
    fun fixtures() {
        assumeTrue(fixturesDir.isDirectory, "no fixtures yet in $fixturesDir")
        val files = fixturesDir.listFiles()!!.map { it.name }.filter { !it.startsWith(".") }.sorted()
        val stray = files.filter { !it.endsWith(".json") && !it.endsWith(".msgpack") }
        assertTrue(stray.isEmpty(), "unknown files in $fixturesDir: $stray")
        val json = files.filter { it.endsWith(".json") }.map { it.removeSuffix(".json") }.toSet()
        val msgpack = files.filter { it.endsWith(".msgpack") }.map { it.removeSuffix(".msgpack") }.toSet()
        assertEquals(json, msgpack, "every fixture has a .json and a .msgpack")
        assertTrue(json.isNotEmpty(), "no fixtures in $fixturesDir")

        val failures = mutableListOf<String>()
        for (name in json.sorted()) {
            try {
                check(name)
            } catch (e: Throwable) {
                failures.add("$name: ${e.message}")
            }
        }
        assertTrue(failures.isEmpty(), "${failures.size} of ${json.size} fixtures fail:\n" + failures.joinToString("\n"))
    }

    private fun check(name: String) {
        val type = name.substringBefore('@')
        val variant = if ('@' in name) name.substringAfter('@') else null
        val mp = File(fixturesDir, "$name.msgpack").readBytes()
        val js = File(fixturesDir, "$name.json").readBytes()
        assertTrue(KoeProtocol.isMessagePack(mp), "$name.msgpack is not a MessagePack map")

        val got = decode(mp, "$name.msgpack", type)
        val want = decode(js, "$name.json", type)
        assertEquals(canonical(want, variant), canonical(got, variant), "msgpack and json differ")

        // Only events carry seq.
        val info = assertNotNull(MessageType.of(type).info)
        assertEquals(!info.ephemeral, got.seq != null, "seq present iff the frame is an event")

        val reMp = decode(got.encode(), "re-encoded msgpack", type)
        assertEquals(got, reMp, "msgpack round trip differs")
        val reJs = decode(got.encodeJson().toByteArray(Charsets.UTF_8), "re-encoded json", type)
        assertEquals(canonical(got, variant), canonical(reJs, variant), "json round trip differs")
        assertEquals(canonical(want, variant), canonical(decode(want.encodeJson().toByteArray(), "json re-encoded json", type), variant))

        // Our MessagePack is the canonical encoding (sorted keys, shortest ints).
        assertContentEquals(mp, got.encode(), "re-encoded msgpack is not byte-identical to $name.msgpack")

        checkRpc(got, variant)
    }

    private fun decode(bytes: ByteArray, what: String, type: String): Frame {
        val frame = Frame.decode(bytes)
        assertNull(frame.decodeError, "$what: ${frame.decodeError}")
        assertEquals(type, frame.type, what)
        assertTrue(frame.message !is Message.Unknown, "$what: decoded as unknown")
        return frame
    }

    /**
     * The frame with the free params/result of an rpc replaced by the typed
     * value read from them: a bin field there is a bin in MessagePack and a
     * base64 string in JSON, the same bytes once typed.
     */
    private fun canonical(f: Frame, variant: String?): Frame = when (val m = f.message) {
        is Rpc -> f.copy(message = m.copy(params = method(m.method).params(KoeValue.Obj(m.params ?: emptyMap())).toValue().asMap))
        is RpcResult -> if (variant == null || isErrorVariant(variant)) {
            f
        } else {
            f.copy(message = m.copy(result = method(variantMethod(variant)).result(KoeValue.Obj(m.result ?: emptyMap())).toValue().asMap))
        }
        else -> f
    }

    /** An error answer's variant: `error` or `error_<case>` (method names always have a dot). */
    private fun isErrorVariant(variant: String): Boolean = variant == "error" || variant.startsWith("error_")

    /** The method an rpc or rpc_result variant names: `<method>` or `<method>@<case>`. */
    private fun variantMethod(variant: String): String = variant.substringBefore('@')

    private fun method(name: String): RpcMethod<*, *> = methods[name] ?: fail("unknown rpc method $name")

    private fun checkRpc(frame: Frame, variant: String?) {
        when (val m = frame.message) {
            is Rpc -> {
                val variant = assertNotNull(variant, "an rpc fixture is named rpc@<method>[@<case>]")
                assertEquals(variantMethod(variant), m.method, "the variant names the method")
                method(m.method).params(KoeValue.Obj(m.params ?: emptyMap()))
            }
            is RpcResult -> when {
                variant == null -> fail("an rpc_result fixture is named rpc_result@<method>[@<case>] or rpc_result@error[_<case>]")
                isErrorVariant(variant) -> {
                    assertNotNull(m.error, "an error answer carries an error")
                    assertNull(m.result, "an error answer carries no result")
                    assertFailsWith<RpcException> { m.result(RpcMethods.EnginePing) }
                }
                else -> {
                    assertNull(m.error, "a successful rpc_result carries no error")
                    assertNotNull(m.result, "a successful rpc_result carries a result")
                    method(variantMethod(variant)).result(KoeValue.Obj(m.result!!))
                }
            }
            else -> Unit
        }
    }
}

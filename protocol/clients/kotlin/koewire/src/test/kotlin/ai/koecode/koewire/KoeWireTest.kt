// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertIs
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * Builds a MessagePack map by hand, so a test controls the exact encoding of
 * each value (an integer as uint8, int32, uint64, a str where a bin goes…).
 * [frame] counts the pairs itself.
 */
private class MP {
    private val pairs = mutableListOf<Pair<String, IntArray>>()

    fun put(key: String, vararg raw: Int): MP = apply { pairs.add(key to raw) }

    fun str(key: String, s: String): MP = put(key, *strBytes(s))

    val data: ByteArray
        get() {
            require(pairs.size < 16)
            val out = mutableListOf(0x80 or pairs.size)
            for ((k, v) in pairs) {
                out.addAll(strBytes(k).toList())
                out.addAll(v.toList())
            }
            return ByteArray(out.size) { out[it].toByte() }
        }

    companion object {
        fun frame(type: String) = MP().str("type", type)

        fun strBytes(s: String): IntArray {
            val u = s.toByteArray(Charsets.UTF_8).map { it.toInt() and 0xff }
            require(u.size < 32)
            return (listOf(0xa0 or u.size) + u).toIntArray()
        }

        fun binBytes(vararg b: Int): IntArray = intArrayOf(0xc4, b.size) + b
    }
}

private fun obj(vararg pairs: Pair<String, Any?>) = KoeValue.obj(*pairs)

private fun bytes(vararg b: Int) = ByteArray(b.size) { b[it].toByte() }

/** resync_complete {last_seq: <raw>, replayed: 3, gap: <gap>}. */
private fun resyncComplete(lastSeq: IntArray, gap: IntArray = intArrayOf(0xc2)): ByteArray =
    MP.frame("resync_complete").put("last_seq", *lastSeq).put("replayed", 0x03).put("gap", *gap).data

private fun fieldError(f: Frame): KoeWireException.Field {
    val e = assertIs<KoeWireException.Field>(f.decodeError, "want a field error, got ${f.message}")
    assertIs<Message.Unknown>(f.message)
    return e
}

private fun assertFieldError(f: Frame, path: String, reason: String) {
    assertEquals(KoeWireException.Field(path, reason), f.decodeError)
    assertIs<Message.Unknown>(f.message)
}

class KoeWireTest {
    // String fields: MessagePack str only.

    @Test
    fun stringFieldTakesStrOnly() {
        val ok = Frame.decode(MP.frame("close").str("code", "revoked").str("message", "bye").data)
        assertNull(ok.decodeError)
        assertEquals(Close(code = CloseCode.Revoked, message = "bye"), ok.message)

        val bin = Frame.decode(MP.frame("close").str("code", "revoked").put("message", *MP.binBytes(0x62, 0x79, 0x65)).data)
        assertFieldError(bin, "message", "want string, got binary")

        val num = Frame.decodeJson("""{"type":"close","code":"revoked","message":5}""")
        assertFieldError(num, "message", "want string, got integer")
    }

    // Integers: any width and sign; nothing else.

    @Test
    fun integerTakesEveryWidth() {
        val d200 = java.lang.Double.doubleToLongBits(200.0)
        val widths = listOf(
            intArrayOf(0xcc, 0xc8), // uint8
            intArrayOf(0xcd, 0x00, 0xc8), // uint16
            intArrayOf(0xce, 0, 0, 0, 0xc8), // uint32
            intArrayOf(0xcf, 0, 0, 0, 0, 0, 0, 0, 0xc8), // uint64
            intArrayOf(0xd1, 0x00, 0xc8), // int16
            intArrayOf(0xd2, 0, 0, 0, 0xc8), // int32
            intArrayOf(0xd3, 0, 0, 0, 0, 0, 0, 0, 0xc8), // int64
        )
        val encoded = mutableSetOf<String>()
        for (w in widths) {
            val f = Frame.decode(resyncComplete(w))
            assertNull(f.decodeError, w.contentToString())
            assertEquals(ResyncComplete(lastSeq = 200, replayed = 3, gap = false), f.message)
            encoded.add(f.encode().contentToString())
        }
        assertEquals(1, encoded.size, "every width encodes back the same (shortest)")

        // Negative fixint and int8.
        assertEquals(-1L, assertIs<ResyncComplete>(Frame.decode(resyncComplete(intArrayOf(0xff))).message).lastSeq)
        assertEquals(-5L, assertIs<ResyncComplete>(Frame.decode(resyncComplete(intArrayOf(0xd0, 0xfb))).message).lastSeq)
        // Long.MAX_VALUE as uint64 fits.
        val max = Frame.decode(resyncComplete(intArrayOf(0xcf, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)))
        assertEquals(Long.MAX_VALUE, assertIs<ResyncComplete>(max.message).lastSeq)

        // A float64 holding a whole number is not an integer.
        val float = intArrayOf(0xcb) + IntArray(8) { ((d200 ushr (56 - 8 * it)) and 0xff).toInt() }
        assertFieldError(Frame.decode(resyncComplete(float)), "last_seq", "want integer, got double")
    }

    @Test
    fun integerRejectsUint64AboveInt64FloatAndBool() {
        val big = Frame.decode(resyncComplete(intArrayOf(0xcf, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)))
        assertFieldError(big, "last_seq", "integer 18446744073709551615 does not fit in int64")
        val above = Frame.decode(resyncComplete(intArrayOf(0xcf, 0x80, 0, 0, 0, 0, 0, 0, 0)))
        assertEquals("last_seq", fieldError(above).path)
        assertFieldError(Frame.decode(resyncComplete(intArrayOf(0xc3))), "last_seq", "want integer, got bool")
        assertFieldError(Frame.decode(resyncComplete(intArrayOf(0xca, 0x41, 0x20, 0, 0))), "last_seq", "want integer, got double")
    }

    @Test
    fun jsonIntegerIsAnIntegerLiteralOnly() {
        val ok = Frame.decodeJson("""{"type":"resync_complete","last_seq":200,"replayed":3,"gap":false}""")
        assertEquals(ResyncComplete(lastSeq = 200, replayed = 3, gap = false), ok.message)
        for (bad in listOf("200.0", "2e2", "2E2", "true", "\"200\"", "18446744073709551615", "9223372036854775808")) {
            val f = Frame.decodeJson("""{"type":"resync_complete","last_seq":$bad,"replayed":3,"gap":false}""")
            assertEquals("last_seq", fieldError(f).path, bad)
        }
    }

    // Numbers: float or integer.

    @Test
    fun numberTakesFloatOrInteger() {
        val ctx = KoeContext.frame(json = false)
        assertEquals(1.5, KC.double(KoeValue.Double(1.5), ctx))
        assertEquals(3.0, KC.double(KoeValue.Int(3), ctx))
        assertEquals(1.0, KC.double(KoeMsgPack.read(bytes(0xca, 0x3f, 0x80, 0, 0)), ctx), "float32")
        assertEquals(1e3, KC.double(KoeJson.read("1e3"), ctx))
        assertEquals(7.0, KC.double(KoeJson.read("7"), ctx))
        assertFailsWith<KoeWireException.Field> { KC.double(KoeValue.Bool(true), ctx) }
        assertFailsWith<KoeWireException.Field> { KC.double(KoeValue.Str("1.5"), ctx) }
        assertFailsWith<KoeWireException.Field> { KC.double(KoeValue.Nil, ctx) }
    }

    // Booleans: bool only.

    @Test
    fun booleanTakesBoolOnly() {
        val ok = Frame.decode(resyncComplete(intArrayOf(0x01), gap = intArrayOf(0xc3)))
        assertEquals(ResyncComplete(lastSeq = 1, replayed = 3, gap = true), ok.message)
        assertFieldError(Frame.decode(resyncComplete(intArrayOf(0x01), gap = intArrayOf(0x01))), "gap", "want boolean, got integer")
        assertFieldError(Frame.decode(resyncComplete(intArrayOf(0x01), gap = intArrayOf(0x00))), "gap", "want boolean, got integer")
        val json = Frame.decodeJson("""{"type":"resync_complete","last_seq":1,"replayed":3,"gap":1}""")
        assertFieldError(json, "gap", "want boolean, got integer")
        val text = Frame.decodeJson("""{"type":"resync_complete","last_seq":1,"replayed":3,"gap":"true"}""")
        assertFieldError(text, "gap", "want boolean, got string")
    }

    // Bin fields: bin in MessagePack, base64 in JSON.

    @Test
    fun binFieldInMessagePackIsBinOnly() {
        val ok = Frame.decode(MP.frame("terminal.out").str("session_id", "S").str("slot", "agent").put("data", *MP.binBytes(0xde, 0xad)).data)
        assertNull(ok.decodeError)
        assertEquals(TerminalOut(sessionId = "S", slot = "agent", data = bytes(0xde, 0xad)), ok.message)

        // The base64 text as a MessagePack str is an error, not its bytes.
        val str = Frame.decode(MP.frame("terminal.out").str("session_id", "S").str("slot", "agent").str("data", "3q0=").data)
        assertFieldError(str, "data", "want bytes, got string")
    }

    @Test
    fun binFieldInJsonIsBase64() {
        val ok = Frame.decodeJson("""{"type":"terminal.out","session_id":"S","slot":"agent","data":"3q0="}""")
        assertNull(ok.decodeError)
        assertContentEquals(bytes(0xde, 0xad), assertIs<TerminalOut>(ok.message).data)
        val bad = Frame.decodeJson("""{"type":"terminal.out","session_id":"S","slot":"agent","data":"not base64!"}""")
        assertFieldError(bad, "data", "want base64 bytes")
        val arr = Frame.decodeJson("""{"type":"terminal.out","session_id":"S","slot":"agent","data":[222,173]}""")
        assertFieldError(arr, "data", "want bytes, got array")
    }

    @Test
    fun binFieldInRpcResultTakesEitherForm() {
        // Typed params/results travel inside the free `result` map, whose frame
        // encoding the typed helper does not know: bin or base64 are both read.
        val want = TerminalSubscribeResult(buffer = bytes(1, 2, 0xff), cols = 80, rows = 24)
        val viaMsgPack = Frame.decode(Frame(RpcResult.success("1", RpcMethods.TerminalSubscribe, want)).encode())
        val mpResult = assertIs<RpcResult>(viaMsgPack.message)
        assertIs<KoeValue.Bin>(mpResult.result?.get("buffer"))
        assertEquals(want, mpResult.result(RpcMethods.TerminalSubscribe))

        val viaJson = Frame.decodeJson(Frame(RpcResult.success("1", RpcMethods.TerminalSubscribe, want)).encodeJson())
        val jsResult = assertIs<RpcResult>(viaJson.message)
        assertIs<KoeValue.Str>(jsResult.result?.get("buffer"))
        assertEquals(want, jsResult.result(RpcMethods.TerminalSubscribe))

        assertFailsWith<KoeWireException.Field> {
            TerminalSubscribeResult.fromValue(obj("buffer" to "not base64!", "cols" to 1, "rows" to 1))
        }
    }

    // Nil: an error in a typed field, a value inside a free one.

    @Test
    fun nilInTypedFieldIsAnError() {
        val reason = "null is not allowed: omit the field"
        // Required field.
        val req = Frame.decode(MP.frame("close").str("code", "revoked").put("message", 0xc0).data)
        assertFieldError(req, "message", reason)
        // Optional field: nil is not "absent".
        val text = intArrayOf(0x82) + MP.strBytes("code") + MP.strBytes("c") + MP.strBytes("text") + MP.strBytes("m")
        val opt = Frame.decode(MP.frame("engine.notice").put("seq", 0x05).str("level", "info").put("message", *text).put("session_id", 0xc0).data)
        assertFieldError(opt, "session_id", reason)
        assertEquals(5L, opt.seq)
        val json = Frame.decodeJson("""{"type":"engine.notice","seq":5,"level":"info","message":{"code":"c","text":"m"},"session_id":null}""")
        assertFieldError(json, "session_id", reason)
        // Nested, with the dotted path.
        val nested = Frame.decodeJson(
            """{"type":"hello","protocol_version":5,"min_protocol_version":5,"client":{"kind":"android","device_name":"P","app_version":"1","os_version":null}}""",
        )
        assertFieldError(nested, "client.os_version", reason)
        // An element of a typed array.
        val elem = Frame.decodeJson("""{"type":"session.patch","seq":1,"session_id":"S","rev":2,"changes":{},"unset":["a",null]}""")
        assertFieldError(elem, "unset.1", "want string, got null")
        // The same frames without the nil fields are fine.
        val fine = Frame.decodeJson("""{"type":"engine.notice","seq":5,"level":"info","message":{"code":"c","text":"m"}}""")
        assertEquals(EngineNotice(level = EngineNoticeLevel.Info, message = Text(code = "c", text = "m")), fine.message)
        // seq: nil is an error too.
        assertFailsWith<KoeWireException.BadSeq> { Frame.decodeJson("""{"type":"engine.notice","seq":null,"level":"info","message":{"code":"c","text":"m"}}""") }
    }

    @Test
    fun nilInsideFreeValueIsKept() {
        val f = Frame.decodeJson(
            """{"type":"rpc","id":"1","method":"future.method","params":{"a":null,"b":[1,null,{"c":null}]}}""",
        )
        assertNull(f.decodeError)
        val rpc = assertIs<Rpc>(f.message)
        assertEquals(KoeValue.Nil, rpc.params?.get("a"))
        assertEquals(KoeValue.of(listOf(1, null, mapOf("c" to null))), rpc.params?.get("b"))
        assertEquals(f, Frame.decode(f.encode()))
        assertEquals(f, Frame.decodeJson(f.encodeJson()))

        val tool = ChatTool.fromValue(obj("tool_use_id" to "t", "name" to "Edit", "state" to "running", "input" to mapOf("x" to null)))
        assertEquals(KoeValue.Nil, tool.input?.get("x"))
        // The free map itself sent as nil is still an error.
        val params = Frame.decodeJson("""{"type":"rpc","id":"1","method":"engine.ping","params":null}""")
        assertFieldError(params, "params", "null is not allowed: omit the field")
    }

    // Unknown fields, types and enum values.

    @Test
    fun unknownFieldsAreIgnored() {
        val plain = resyncComplete(intArrayOf(0x07))
        val extra = MP.frame("resync_complete").put("last_seq", 0x07).put("replayed", 0x03).put("gap", 0xc2)
            .put("brand_new", 0x93, 0x01, 0xc0, 0xc3).put("ext", 0xd4, 0x01, 0xff).str("more", "x").data
        val f = Frame.decode(extra)
        assertNull(f.decodeError)
        assertEquals(Frame.decode(plain), f)

        val j = Frame.decodeJson("""{"type":"session.removed","seq":9,"session_id":"S","why":null,"extra":{"a":1}}""")
        assertNull(j.decodeError)
        assertEquals(SessionRemoved(sessionId = "S"), j.message)
    }

    @Test
    fun unknownTypeIsKept() {
        val data = MP.frame("future.thing").put("seq", 0x07).put("x", 0x2a).put("n", 0xc0).data
        val f = Frame.decode(data)
        assertNull(f.decodeError)
        assertEquals(7L, f.seq)
        assertEquals("future.thing", f.type)
        assertEquals(Message.Unknown("future.thing", obj("x" to 42, "n" to null)), f.message)
        assertEquals(MessageType.Unknown("future.thing"), f.message.messageType)
        assertEquals(f, Frame.decode(f.encode()))
        assertEquals(f, Frame.decodeJson(f.encodeJson()))
    }

    @Test
    fun unknownEnumValueIsKept() {
        val f = Frame.decodeJson("""{"type":"close","code":"too_many_tabs","message":"m"}""")
        val c = assertIs<Close>(f.message)
        assertEquals(CloseCode.Unknown("too_many_tabs"), c.code)
        assertFalse(c.code.isKnown)
        assertEquals(KoeValue.Str("too_many_tabs"), c.toValue()["code"])
        assertEquals(f, Frame.decode(f.encode()))
    }

    // Missing required field: Unknown plus the error, without throwing.

    @Test
    fun missingRequiredFieldGivesUnknownWithError() {
        val f = Frame.decodeJson("""{"type":"session.removed","seq":3}""")
        assertEquals(KoeWireException.Field("session_id", "required field missing"), f.decodeError)
        assertEquals(3L, f.seq)
        assertEquals(Message.Unknown("session.removed", obj()), f.message)
        assertEquals(MessageType.SessionRemoved, f.message.messageType)
        // The connection goes on: the next frame decodes.
        assertEquals(SessionRemoved(sessionId = "S"), Frame.decodeJson("""{"type":"session.removed","seq":4,"session_id":"S"}""").message)

        val deep = Frame.decodeJson("""{"type":"chat.upsert","seq":1,"item":{"id":"i","session_id":"S","rev":1,"ts":1,"kind":"tool","tool":{"name":"Edit","state":"running"}}}""")
        assertFieldError(deep, "item.tool.tool_use_id", "required field missing")
    }

    // Frame envelope.

    @Test
    fun seqIsAnIntegerOfAtLeastOne() {
        assertEquals(1L, Frame.decodeJson("""{"type":"session.removed","seq":1,"session_id":"S"}""").seq)
        assertNull(Frame.decodeJson("""{"type":"engine.ping"}""").seq)
        for (bad in listOf("0", "-1", "1.0", "true", "\"1\"", "18446744073709551615")) {
            assertEquals(
                KoeWireException.BadSeq("session.removed"),
                assertFailsWith<KoeWireException.BadSeq>(bad) { Frame.decodeJson("""{"type":"session.removed","seq":$bad,"session_id":"S"}""") },
            )
        }
        assertFailsWith<IllegalArgumentException> { Frame(SessionRemoved(sessionId = "S"), seq = 0) }
    }

    @Test
    fun notAFrame() {
        assertFailsWith<KoeWireException.NotAFrame> { Frame.decode(bytes(0x93, 1, 2, 3)) }
        assertFailsWith<KoeWireException.NotAFrame> { Frame.decodeJson("[1]") }
        assertFailsWith<KoeWireException.NoType> { Frame.decodeJson("""{"seq":1}""") }
        assertFailsWith<KoeWireException.NoType> { Frame.decodeJson("""{"type":null}""") }
        assertFailsWith<KoeWireException.NoType> { Frame.decode(MP().put("type", *MP.binBytes(0x61)).data) }
        assertFailsWith<KoeWireException.Malformed> { Frame.decode(bytes(0x81, 0xa4)) } // truncated
        // A map key must be a str.
        assertFailsWith<KoeWireException.Malformed> { KoeMsgPack.read(bytes(0x81, 0xc4, 0x01, 0x61, 0x01)) }
    }

    @Test
    fun hostileInput() {
        assertFailsWith<KoeWireException.Malformed> { KoeMsgPack.read(bytes(0xdd, 0xff, 0xff, 0xff, 0xff)) }
        assertFailsWith<KoeWireException.Malformed> { KoeMsgPack.read(bytes(0xc6, 0x7f, 0xff, 0xff, 0xff)) }
        assertFailsWith<KoeWireException.Malformed> { KoeMsgPack.read(ByteArray(10_000) { 0x91.toByte() } + byteArrayOf(0)) }
        assertFailsWith<KoeWireException.Malformed> { KoeJson.read("[".repeat(10_000)) }
        assertFailsWith<KoeWireException.Malformed> { KoeMsgPack.read(bytes(0xa2, 0xff, 0xfe)) } // not UTF-8
        assertFailsWith<KoeWireException.Malformed> { KoeMsgPack.read(bytes(0x01, 0x02)) } // trailing bytes
        for (bad in listOf("{", """{"a":}""", "[1,]", "tru", "{} x", "NaN", "[Infinity]")) {
            assertFailsWith<KoeWireException.Malformed>(bad) { KoeJson.read(bad) }
        }
    }

    // Writing.

    @Test
    fun encodingRules() {
        // Absent optionals are not written; bin stays bin; type and seq are set.
        val f = Frame(TerminalOut(sessionId = "S", slot = "agent", data = bytes(1, 2)))
        assertEquals(obj("type" to "terminal.out", "session_id" to "S", "slot" to "agent", "data" to bytes(1, 2)), KoeMsgPack.read(f.encode()))
        val notice = Frame(EngineNotice(level = EngineNoticeLevel.Warning, message = Text(code = "c", text = "m")), seq = 3)
        assertEquals(listOf("level", "message", "seq", "type"), KoeMsgPack.read(notice.encode()).asMap!!.keys.toList())
        assertFalse(notice.encodeJson().contains("null"))

        // Integers in their shortest form, doubles as float64.
        val cases = listOf(
            KoeValue.Int(0) to bytes(0x00), KoeValue.Int(127) to bytes(0x7f), KoeValue.Int(128) to bytes(0xcc, 0x80),
            KoeValue.Int(256) to bytes(0xcd, 0x01, 0x00), KoeValue.Int(70000) to bytes(0xce, 0x00, 0x01, 0x11, 0x70),
            KoeValue.Int(-1) to bytes(0xff), KoeValue.Int(-33) to bytes(0xd0, 0xdf),
            KoeValue.Int(Long.MIN_VALUE) to bytes(0xd3, 0x80, 0, 0, 0, 0, 0, 0, 0),
            KoeValue.Double(1.0) to bytes(0xcb, 0x3f, 0xf0, 0, 0, 0, 0, 0, 0),
            KoeValue.Bin(bytes(7)) to bytes(0xc4, 0x01, 0x07),
        )
        for ((v, want) in cases) {
            assertContentEquals(want, KoeMsgPack.write(v), v.toString())
            assertEquals(v, KoeMsgPack.read(KoeMsgPack.write(v)))
        }
    }

    // Round trips of generated types.

    private fun assertRoundTrips(f: Frame) {
        val mp = f.encode()
        assertTrue(KoeProtocol.isMessagePack(mp))
        val back = Frame.decode(mp)
        assertNull(back.decodeError)
        assertEquals(f, back)
        val js = f.encodeJson()
        assertEquals(f, Frame.decodeJson(js), js)
        assertContentEquals(mp, f.encode(), "deterministic")
    }

    @Test
    fun sessionWithPendingQuestionRoundTrips() {
        val session = Session(
            id = "6f9619ff-8b86-d011-b42d-00c04fc964ff", rev = 41, name = "koecode", kind = SessionKind.Agent,
            projectId = "0a1b2c3d-0000-4000-8000-000000000001", path = "koecode", fullPath = "/home/u/koecode",
            sortOrder = 2, isOrchestrator = false, provider = AgentProvider.ClaudeCode, status = SessionStatus.Running,
            activity = SessionActivity.WaitingPermission, activeSubagentIds = listOf("agent-1"),
            pendingPermission = PendingPermission(
                requestId = "0a1b2c3d-0000-4000-8000-0000000000aa", toolUseId = "toolu_1", tool = "AskUserQuestion",
                message = Text(code = "permission_message", args = mapOf("message" to KoeValue.Str("Which one?")), text = "Which one?"),
                allowAlways = false,
                question = Question(
                    questions = listOf(
                        QuestionItem(
                            question = "Pick a colour", header = "Colour",
                            options = listOf(QuestionOption(label = "Red", description = "warm"), QuestionOption(label = "Blue")),
                        ),
                    ),
                    currentIndex = 0, answers = emptyList(),
                ),
            ),
            awaitingReplySince = 1_762_780_800_000, holdingPeerMessage = false,
        )
        val f = Frame(SessionUpsert(session = session), seq = 12)
        assertRoundTrips(f)
        val v = KoeMsgPack.read(f.encode())
        assertEquals(KoeValue.Int(0), v["session"]?.get("pending_permission")?.get("question")?.get("current_index"))
        assertFalse(v["session"]!!.asMap!!.containsKey("web_view"))
        assertEquals(session, Session.fromValue(session.toValue()))
    }

    @Test
    fun chatToolItemWithDiffRoundTrips() {
        val item = ChatItem(
            id = "toolu_01EDIT", sessionId = "S", rev = 2, ts = 1_762_780_802_250, kind = ChatItemKind.Tool,
            tool = ChatTool(
                toolUseId = "toolu_01EDIT", name = "Edit", agentId = "agent-1",
                input = mapOf("file_path" to KoeValue.Str("/tmp/a.go"), "replace_all" to KoeValue.Bool(false), "n" to KoeValue.Double(0.5)),
                state = ChatToolState.Succeeded,
                detail = ToolDetail(primaryInfo = "a.go", secondaryInfo = "+2 -1"),
                diff = Diff(
                    filePath = "/tmp/a.go", isNewFile = false,
                    hunks = listOf(DiffHunk(oldStart = 10, oldLines = 3, newStart = 10, newLines = 4, lines = listOf(" a", "-b", "+c", "+d", " e"))),
                ),
            ),
        )
        assertRoundTrips(Frame(ChatUpsert(item = item), seq = 175))
        assertEquals(item, ChatItem.fromValue(KoeJson.read(KoeJson.write(item.toValue()))))
    }

    @Test
    fun terminalOutRoundTripsInMessagePackAndJson() {
        val data = bytes(0x1b, 0x5b, 0x31, 0x6d, 0, 0x80, 0xff, 0x0d, 0x0a)
        val f = Frame(TerminalOut(sessionId = "S", slot = "agent", data = data))
        assertRoundTrips(f)
        val mp = KoeMsgPack.read(f.encode())
        assertEquals(KoeValue.Bin(data), mp["data"])
        val js = f.encodeJson()
        assertTrue(js.contains(""""data":"${java.util.Base64.getEncoder().encodeToString(data)}""""), js)
        assertEquals(KoeValue.Str(java.util.Base64.getEncoder().encodeToString(data)), KoeJson.read(js)["data"])
        val back = assertIs<TerminalOut>(Frame.decodeJson(js).message)
        assertContentEquals(data, back.data)
    }

    // kotlinx.serialization

    @Test
    fun kotlinxSerializationJson() {
        val out = TerminalOut(sessionId = "S", slot = "agent", data = bytes(0xde, 0xad))
        val text = KoeJson.json.encodeToString(TerminalOut.serializer(), out)
        assertTrue(text.contains(""""data":"3q0=""""), text)
        assertEquals(out, KoeJson.json.decodeFromString(TerminalOut.serializer(), text))
        val notice = EngineNotice(level = EngineNoticeLevel.Unknown("debug"), message = Text(code = "c", text = "m"))
        val nt = KoeJson.json.encodeToString(EngineNotice.serializer(), notice)
        assertFalse(nt.contains("null"), nt)
        assertEquals(notice, KoeJson.json.decodeFromString(EngineNotice.serializer(), nt))
        assertEquals(notice, EngineNotice.fromValue(KoeJson.read(nt)))
    }

    // Catalog, rpc helpers.

    @Test
    fun messageTypeCatalog() {
        assertEquals(MessageType.SessionPatch, MessageType.of("session.patch"))
        assertEquals("chat.upsert", MessageType.ChatUpsert.rawValue)
        assertEquals(MessageType.Unknown("nope"), MessageType.of("nope"))
        assertNull(MessageType.Unknown("nope").info)
        for (t in MessageType.knownCases) {
            assertEquals(t, MessageType.of(t.rawValue))
            assertNotNull(t.info, t.rawValue)
        }
        assertEquals(false, MessageType.SessionPatch.info?.ephemeral)
        assertEquals(true, MessageType.TerminalOut.info?.ephemeral)
        assertEquals(5, KoeProtocol.VERSION)
        assertEquals(5, KoeProtocol.MIN_VERSION)
    }

    @Test
    fun rpcHelpers() {
        val call = Rpc.call("1", RpcMethods.TerminalSubscribe, TerminalSubscribeParams.fromValue(obj("session_id" to "S", "slot" to "agent")))
        assertEquals("terminal.subscribe", call.method)
        val back = assertIs<Rpc>(Frame.decode(Frame(call).encode()).message)
        assertEquals("S", back.params(RpcMethods.TerminalSubscribe).sessionId)

        val fail = RpcResult.failure("2", RpcErrorCode.NotFound, "no")
        val r = assertIs<RpcResult>(Frame.decodeJson(Frame(fail).encodeJson()).message)
        val e = assertFailsWith<RpcException> { r.result(RpcMethods.DeviceRevoke) }
        assertEquals(RpcErrorCode.NotFound, e.error.code)
        assertTrue(RpcMethods.SessionCreate.name in RpcMethods.all)
    }
}

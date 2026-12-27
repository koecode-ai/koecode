// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account.testing

import ai.koecode.account.AccountLog
import ai.koecode.account.AccountStore

/** The account's record in memory (the tests'; the app seals it with a Keystore key). */
class MemoryAccountStore(@Volatile var bytes: ByteArray? = null) : AccountStore {
    override fun read(): ByteArray? = bytes

    override fun write(bytes: ByteArray): Boolean {
        this.bytes = bytes.copyOf()
        return true
    }

    override fun delete() {
        bytes = null
    }
}

/** Every event the account logged, as text, to search for what must never be there. */
class RecordingAccountLog : AccountLog {
    val lines: MutableList<String> = java.util.Collections.synchronizedList(mutableListOf())

    override fun log(event: String, fields: Map<String, Any?>) {
        lines += "$event $fields"
    }
}

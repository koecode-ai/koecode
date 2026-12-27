// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.account

import ai.koecode.account.AccountStore
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.SecretCipher
import ai.koecode.connection.log
import java.io.File
import java.io.IOException
import java.security.GeneralSecurityException

/**
 * The account's record (the service's last answer, with its proof and address), only sealed by [cipher], a Keystore
 * key of its own, in [file] under `noBackupFilesDir`: never in plain settings, never backed up, and useless copied
 * to another phone. Every write replaces the file atomically. One that cannot be opened is as none: the app is signed
 * out and signs in again.
 */
class SealedAccountStore(
    private val file: File,
    private val cipher: SecretCipher,
    private val logger: ConnectionLogger,
) : AccountStore {
    private val lock = Any()

    override fun read(): ByteArray? = synchronized(lock) {
        if (!file.isFile) return null
        try {
            cipher.open(file.readBytes())
        } catch (e: GeneralSecurityException) {
            logger.log("account_store_unreadable", "error" to e.javaClass.simpleName)
            null
        } catch (e: IOException) {
            logger.log("account_store_unreadable", "error" to e.javaClass.simpleName)
            null
        }
    }

    override fun write(bytes: ByteArray): Boolean = synchronized(lock) {
        try {
            file.parentFile?.mkdirs()
            val temp = File(file.path + ".tmp")
            temp.writeBytes(cipher.seal(bytes))
            if (!temp.renameTo(file)) throw IOException("rename")
            true
        } catch (e: GeneralSecurityException) {
            logger.log("account_store_failed", "error" to e.javaClass.simpleName)
            false
        } catch (e: IOException) {
            logger.log("account_store_failed", "error" to e.javaClass.simpleName)
            false
        }
    }

    override fun delete() {
        synchronized(lock) { file.delete() }
    }

    companion object {
        const val FOLDER: String = "account"
        const val FILE_NAME: String = "account.sealed"

        /** The Keystore key that seals it: apart from the paired engines' (`KeystoreSecretCipher.ALIAS`). */
        const val CIPHER_ALIAS: String = "koecode-account"
    }
}

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.BuildConfig
import android.content.Context
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.suspendCancellableCoroutine

/** Whether this phone can have an FCM token. */
enum class PushAvailability {
    /** The build has no Firebase app: Firebase is never started. */
    NotBuilt,

    /** The build has one, but the phone has no usable Google Play services. */
    NoGooglePlay,

    Ready,
}

/** The FCM side of this install: the Firebase app in a real build, a fake in the tests. */
interface PushTokens {
    val availability: PushAvailability

    /** The registration token; null when [availability] is not [PushAvailability.Ready]. Throws when FCM fails. */
    suspend fun token(): String?
}

/** The build's Firebase app (BuildConfig.FIREBASE_*), all four values or none. */
data class FirebaseConfig(val applicationId: String, val apiKey: String, val projectId: String, val senderId: String) {
    companion object {
        fun ofBuild(): FirebaseConfig? = of(BuildConfig.FIREBASE_APPLICATION_ID, BuildConfig.FIREBASE_API_KEY, BuildConfig.FIREBASE_PROJECT_ID, BuildConfig.FIREBASE_SENDER_ID)

        /** Null unless all four are set (the build refuses some but not all). */
        fun of(applicationId: String, apiKey: String, projectId: String, senderId: String): FirebaseConfig? =
            if (listOf(applicationId, apiKey, projectId, senderId).all { it.isNotBlank() }) {
                FirebaseConfig(applicationId, apiKey, projectId, senderId)
            } else {
                null
            }
    }
}

/**
 * FCM through the build's Firebase app. Firebase's own start is removed from the manifest and its automatic token is
 * off in the manifest, so nothing of Firebase runs until the first [token], which only a build with [config] on a
 * phone with Google Play services reaches; that starts the default Firebase app and turns the automatic token on
 * (FCM keeps it, and keeps it fresh, from then on). [availability] is read once per process.
 */
class FirebasePushTokens(private val context: Context, private val config: FirebaseConfig?) : PushTokens {
    override val availability: PushAvailability by lazy {
        when {
            config == null -> PushAvailability.NotBuilt
            GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(context) != ConnectionResult.SUCCESS -> PushAvailability.NoGooglePlay
            else -> PushAvailability.Ready
        }
    }

    private val messaging: FirebaseMessaging? by lazy {
        val config = config ?: return@lazy null
        if (availability != PushAvailability.Ready) return@lazy null
        if (FirebaseApp.getApps(context).isEmpty()) {
            val options = FirebaseOptions.Builder()
                .setApplicationId(config.applicationId)
                .setApiKey(config.apiKey)
                .setProjectId(config.projectId)
                .setGcmSenderId(config.senderId)
                .build()
            FirebaseApp.initializeApp(context, options)
        }
        FirebaseMessaging.getInstance().apply { isAutoInitEnabled = true }
    }

    override suspend fun token(): String? {
        val messaging = messaging ?: return null
        return suspendCancellableCoroutine { continuation ->
            messaging.token
                .addOnSuccessListener { continuation.resume(it) }
                .addOnFailureListener { continuation.resumeWithException(it) }
                .addOnCanceledListener { continuation.cancel() }
        }
    }
}

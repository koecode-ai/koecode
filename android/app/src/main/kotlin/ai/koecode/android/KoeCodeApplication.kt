// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android

import ai.koecode.android.telemetry.Telemetry
import android.app.Application
import android.content.Context

/** The process entry point: builds the composition root, [AppGraph]. */
class KoeCodeApplication : Application() {
    lateinit var graph: AppGraph
        private set

    override fun onCreate() {
        super.onCreate()
        Telemetry.start(this)
        graph = AppGraph(this)
    }
}

/** The app's [AppGraph], from any context of this process. */
val Context.appGraph: AppGraph
    get() = (applicationContext as KoeCodeApplication).graph

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import ai.koecode.android.MainActivity
import android.content.Context
import android.content.Intent
import android.net.Uri

/**
 * The intent that opens [link] in [MainActivity] (which takes it in onCreate or onNewIntent, see
 * [AppLink]): what a notification's tap and a device call (`app.select_session`) start, so a link has
 * one way in.
 */
fun AppLink.intent(context: Context): Intent =
    Intent(Intent.ACTION_VIEW, Uri.parse(uri), context, MainActivity::class.java)
        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)

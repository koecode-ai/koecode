// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.account

import ai.koecode.account.Account
import ai.koecode.account.AccountView
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

/**
 * Settings › My account: the sign-in to an account that exists (address, then code),
 * the account's address and Pro state, and signing out. Everything is the [account]'s; this only starts its calls.
 */
class AccountViewModel(private val account: Account) : ViewModel() {
    val view: StateFlow<AccountView> = account.view

    fun sendCode(address: String) {
        viewModelScope.launch { account.startSignIn(address) }
    }

    // Keep the code in memory across configuration changes only while choosing a replacement.
    private var pendingCode: String? = null

    fun signIn(code: String, replacement: String? = null) {
        pendingCode = code
        viewModelScope.launch {
            account.finishSignIn(code, replacement)
            if (view.value.replacementOptions.isEmpty()) pendingCode = null
        }
    }

    fun replace(id: String) {
        val code = pendingCode ?: return useAnotherAddress()
        signIn(code, id)
    }

    fun retry() {
        viewModelScope.launch { account.refresh() }
    }

    fun removeDevice(id: String) {
        viewModelScope.launch { account.removeDevice(id) }
    }

    fun sendCodeAgain() {
        pendingCode = null
        viewModelScope.launch { account.askCodeAgain() }
    }

    fun useAnotherAddress() {
        pendingCode = null
        account.restartSignIn()
    }

    fun signOut() {
        viewModelScope.launch { account.signOut() }
    }

    fun signOutEverywhere() {
        viewModelScope.launch { account.signOutEverywhere() }
    }
}

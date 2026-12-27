// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import ai.koecode.android.MainDispatcherRule
import ai.koecode.android.R
import ai.koecode.android.feature.connection.ErrorAction
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.engine.PairedEngine
import ai.koecode.connection.engine.PairingLink
import ai.koecode.connection.testing.pairedEngine
import java.io.IOException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class, ExperimentalStdlibApi::class)
class PairingViewModelTest {

    private val dispatcher = UnconfinedTestDispatcher()

    @get:Rule
    val mainDispatcher = MainDispatcherRule(dispatcher)

    private val fp = "ab".repeat(32)
    private val link = "koecode://pair?h=10.0.2.2,host.tail&p=8767&fp=$fp&t=fake-token&n=Studio"

    private fun engine(name: String = "Studio") =
        pairedEngine(name = name, pin = fp, localHost = "10.0.2.2", port = 8767, deviceId = null, addedAt = 1L)

    private class FakePin(
        private val answers: ArrayDeque<Result<PairedEngine>>,
    ) : PinSession {
        override val host = "10.0.2.2"
        override val port = 8767
        override val spkiSha256 = "ab".repeat(32).hexToByteArray()
        override val hostName = "Mac Studio"
        val pins = mutableListOf<String>()
        var closed = false

        override suspend fun claim(pin: String): PairedEngine {
            pins += pin
            return answers.removeFirst().getOrThrow()
        }

        override fun close() {
            closed = true
        }
    }

    private class FakePairer(
        var linkAnswer: suspend (PairingLink) -> PairedEngine = { error("no link expected") },
        var pinAnswer: suspend (String, Int) -> PinSession = { _, _ -> error("no PIN expected") },
    ) : Pairer {
        val links = mutableListOf<PairingLink>()

        override suspend fun pair(link: PairingLink): PairedEngine {
            links += link
            return linkAnswer(link)
        }

        override suspend fun startPin(host: String, port: Int): PinSession = pinAnswer(host, port)
    }

    private fun viewModel(pairer: Pairer, admits: (ByteArray) -> Boolean = { true }) =
        PairingViewModel(pairer, io = dispatcher, admits = admits)

    @Test
    fun qrAndPasteReachAnEngineWithOnlyATunnelWithoutOpeningAPinSession() {
        for (scan in listOf(true, false)) {
            val pairer = FakePairer(linkAnswer = { engine() })
            val model = viewModel(pairer)
            val tunnel = ai.koecode.connection.testing.tailcatAddress()
            if (scan) model.startScanning()
            model.pairWithLink("koecode://pair?tc=$tunnel&fp=$fp&t=fake-token&n=Studio")
            assertTrue(model.step.value is PairingStep.Paired)
            assertTrue(pairer.links.single().hosts.isEmpty())
            assertTrue(pairer.links.single().tailcat == tunnel)
        }
    }

    @Test
    fun withoutProALinkToAnotherEngineIsRefusedBeforeAnythingIsSent() {
        val pairer = FakePairer(linkAnswer = { engine() })
        val asked = mutableListOf<String>()
        val vm = viewModel(pairer, admits = { asked += it.toHexString(); false })

        vm.pairWithLink(link)
        assertEquals(PairingStep.NeedsPro, vm.step.value)
        assertTrue("nothing is sent", pairer.links.isEmpty())
        assertEquals(listOf(fp), asked)

        vm.openLink(link)
        vm.confirmLink()
        assertEquals(PairingStep.NeedsPro, vm.step.value)
        assertTrue(pairer.links.isEmpty())
    }

    @Test
    fun withoutProThePinIsNeverSentToAnotherEngineAndItsPairingIsClosed() {
        val session = FakePin(ArrayDeque(listOf(Result.success(engine()))))
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> session }), admits = { false })

        vm.connectForPin("10.0.2.2", 8767)
        assertEquals(PairingStep.NeedsPro, vm.step.value)
        vm.claim("123456")
        assertTrue("no PIN is sent", session.pins.isEmpty())
        assertTrue(session.closed)
    }

    @Test
    fun theEngineShownCanBePairedAgain() {
        val pairer = FakePairer(linkAnswer = { engine() })
        val vm = viewModel(pairer, admits = { it.contentEquals(fp.hexToByteArray()) })
        vm.pairWithLink(link)
        assertEquals(PairingStep.Paired("Studio"), vm.step.value)
    }

    @Test
    fun tunnelOnlyPreviewHasNoLocalAddressAndReturningToSuccessDoesNotPairAgain() {
        val pairer = FakePairer(linkAnswer = { engine() })
        val vm = viewModel(pairer)
        val tunnel = ai.koecode.connection.testing.tailcatAddress()
        vm.previewLink("koecode://pair?tc=$tunnel&fp=$fp&t=fake-token&n=Studio")
        val preview = vm.step.value as PairingStep.ConfirmLink
        assertTrue(preview.host.isEmpty() && preview.remote)
        vm.reset()
        vm.showPaired("Studio")
        assertEquals(PairingStep.Paired("Studio"), vm.step.value)
        assertTrue(pairer.links.isEmpty())
    }

    @Test
    fun pastedLinkCanBePreviewedAgainAfterCancellation() {
        val pairer = FakePairer(linkAnswer = { engine() })
        val vm = viewModel(pairer)
        repeat(2) {
            vm.previewLink(link)
            assertTrue(vm.step.value is PairingStep.ConfirmLink)
            vm.reset()
        }
        assertTrue(pairer.links.isEmpty())
    }

    @Test
    fun openedLinkPairsOnlyOnceTheUserConfirmsIt() {
        // A link from another app or a web page never pairs the phone by itself: who it pairs with first.
        val pairer = FakePairer(linkAnswer = { engine() })
        val vm = viewModel(pairer)

        vm.openLink(link)
        vm.openLink(link) // a rotation: the same link is not asked again
        val confirm = vm.step.value as PairingStep.ConfirmLink
        assertEquals("10.0.2.2", confirm.host)
        assertTrue(!confirm.remote)
        assertTrue("nothing is sent before the user says yes", pairer.links.isEmpty())

        vm.confirmLink()
        assertEquals(1, pairer.links.size)
        assertEquals(listOf("10.0.2.2", "host.tail"), pairer.links.single().hosts)
        assertEquals(8767, pairer.links.single().port)
        assertEquals(PairingStep.Paired("Studio"), vm.step.value)
    }

    @Test
    fun anOpenedLinkThatIsCancelledIsNeverPaired() {
        val pairer = FakePairer(linkAnswer = { engine() })
        val vm = viewModel(pairer)
        vm.openLink(link)
        vm.reset()
        vm.confirmLink()
        assertTrue(pairer.links.isEmpty())
        assertEquals(PairingStep.Choose, vm.step.value)
    }

    @Test
    fun linkUnderWayShowsItsName() {
        val gate = CompletableDeferred<PairedEngine>()
        val vm = viewModel(FakePairer(linkAnswer = { gate.await() }))

        vm.pairWithLink(link)
        assertEquals(PairingStep.Linking("Studio"), vm.step.value)

        gate.complete(engine())
        assertEquals(PairingStep.Paired("Studio"), vm.step.value)
    }

    @Test
    fun invalidLinkFailsWithoutDialling() {
        val pairer = FakePairer()
        val vm = viewModel(pairer)

        vm.pairWithLink("koecode://pair?h=10.0.2.2")

        val failed = vm.step.value as PairingStep.Failed
        assertEquals(R.string.pairing_error_invalid_link, failed.error.message)
        assertEquals(ErrorAction.StartOver, failed.error.action)
        assertTrue(pairer.links.isEmpty())
    }

    @Test
    fun usedTokenAsksForANewQrAndScanAgainOpensTheCamera() {
        val vm = viewModel(FakePairer(linkAnswer = { throw ConnectionError.InvalidCredentials("token used") }))

        vm.pairWithLink(link)
        val failed = vm.step.value as PairingStep.Failed
        assertEquals(R.string.pairing_error_invalid_token, failed.error.message)
        assertEquals(ErrorAction.ScanAgain, failed.error.action)

        vm.act(failed.error.action)
        assertEquals(PairingStep.Scanning, vm.step.value)
    }

    @Test
    fun unreachableLinkRetriesTheSameLink() {
        var attempts = 0
        val pairer = FakePairer(linkAnswer = {
            attempts++
            if (attempts == 1) throw ConnectionError.Unreachable(IOException("refused")) else engine()
        })
        val vm = viewModel(pairer)

        vm.pairWithLink(link)
        val failed = vm.step.value as PairingStep.Failed
        assertEquals(R.string.error_unreachable, failed.error.message)
        assertEquals(ErrorAction.Retry, failed.error.action)

        vm.act(ErrorAction.Retry)
        assertEquals(2, attempts)
        assertTrue(vm.step.value is PairingStep.Paired)
    }

    @Test
    fun wrongServerForTheLinkSaysItIsNotTheEngine() {
        val vm = viewModel(FakePairer(linkAnswer = { throw ConnectionError.PinRejected(null) }))

        vm.pairWithLink(link)

        assertEquals(R.string.pairing_error_not_the_engine, (vm.step.value as PairingStep.Failed).error.message)
    }

    @Test
    fun pinShowsTheComputerNameThenPairs() {
        val pin = FakePin(ArrayDeque(listOf(Result.success(engine()))))
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> pin }))

        vm.connectForPin(" 10.0.2.2 ", 8767)
        val enter = vm.step.value as PairingStep.EnterPin
        assertEquals("Mac Studio", enter.hostName)

        vm.claim("123456")
        assertEquals(listOf("123456"), pin.pins)
        assertEquals(PairingStep.Paired("Studio"), vm.step.value)
    }

    @Test
    fun wrongPinOnAnEngineAllowsAnotherTry() {
        val pin = FakePin(
            ArrayDeque(listOf(Result.failure(ConnectionError.InvalidCredentials("bad pin")), Result.success(engine()))),
        )
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> pin }))
        vm.connectForPin("10.0.2.2", 8767)

        vm.claim("000000")
        val again = vm.step.value as PairingStep.EnterPin
        assertTrue(again.wrongPin)
        assertEquals(false, pin.closed)

        vm.claim("123456")
        assertTrue(vm.step.value is PairingStep.Paired)
    }

    @Test
    fun anEngineThePinCouldNotVerifyInvitesToTheQr() {
        // The PIN exchange's confirmation or certificate did not check (maybe a machine in the middle).
        val pin = FakePin(ArrayDeque(listOf(Result.failure(ConnectionError.PairingNotVerified("Tb does not match")))))
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> pin }))
        vm.connectForPin("10.0.2.2", 8767)

        vm.claim("123456")

        val failed = vm.step.value as PairingStep.Failed
        assertEquals(R.string.pairing_error_not_verified, failed.error.message)
        assertEquals(ErrorAction.UseQr, failed.error.action)
        assertTrue("the pairing connection is not kept", pin.closed)
        vm.act(failed.error.action)
        assertEquals(PairingStep.Scanning, vm.step.value)
    }

    @Test
    fun closedPairingAndTooManyAttemptsHaveTheirTexts() {
        val closed = FakePin(ArrayDeque(listOf(Result.failure(ConnectionError.PairingClosed("closed")))))
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> closed }))
        vm.connectForPin("10.0.2.2", 8767)
        vm.claim("1")
        assertEquals(R.string.pairing_error_closed, (vm.step.value as PairingStep.Failed).error.message)

        val limited = FakePin(ArrayDeque(listOf(Result.failure(ConnectionError.TooManyAttempts("slow down", 60_000)))))
        val vm2 = viewModel(FakePairer(pinAnswer = { _, _ -> limited }))
        vm2.connectForPin("10.0.2.2", 8767)
        vm2.claim("1")
        assertEquals(R.string.pairing_error_too_many_attempts, (vm2.step.value as PairingStep.Failed).error.message)
    }

    @Test
    fun aHostOlderThanKoeWireIsReportedWithoutRetry() {
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> throw ConnectionError.ProtocolIncompatible("Host protocol 3 is older than KoeWire") }))

        vm.connectForPin("10.0.2.2", 8767)

        val failed = vm.step.value as PairingStep.Failed
        assertEquals(R.string.error_protocol_incompatible, failed.error.message)
        assertEquals(ErrorAction.Dismiss, failed.error.action)
    }

    @Test
    fun cancellingClosesTheOpenPairing() {
        val pin = FakePin(ArrayDeque())
        val vm = viewModel(FakePairer(pinAnswer = { _, _ -> pin }))
        vm.connectForPin("10.0.2.2", 8767)

        vm.reset()

        assertTrue(pin.closed)
        assertEquals(PairingStep.Choose, vm.step.value)
    }

    @Test
    fun badHostOrPortIsIgnored() {
        val vm = viewModel(FakePairer())
        vm.connectForPin(" ", 8767)
        vm.connectForPin("10.0.2.2", 70000)
        assertEquals(PairingStep.Choose, vm.step.value)
    }
}

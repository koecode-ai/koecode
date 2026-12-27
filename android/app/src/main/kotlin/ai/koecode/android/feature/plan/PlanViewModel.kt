// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.plan

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.android.common.refusal
import ai.koecode.android.feature.common.EngineCalls
import ai.koecode.android.feature.common.EngineViewModel
import ai.koecode.android.feature.common.HeldListLoader
import ai.koecode.android.feature.common.Loadable
import ai.koecode.android.feature.common.usable
import ai.koecode.connection.SessionEvent
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.PlanAbortParams
import ai.koecode.koewire.PlanArchiveParams
import ai.koecode.koewire.PlanContract
import ai.koecode.koewire.PlanDeleteParams
import ai.koecode.koewire.PlanGetParams
import ai.koecode.koewire.PlanPauseParams
import ai.koecode.koewire.PlanRemoved
import ai.koecode.koewire.PlanResumeParams
import ai.koecode.koewire.PlanStartParams
import ai.koecode.koewire.PlanStep
import ai.koecode.koewire.PlanStepParams
import ai.koecode.koewire.PlanStopAnswer
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.PlanAnswerStepParams
import ai.koecode.koewire.PlanSkipStepParams
import ai.koecode.koewire.PlanIntegrateParams
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.plans.EnginePowerRef
import ai.koecode.state.plans.PlanScopeRef
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** What the plan view shows: the plan (null once deleted or archived) and the step open over it. */
data class PlanPage(
    val content: Loadable<PlanView?> = Loadable.Loading,
    /** A decision was sent and its answer has not come: the buttons wait. */
    val busy: Boolean = false,
    /** The engine integrated nothing: changes no review covers (`Plan.unreviewed_steps`). The person is asked whether to all the same. */
    val asksUnreviewed: Boolean = false,
    /** The step open on its own screen. */
    val planStepId: String? = null,
    /** What `plan.step` gave of the step last opened. */
    val reading: StepReading? = null,
    /** What is being written to each step and was sent, by its id: kept when its screen closes. */
    val forms: Map<String, StopForm> = emptyMap(),
    /** Which blocks of the table are unfolded, for as long as the plan is on screen. */
    val folding: StepFolding = StepFolding(),
) {
    /** The open step as the plan lists it now; null with none open, and for one the plan no longer has. */
    val listing: StepListing? get() = planStepId?.let { id -> content.loaded?.let { StepListing.of(id, it.stepTree) } }

    fun form(stepId: String): StopForm = forms[stepId] ?: StopForm()
}

/**
 * One plan, to read and decide (the iPhone's plan board, reduced to reading and deciding): `plan.get` when the
 * engine can answer, kept current by `plan.upsert` (the steps that changed, merged in) and `plan.removed`; read
 * again after a gap. Decisions go to the engine and their effect arrives with its event; a refusal shows in the
 * snackbar with the engine's text and the view stays as it was. The project's plans (`plan.list`) are held too,
 * for the title to go to another one.
 */
class PlanViewModel(
    private val client: StateFlow<ClientState>,
    calls: EngineCalls,
    engineId: String,
    projectId: String,
    private val planId: String,
) : EngineViewModel(calls, engineId) {

    private val _page = MutableStateFlow(PlanPage())
    val page: StateFlow<PlanPage> = _page.asStateFlow()

    private val scope = PlanScopeRef(projectId)

    /** The project's plans, to pick another from the plan's title. */
    val otherPlans: StateFlow<OtherPlans> = client
        .map { state -> state.engine(engineId)?.state?.planLists?.get(scope)?.plans.orEmpty() }
        .distinctUntilChanged()
        .map(OtherPlans::of)
        .stateIn(viewModelScope, SharingStarted.Eagerly, OtherPlans.NONE)

    /** The engine's catalogue, which names the agents of the steps. */
    val agents: StateFlow<List<CatalogAgent>?> = client
        .map { state -> state.engine(engineId)?.state?.agentCatalog }
        .stateIn(viewModelScope, SharingStarted.Eagerly, null)

    /** Whether the engine's computer runs on battery, asked for while the plan is launched. */
    val onBattery: StateFlow<Boolean> = client
        .map { state -> state.engine(engineId)?.state?.onBattery == true }
        .stateIn(viewModelScope, SharingStarted.Eagerly, false)

    private var reading: Job? = null

    /** Bumped to read the open step again after a reading that failed. */
    private val attempts = MutableStateFlow(0)

    init {
        HeldListLoader(client, engineId, viewModelScope, calls::loadList).followAll(
            _page.map { page -> listOfNotNull(scope, AgentCatalogRef, EnginePowerRef.takeIf { page.content.loaded?.plan?.status?.isLaunched == true }) }
                .distinctUntilChanged(),
        )
        viewModelScope.launch {
            client.usable(engineId, EngineAction.GetPlan).collect { usable -> if (usable) read(quietly = _page.value.content is Loadable.Loaded) }
        }
        viewModelScope.launch { readSteps() }
        viewModelScope.launch {
            calls.events(engineId).collect { event ->
                when (val message = (event as? SessionEvent.Event)?.frame?.message) {
                    is PlanUpsert -> if (message.plan.id == planId) changed(message) else otherChanged(message)
                    is PlanRemoved -> if (message.planId == planId) gone()
                    else -> if (event is SessionEvent.Resynced && event.gap) read(quietly = true)
                }
            }
        }
    }

    /**
     * Reads the open step in full, and the steps it tells something of, whenever the plan lists any of them differently.
     * A reading asked for the step as it was is cancelled; one that failed is asked again by «Reintentar» or a reconnection.
     */
    private suspend fun readSteps() {
        val listings = _page.map { it.listing }.distinctUntilChanged()
        combine(listings, client.usable(engineId, EngineAction.GetPlanStep), attempts) { listing, usable, _ -> listing.takeIf { usable } }
            .collectLatest { listing ->
                if (listing == null || StepOutcome.of(_page.value.reading, listing) is StepOutcome.Read) return@collectLatest
                _page.update { it.copy(reading = null) }
                val reading = StepReading(listing, readStep(listing))
                _page.update { it.copy(reading = reading) }
            }
    }

    private suspend fun readStep(listing: StepListing): StepOutcome {
        val read = mutableListOf<PlanStep>()
        for (asked in listOfNotNull(listing.step, listing.contractHolder, listing.nextReview).distinctBy { it.id }) {
            val result = request(RpcMethods.PlanStep, PlanStepParams(planId = planId, stepId = asked.id))
            read += (result as? ActionResult.Done)?.value?.step ?: return StepOutcome.Failed(result.problem ?: ActionProblem.Failed())
        }
        fun step(of: PlanStep?) = read.firstOrNull { it.id == of?.id }
        return StepOutcome.Read(read.first(), step(listing.contractHolder)?.contract, step(listing.nextReview)?.verdict)
    }

    /** «Reintentar» of a step that could not be read. */
    fun retryStep() = attempts.update { it + 1 }

    /** «Reintentar». */
    fun retry() = read()

    /** Opens a step on its screen (null closes it); the blocks it is in unfold, so its row is on the table. */
    fun openPlanStep(stepId: String?) = _page.update { page ->
        val tree = page.content.loaded?.stepTree
        val folding = if (stepId != null && tree != null) page.folding.reveal(stepId, tree) else page.folding
        page.copy(planStepId = stepId, folding = folding)
    }

    /** Folds or unfolds a block of the table. */
    fun toggleBlock(node: StepTree.Node) = _page.update { it.copy(folding = it.folding.toggle(node)) }

    /** «Desplegar todo», or «Plegar todo» once every block is unfolded. */
    fun toggleAllBlocks() = _page.update { page ->
        val tree = page.content.loaded?.stepTree ?: return@update page
        page.copy(folding = if (page.folding.isAllUnfolded(tree)) page.folding.foldAll(tree) else page.folding.unfoldAll(tree))
    }

    /** Changes what is being written to a step. */
    fun editAnswer(stepId: String, change: (StopForm) -> StopForm) =
        _page.update { it.copy(forms = it.forms + (stepId to change(it.form(stepId)))) }

    /**
     * Sends [answer] to the step, or that it is skipped, on the [contract] shown of it. One goes at a time: what was written
     * stays until the engine takes it, and a refusal is reported.
     */
    fun answerStep(stepId: String, answer: PlanStopAnswer, contract: PlanContract?) {
        val stop = _page.value.content.loaded?.stepTree?.node(stepId)?.step?.stop
        val sending = _page.value.form(stepId).send(answer, stop, contract) ?: return
        editAnswer(stepId) { it.sending() }
        val done: suspend (ActionResult<*>) -> Unit = { result ->
            editAnswer(stepId) { it.sent(stop, accepted = result is ActionResult.Done) }
            if (result !is ActionResult.Done) report(result)
        }
        when (sending) {
            is StopSend.Answer -> send(RpcMethods.PlanAnswerStep, PlanAnswerStepParams(planId = planId, stepId = stepId, answer = sending.text), done)
            StopSend.Skip -> send(RpcMethods.PlanSkipStep, PlanSkipStepParams(planId = planId, stepId = stepId), done)
        }
    }

    /** «Integrar» of a completed plan. One with changes no review covers is refused, and the person asked ([PlanPage.asksUnreviewed]). */
    fun integrate() = decide(
        RpcMethods.PlanIntegrate,
        PlanIntegrateParams(planId = planId),
        refused = { refusal ->
            (refusal.detail?.code == UNREVIEWED).also { asks -> if (asks) _page.update { it.copy(asksUnreviewed = true) } }
        },
    )

    /** The person's answer to [PlanPage.asksUnreviewed]: «Integrar sin revisar», or nothing is integrated. */
    fun answerUnreviewed(accept: Boolean) {
        _page.update { it.copy(asksUnreviewed = false) }
        if (accept) decide(RpcMethods.PlanIntegrate, PlanIntegrateParams(planId = planId, acceptUnreviewed = true))
    }

    /** The header's run action. */
    fun run(action: PlanRunAction) = when (action) {
        PlanRunAction.Start -> decide(RpcMethods.PlanStart, PlanStartParams(planId = planId))
        PlanRunAction.Pause -> decide(RpcMethods.PlanPause, PlanPauseParams(planId = planId))
        PlanRunAction.Resume -> decide(RpcMethods.PlanResume, PlanResumeParams(planId = planId))
        PlanRunAction.Integrate -> integrate()
    }

    fun abort() = decide(RpcMethods.PlanAbort, PlanAbortParams(planId = planId))

    /** «Archivar»: it leaves the view, as the engine's event says. */
    fun archive() = decide(RpcMethods.PlanArchive, PlanArchiveParams(planId = planId))

    /** «Eliminar», once confirmed. */
    fun delete() = decide(RpcMethods.PlanDelete, PlanDeleteParams(planId = planId))

    /**
     * Sends a decision, one at a time. A refusal is reported, unless [refused] says it took care of it.
     */
    private fun <P : KoeValueConvertible, R : KoeValueConvertible> decide(
        method: RpcMethod<P, R>,
        params: P,
        refused: (RpcError) -> Boolean = { false },
    ) {
        if (_page.value.busy) return
        _page.update { it.copy(busy = true) }
        send(method, params) { result ->
            _page.update { it.copy(busy = false) }
            if (result !is ActionResult.Done && result.refusal?.let(refused) != true) report(result)
        }
    }

    private fun changed(event: PlanUpsert) {
        val view = _page.value.content.loaded ?: return
        val applied = view.applying(event.plan, event.stepIds)
        when {
            applied == null -> read(quietly = true)
            applied.gone -> gone()
            else -> _page.update { it.copy(content = Loadable.Loaded(applied)) }
        }
    }

    /** Another plan went on: one whose folders overlap this one's may no longer hold them, which only `plan.get` tells. */
    private fun otherChanged(event: PlanUpsert) {
        val known = _page.value.content.loaded?.overlaps?.firstOrNull { it.planId == event.plan.id } ?: return
        if (known.status != event.plan.status) read(quietly = true)
    }

    private fun gone() {
        reading?.cancel()
        _page.update { PlanPage(content = Loadable.Loaded(null)) }
    }

    /** `plan.get`; [quietly] keeps what is shown while it comes, and when it fails. */
    private fun read(quietly: Boolean = false) {
        reading?.cancel()
        if (!quietly) _page.update { it.copy(content = Loadable.Loading) }
        reading = viewModelScope.launch {
            val result = request(RpcMethods.PlanGet, PlanGetParams(planId = planId))
            when {
                result is ActionResult.Done -> {
                    val view = PlanView(result.value.plan, result.value.overlaps)
                    if (view.gone) gone() else _page.update { it.copy(content = Loadable.Loaded(view)) }
                }
                result.refusal?.code == RpcErrorCode.NotFound -> gone()
                !quietly -> _page.update { it.copy(content = Loadable.Failed) }
            }
        }
    }

    private companion object {
        /** The engine integrated nothing of a plan it marks unreviewed (`RpcError.detail`). */
        const val UNREVIEWED = "plan_error_unreviewed"
    }
}

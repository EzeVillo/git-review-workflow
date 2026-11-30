package com.ezevillo.gitreview.ui

import com.ezevillo.gitreview.diff.OpenEntryActions
import com.ezevillo.gitreview.domain.ActionParams
import com.ezevillo.gitreview.domain.ControlId
import com.ezevillo.gitreview.domain.DraftRecord
import com.ezevillo.gitreview.domain.GuideKind
import com.ezevillo.gitreview.domain.GuideRecord
import com.ezevillo.gitreview.domain.GuideState
import com.ezevillo.gitreview.domain.HousekeepingAction
import com.ezevillo.gitreview.domain.HousekeepingKind
import com.ezevillo.gitreview.domain.NPM_INSTALL_CMD
import com.ezevillo.gitreview.domain.NPM_UPDATE_CMD
import com.ezevillo.gitreview.domain.PanelModel
import com.ezevillo.gitreview.domain.ReviewMode
import com.ezevillo.gitreview.domain.Situation
import com.ezevillo.gitreview.domain.SupportLinks
import com.ezevillo.gitreview.domain.UserCopy
import com.ezevillo.gitreview.domain.captureToken
import com.ezevillo.gitreview.domain.confirmCopyFor
import com.ezevillo.gitreview.domain.currentEntry
import com.ezevillo.gitreview.domain.draftAt
import com.ezevillo.gitreview.domain.fixesAt
import com.ezevillo.gitreview.domain.guideAt
import com.ezevillo.gitreview.domain.pendingFinishInfo
import com.ezevillo.gitreview.domain.requiresConfirmation
import com.ezevillo.gitreview.domain.resumableSourceAt
import com.ezevillo.gitreview.domain.sourceFromReviewName
import com.ezevillo.gitreview.domain.WalkthroughState
import com.ezevillo.gitreview.host.GitReviewService
import com.ezevillo.gitreview.host.MutationActions
import com.ezevillo.gitreview.host.Bg
import com.ezevillo.gitreview.host.invokeWithStateGuard
import com.ezevillo.gitreview.host.openInEditor
import com.ezevillo.gitreview.ui.actions.runUndoFinish
import com.ezevillo.gitreview.vcs.pickSoleGitRoot
import com.intellij.ide.BrowserUtil
import com.intellij.openapi.actionSystem.ActionUiKind
import com.intellij.openapi.actionSystem.AnAction
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.actionSystem.CommonDataKeys
import com.intellij.openapi.actionSystem.ex.ActionUtil
import com.intellij.openapi.actionSystem.impl.SimpleDataContext
import com.intellij.openapi.ide.CopyPasteManager
import com.intellij.openapi.project.Project
import java.awt.datatransfer.StringSelection
import java.nio.file.Path
import com.ezevillo.gitreview.host.revealPanel

/**
 * Routes [ControlId] (+ optional index) to existing host actions.
 * Returns true when the caller should show transient "Copied" feedback.
 *
 * Confirmations and error/success toasts use the same English copy as VS Code.
 */
class PanelActionDispatcher(
    private val project: Project,
    private val service: GitReviewService,
) {
    private val mutations = MutationActions(project, service)

    fun dispatch(id: ControlId, index: Int?, supportLinkId: String? = null): Boolean {
        // Confirmation happens inside the routed action, not here.
        if (requiresConfirmation(id)) {
        }
        return when (id) {
            ControlId.COPY_COMMENT_PATH -> {
                val doc = service.currentState().comments?.documents?.getOrNull(index ?: -1) ?: return false
                if (doc.kind != "local" || doc.presence != "present") return false
                CopyPasteManager.getInstance().setContents(StringSelection(doc.path))
                true
            }
            ControlId.DELETE_COMMENT_ENTRY -> false // The browser owns the selected entry and its revision.
            ControlId.ADD_COMMENT -> { com.ezevillo.gitreview.host.CommentsActions(project, service).add(); false }
            ControlId.DELETE_COMMENTS, ControlId.INIT_COMMENTS, ControlId.OPEN_COMMENTS, ControlId.RENUMBER_COMMENTS, ControlId.OPEN_COMMENT_DIFF, ControlId.PREPARE_SHARED_COMMENTS -> { com.ezevillo.gitreview.host.CommentsActions(project, service).row(id, index); false }
            ControlId.REFRESH -> {
                service.scheduleRefresh()
                false
            }
            ControlId.NEXT -> {
                mutations.runNextPrev("next")
                false
            }
            ControlId.PREV -> {
                mutations.runNextPrev("prev")
                false
            }
            ControlId.OPEN_ENTRY -> {
                openEntry()
                false
            }
            ControlId.OPEN_CHANGE -> {
                openChange(index)
                false
            }
            ControlId.OPEN_STEP_CHECKOUT -> {
                openStepCheckout()
                false
            }
            ControlId.OPEN_ALL_CHANGES -> {
                openAll()
                false
            }
            ControlId.SHOW_WHY -> {
                val text = modelWhy() ?: return false
                UiMessages.info(project, text, "Why")
                false
            }
            ControlId.START_REVIEW -> {
                StartWizard.run(project)
                false
            }
            ControlId.CONTINUE_REVIEW -> {
                continueAt(index)
                false
            }
            ControlId.DISCARD_INVENTORY -> {
                discardAt(index)
                false
            }
            // Bloque de borradores: cuatro controles del CUERPO del panel, sin
            // acción registrada, fuera del menú Tools -> git review, y el
            // conteo del canónico no se mueve.
            ControlId.OPEN_DRAFT -> {
                openDraftAt(index)
                false
            }
            ControlId.COPY_DRAFT_PROMPT -> {
                val draft = draftRowAt(index) ?: return false
                CopyPasteManager.getInstance()
                    .setContents(StringSelection(UserCopy.draftAgentPrompt(draft.path)))
                true
            }
            ControlId.START_FROM_DRAFT -> {
                val draft = draftRowAt(index) ?: return false
                StartWizard.startFromDraft(project, draft)
                false
            }
            ControlId.DISCARD_DRAFT -> {
                discardDraftAt(index)
                false
            }
            // Bloque de guias de autoria. Controles del CUERPO igual que los del
            // bloque de borradores: sin accion registrada, fuera del menu
            // Tools -> git review, y el conteo del canonico no se mueve.
            ControlId.OPEN_GUIDE -> {
                openGuideAt(index)
                false
            }
            ControlId.CREATE_GUIDE -> {
                createGuideAt(index)
                false
            }
            ControlId.DISCARD_GUIDE -> {
                discardGuideAt(index)
                false
            }
            // "Edits you extracted": row -> index, same shape as the block above.
            ControlId.DISCARD_FIXES -> {
                discardFixesAt(index)
                false
            }
            // Bulk of the same section: no index, runs clean --fixes-only with no
            // branch, which by clean's own design never touches review/*.
            ControlId.DISCARD_ALL_FIXES -> {
                discardAllFixes()
                false
            }
            // The author's walkthrough row. Neither control mutates anything, so
            // neither takes the lock; updating it is WALKTHROUGH_INIT, which is a
            // product action and goes the way it always did.
            ControlId.OPEN_WALKTHROUGH -> {
                openWalkthrough()
                false
            }
            ControlId.COPY_WALKTHROUGH_PROMPT -> {
                val w = service.currentState().walkthrough ?: return false
                if (w.state == WalkthroughState.ABSENT) return false
                CopyPasteManager.getInstance()
                    .setContents(StringSelection(UserCopy.walkthroughAgentPrompt(w.path)))
                true
            }
            ControlId.SET_BASE -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.SetBaseAction")
                false
            }
            ControlId.SET_REMOTE -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.SetRemoteAction")
                false
            }
            ControlId.UNDO_FINISH -> {
                runUndoFinish(project, mutations, service.currentState().situation)
                false
            }
            ControlId.RESUME_FINISH -> {
                val state = service.currentState()
                val onto = state.finish?.onto == true
                mutations.runSimple(
                    "resumeFinish",
                    ActionParams.ResumeFinish(onto),
                    progressTitle = UserCopy.RESUME_PROGRESS,
                )
                false
            }
            ControlId.CLEAN_REVIEW -> {
                cleanPending(service.currentModel())
                false
            }
            ControlId.FINISH_REVIEW -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.FinishReviewAction")
                false
            }
            ControlId.SAVE_REVIEW -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.SaveReviewAction")
                false
            }
            ControlId.ABORT_REVIEW -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.AbortReviewAction")
                false
            }
            ControlId.PREVIEW_EDITS -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.PreviewEditsAction")
                false
            }
            ControlId.COMPARE_REVIEW -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.CompareReviewAction")
                false
            }
            ControlId.WALKTHROUGH_INIT -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.WalkthroughInitAction")
                false
            }
            ControlId.WALKTHROUGH_BUILD -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.WalkthroughBuildAction")
                false
            }
            ControlId.INSTALL_CLI -> {
                invokeAction("com.ezevillo.gitreview.ui.actions.InstallCliAction")
                false
            }
            ControlId.COPY_CLI_INSTALL -> {
                val cmd = if (service.currentModel().situation == Situation.CLI_OUTDATED) {
                    NPM_UPDATE_CMD
                } else {
                    NPM_INSTALL_CMD
                }
                CopyPasteManager.getInstance().setContents(StringSelection(cmd))
                true
            }
            ControlId.OUT_OF_RANGE_HELP -> {
                val stderr = service.currentModel().stderr?.trim().orEmpty()
                val text = if (stderr.isNotEmpty()) stderr else UserCopy.OUT_OF_RANGE_FALLBACK
                // VS Code uses a warning toast for the diagnostic.
                UiMessages.warning(project, text, "How to fix it")
                false
            }
            ControlId.OPEN_SUPPORT -> {
                val url = SupportLinks.urlFor(supportLinkId) ?: SupportLinks.STAR_URL
                BrowserUtil.browse(url)
                false
            }
        }
    }

    private fun modelWhy(): String? = service.currentModel().why?.text

    private fun openStepCheckout() {
        val state = service.currentState()
        state.finishWorkspace?.let {
            BrowserUtil.browse(Path.of(it).toUri())
            return
        }
        if (state.situation != Situation.REVIEW || state.state?.stepCheckout != true) return
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        val token = captureToken(state)
        Bg.async(project, UserCopy.STEP_CHECKOUT_PROGRESS, work = {
            service.mutationLock.run {
                service.cliInvoker.invokeWithStateGuard("workspace", listOf("checkout", "--porcelain"), cwd, token.guard)
                    .also { service.refreshNow() }
            }
        }, then = { result ->
            val folder = result?.stdout?.lineSequence()?.firstOrNull { it.startsWith("step-checkout\t") }
                ?.substringAfter('\t')
            if (result?.exitCode == 0 && !folder.isNullOrEmpty()) {
                BrowserUtil.browse(Path.of(folder).toUri())
            } else {
                UiMessages.error(project, result?.stderr?.trim().orEmpty().ifEmpty { UserCopy.STEP_CHECKOUT_FAILED })
            }
        })
    }

    private fun openEntry() {
        val state = service.currentState()
        val entry = currentEntry(state.entries, state.state?.position) ?: return
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        OpenEntryActions.openEntry(project, state, entry, cwd)
    }

    private fun openChange(index: Int?) {
        val state = service.currentState()
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        // Step + index: position is within the current commit's file list, not
        // the commit sequence (entries). Whole + index: entries are the files.
        val entry = if (index != null) {
            if (state.state?.mode == ReviewMode.STEP) {
                state.files.find { it.position == index }
            } else {
                state.entries.find { it.position == index }
            }
        } else {
            currentEntry(state.entries, state.state?.position)
        } ?: return
        OpenEntryActions.openChange(project, state, entry, cwd)
    }

    private fun openAll() {
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        OpenEntryActions.openAllChanges(project, service.currentState(), cwd)
    }

    private fun continueAt(index: Int?) {
        val branches = service.currentState().branches
        val source = resumableSourceAt(branches, index) ?: run {
            UiMessages.error(project, UserCopy.NOT_RESUMABLE)
            return
        }
        if (!UiMessages.confirm(
                project,
                ControlId.CONTINUE_REVIEW,
                UserCopy.continueTitle(source),
                UserCopy.continueDetail(source),
                UserCopy.CONTINUE_BUTTON,
            )
        ) {
            return
        }
        mutations.runSimple(
            "continueReview",
            ActionParams.Continue(source),
            progressTitle = UserCopy.continuingProgress(source),
            onDone = { if (it.ok) revealPanel(project, ControlId.CONTINUE_REVIEW) },
        )
    }

    private fun discardAt(index: Int?) {
        if (index == null) return
        val review = service.currentModel().reviews.getOrNull(index) ?: return
        val name = review.name
        val src = sourceFromReviewName(name)
        val action = if (name.startsWith("review-saved/")) {
            HousekeepingAction(HousekeepingKind.FORGET_SAVED_ONE, src)
        } else {
            HousekeepingAction(HousekeepingKind.CLEAN_ONE, src)
        }
        val copy = confirmCopyFor(action)
        if (!UiMessages.confirm(project, ControlId.DISCARD_INVENTORY, copy.title, copy.detail, copy.button)) return
        mutations.runHousekeeping(action)
    }

    /**
     * La fila `index` del bloque de borradores, resuelta contra el estado del
     * HOST. El índice es lo único que un control de fila lleva, y no se le cree:
     * lo que termina en la CLI sale de acá.
     */
    private fun draftRowAt(index: Int?): DraftRecord? =
        draftAt(service.currentState().drafts ?: emptyList(), index)

    /**
     * Abre el borrador en la ruta que reportó la CLI. Mostrarlo no es leerlo: el
     * plugin no interpreta un byte de su contenido.
     */
    private fun openDraftAt(index: Int?) {
        val draft = draftRowAt(index) ?: return
        openInEditor(project, draft.path)
    }

    /**
     * Descarta el borrador de ESA fila, con confirmación previa: es prosa escrita
     * a mano. Nunca `--all` — una acción sobre una fila no toca las demás.
     */
    private fun discardDraftAt(index: Int?) {
        val draft = draftRowAt(index) ?: return
        if (!UiMessages.confirm(
                project,
                ControlId.DISCARD_DRAFT,
                UserCopy.discardDraftTitle(draft.src),
                UserCopy.discardDraftDetail(draft.src, draft.path),
                UserCopy.DISCARD_DRAFT_BUTTON,
            )
        ) {
            return
        }
        mutations.runSimple(
            "forgetDraft",
            ActionParams.ForgetDraft(draft.src),
            progressTitle = UserCopy.discardDraftProgress(draft.src),
        )
    }

    private fun guideRowAt(index: Int?): GuideRecord? =
        guideAt(service.currentState().guides ?: emptyList(), index)

    /** Same rule as [openDraftAt]: opens the CLI-reported path, reads none of it. */
    private fun openWalkthrough() {
        val w = service.currentState().walkthrough ?: return
        if (w.state == WalkthroughState.ABSENT) return
        openInEditor(project, w.path)
    }

    private fun openGuideAt(index: Int?) {
        val guide = guideRowAt(index) ?: return
        if (guide.state == GuideState.ABSENT) return
        openInEditor(project, guide.path)
    }

    /**
     * Pide a la CLI el archivo vacio y lo abre.
     *
     * La escritura la hace la CLI y no el plugin: si cada cliente creara el
     * archivo por su cuenta serian tres implementaciones de "crear un archivo
     * vacio en el gitdir" y tres chances de errarle a la ruta -- la misma razon
     * por la que abrir usa la ruta reportada en vez de derivarla.
     *
     * Abrirlo es el paso siguiente y no un extra: se crea VACIO a proposito, asi
     * que sin abrirlo el boton deja al revisor mirando una fila que dice "empty".
     */
    private fun createGuideAt(index: Int?) {
        val guide = guideRowAt(index) ?: return
        if (guide.state != GuideState.ABSENT) return
        val team = guide.kind == GuideKind.TEAM
        mutations.runSimple(
            "createGuide",
            ActionParams.CreateGuide(team),
            progressTitle = UserCopy.CREATE_GUIDE_PROGRESS,
            onDone = { done ->
                if (done.ok) openInEditor(project, guide.path)
            },
        )
    }

    /**
     * Descarta TU guia, con confirmacion previa: es prosa escrita a mano. La
     * compartida no llega aca -- el layout no le dibuja el control, porque
     * sacarla es git rm mas un commit y la CLI niega --delete --team.
     */
    private fun discardGuideAt(index: Int?) {
        val guide = guideRowAt(index) ?: return
        if (guide.kind != GuideKind.OWN || guide.state == GuideState.ABSENT) return
        if (!UiMessages.confirm(
                project,
                ControlId.DISCARD_GUIDE,
                UserCopy.DISCARD_GUIDE_TITLE,
                UserCopy.discardGuideDetail(guide.path),
                UserCopy.DISCARD_GUIDE_BUTTON,
            )
        ) {
            return
        }
        mutations.runSimple(
            "deleteGuide",
            ActionParams.DeleteGuide,
            progressTitle = UserCopy.DISCARD_GUIDE_PROGRESS,
        )
    }

    /**
     * Drops the branch of edits of THIS row, with a confirmation first.
     *
     * The confirmation names the real verb and says how much it costs, with the
     * state the CLI reported -- the only one that can ask git whether those
     * commits are in the base. Nothing is derived here.
     *
     * Always --fixes-only, even when the session is already gone: the argv
     * cannot depend on a value that is re-read on every refresh. A late
     * "clean <x>" -- the review came back between the refresh and the click --
     * would take a live review down from a button that promises to delete a
     * branch of edits.
     */
    private fun discardFixesAt(index: Int?) {
        val row = fixesAt(service.currentState().fixes, index) ?: return
        if (row.current) return
        val action = HousekeepingAction(
            HousekeepingKind.CLEAN_FIXES_ONE,
            sourceFromReviewName(row.name),
            fixesState = row.state,
            session = row.session,
        )
        val copy = confirmCopyFor(action)
        if (!UiMessages.confirm(project, ControlId.DISCARD_FIXES, copy.title, copy.detail, copy.button)) return
        mutations.runHousekeeping(action)
    }

    /**
     * Drops every branch of edits at once: clean --fixes-only with NO branch.
     * By clean's own scoping that only ever enumerates review-fixes branches,
     * never a review session, so unlike a bare clean it does not need an index
     * or a row to re-resolve -- it does not depend on which row the panel
     * showed when the button was pressed.
     */
    private fun discardAllFixes() {
        val action = HousekeepingAction(HousekeepingKind.CLEAN_FIXES_ONE_ALL)
        val copy = confirmCopyFor(action)
        if (!UiMessages.confirm(project, ControlId.DISCARD_ALL_FIXES, copy.title, copy.detail, copy.button)) return
        mutations.runHousekeeping(action)
    }

    private fun cleanPending(model: PanelModel) {
        val info = pendingFinishInfo(service.currentState())
        val src = info?.first
            ?: model.pendingFinish?.branch?.let { sourceFromReviewName(it) }
            ?: return
        val action = HousekeepingAction(HousekeepingKind.CLEAN_KEEP_FIXES, src, onto = info?.second,
            finishWorkspace = model.finishWorkspace != null)
        val copy = confirmCopyFor(action)
        if (!UiMessages.confirm(project, ControlId.CLEAN_REVIEW, copy.title, copy.detail, copy.button)) return
        mutations.runHousekeeping(action)
    }

    /**
     * Runs a registered action from a panel button.
     *
     * `createEvent` + [ActionUtil.performAction] and not the shorter pair the
     * panel used to build by hand: `AnActionEvent.createFromAnAction` is
     * scheduled for removal, and calling `action.actionPerformed(event)`
     * directly violates `@ApiStatus.OverrideOnly` — the Marketplace plugin
     * verifier flags both. `performAction` is also the only path that fires the
     * platform's before/after action listeners, which the hand-rolled call skipped.
     */
    private fun invokeAction(className: String) {
        try {
            val clazz = Class.forName(className)
            val action = clazz.getDeclaredConstructor().newInstance() as AnAction
            val dataContext = SimpleDataContext.builder()
                .add(CommonDataKeys.PROJECT, project)
                .build()
            val event = AnActionEvent.createEvent(
                action,
                dataContext,
                null,
                "GitReview.Panel",
                ActionUiKind.NONE,
                null,
            )
            ActionUtil.performAction(action, event)
        } catch (e: Exception) {
            UiMessages.error(project, e.message ?: "Action failed.")
        }
    }
}

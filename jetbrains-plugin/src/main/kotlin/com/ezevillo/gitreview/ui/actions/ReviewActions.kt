package com.ezevillo.gitreview.ui.actions

import com.ezevillo.gitreview.diff.OpenEntryActions
import com.ezevillo.gitreview.domain.ControlId
import com.ezevillo.gitreview.domain.ActionParams
import com.ezevillo.gitreview.domain.HousekeepingAction
import com.ezevillo.gitreview.domain.HousekeepingKind
import com.ezevillo.gitreview.domain.ReviewLayout
import com.ezevillo.gitreview.domain.Situation
import com.ezevillo.gitreview.domain.UserCopy
import com.ezevillo.gitreview.domain.captureToken
import com.ezevillo.gitreview.domain.branchPickerItems
import com.ezevillo.gitreview.domain.branchPickerLabel
import com.ezevillo.gitreview.domain.confirmCopyFor
import com.ezevillo.gitreview.domain.currentEntry
import com.ezevillo.gitreview.domain.entryPickLabel
import com.ezevillo.gitreview.domain.pendingFinishInfo
import com.ezevillo.gitreview.domain.resumableSourceAt
import com.ezevillo.gitreview.domain.sourceFromReviewName
import com.ezevillo.gitreview.domain.WalkthroughState
import com.ezevillo.gitreview.host.Bg
import com.ezevillo.gitreview.host.GitReviewService
import com.ezevillo.gitreview.host.MutationActions
import com.ezevillo.gitreview.host.openInEditor
import com.ezevillo.gitreview.ui.StartWizard
import com.ezevillo.gitreview.ui.UiMessages
import com.ezevillo.gitreview.vcs.pickSoleGitRoot
import com.intellij.ide.BrowserUtil
import com.intellij.openapi.actionSystem.AnAction
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.project.DumbAware
import com.intellij.openapi.project.Project
import java.io.File
import com.ezevillo.gitreview.host.revealPanel

private fun service(e: AnActionEvent) = e.project?.let { GitReviewService.getInstance(it) }

/**
 * An action that decides on the review state. Tools > git review and the shortcuts
 * work with a panel nobody has opened yet, and until then nobody has read that
 * state: the guard compared the placeholder with the repository and Compare said
 * it had changed, Continue saw no saved reviews and Next did nothing.
 */
abstract class StateAction : AnAction(), DumbAware {
    final override fun actionPerformed(e: AnActionEvent) {
        service(e)?.resolveState() ?: return
        perform(e)
    }

    protected abstract fun perform(e: AnActionEvent)
}

class AddCommentAction : StateAction() {
    override fun getActionUpdateThread() = com.intellij.openapi.actionSystem.ActionUpdateThread.EDT
    override fun update(e: AnActionEvent) {
        val project = e.project ?: return
        val actions = com.ezevillo.gitreview.host.CommentsActions(project, GitReviewService.getInstance(project))
        val editor = e.getData(com.intellij.openapi.actionSystem.CommonDataKeys.EDITOR)
        val capture = if (editor != null) actions.capture(editor) else actions.capture()
        e.presentation.description = capture?.label(capture.scopes.first()) ?: com.ezevillo.gitreview.domain.CommentsCopy.general
    }
    override fun perform(e: AnActionEvent) { e.project?.let { project ->
        val actions = com.ezevillo.gitreview.host.CommentsActions(project, GitReviewService.getInstance(project))
        val editor = e.getData(com.intellij.openapi.actionSystem.CommonDataKeys.EDITOR)
        actions.add(if (editor != null) actions.capture(editor) else actions.capture())
    } }
}
private fun mutations(e: AnActionEvent): MutationActions? {
    val p = e.project ?: return null
    return MutationActions(p, GitReviewService.getInstance(p))
}

class NextAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        mutations(e)?.runNextPrev("next")
    }
}

class PrevAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        mutations(e)?.runNextPrev("prev")
    }
}

class GoToEntryAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        e.project?.let { goToEntry(it) }
    }
}

/**
 * The whole entry sequence, from the menu or the walk's magnifier. Opens the diff
 * of what is picked and does not move the cursor: the CLI has no verb for jumping
 * to an arbitrary position.
 */
internal fun goToEntry(project: Project) {
    val state = GitReviewService.getInstance(project).currentState()
    if (state.entries.isEmpty()) return
    val labels = state.entries.map {
        entryPickLabel(it, state.state?.position, state.subjects?.get(it.position)).label
    }.toTypedArray()
    val idx = UiMessages.choose(
        project,
        "Go to entry",
        UserCopy.PRODUCT_TITLE,
        labels,
    )
    if (idx < 0) return
    val cwd = pickSoleGitRoot(project)?.rootPath ?: return
    OpenEntryActions.openChange(project, state, state.entries[idx], cwd)
}

class StartReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        e.project?.let { StartWizard.run(it) }
    }
}

class ContinueReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val expected = captureToken(service.currentState())
        val branches = service.currentState().branches
        if (branches.isEmpty()) {
            UiMessages.info(project, UserCopy.NO_SAVED_REVIEWS)
            return
        }
        val labels = branches.mapIndexed { i, b ->
            val src = resumableSourceAt(branches, i)
            "${b.name}" + if (src != null) " (resumable)" else ""
        }.toTypedArray()
        val idx = UiMessages.choose(
            project,
            "Continue which saved review?",
            UserCopy.PRODUCT_TITLE,
            labels,
        )
        if (idx < 0) return
        val source = resumableSourceAt(branches, idx) ?: run {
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
        mutations(e)?.runSimple(
            "continueReview",
            ActionParams.Continue(source),
            expected = expected,
            progressTitle = UserCopy.continuingProgress(source),
            // La situacion entera cambia --no-review pasa a review--, y esto se
            // dispara tambien desde el menu Tools, con el panel cerrado.
            onDone = { if (it.ok) revealPanel(project, ControlId.CONTINUE_REVIEW) },
        )
    }
}

class FinishReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val state = service.currentState()
        if (state.readonly == true) {
            UiMessages.info(project, UserCopy.READONLY_FINISH)
            return
        }
        val source = state.state?.source ?: return
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        val reply = Bg.sync(project, UserCopy.FINISH_DESTINATIONS_PROMPT) {
            service.cliInvoker.invoke("finish", listOf("--destinations", "--porcelain"), cwd)
        }
        val destinations = if (reply.exitCode != 0 && reply.stderr.contains("unknown option --destinations")) {
            listOf("separate", "source")
        } else if (reply.exitCode == 0 && !reply.timedOut) {
            reply.stdout.lineSequence().mapNotNull { row ->
                when (row) {
                    "finish-destination\tworkspace" -> "workspace"
                    "finish-destination\tseparate" -> "separate"
                    "finish-destination\tsource\tequal" -> "source"
                    "finish-destination\tsource\tmissing" -> "missing"
                    "finish-destination\tupdate-source" -> "update-source"
                    else -> null
                }
            }.toList()
        } else emptyList()
        if (destinations.isEmpty()) {
            UiMessages.error(project, UiMessages.flatten(reply.stderr).ifEmpty { UserCopy.FINISH_DESTINATIONS_FAILED })
            return
        }
        val options = destinations.map {
            when (it) {
                "workspace" -> UserCopy.FINISH_LOCATION_WORKSPACE
                "source" -> UserCopy.FINISH_LOCATION_ONTO
                "missing" -> UserCopy.FINISH_LOCATION_CREATE
                "update-source" -> UserCopy.FINISH_LOCATION_UPDATE
                else -> UserCopy.FINISH_LOCATION_SEPARATE
            }
        }.toTypedArray()
        val idx = UiMessages.choose(
            project,
            UserCopy.FINISH_DESTINATIONS_PROMPT,
            UserCopy.finishLocationTitle(source),
            options,
        )
        if (idx < 0) return
        val destination = destinations[idx]
        mutations(e)?.runFinish(destination != "separate" && destination != "workspace", expected = captureToken(state),
            updateSource = destination == "update-source", workspace = destination == "workspace") { msg ->
            // El acuse del caso normal es el banner de finish-pending, asi que
            // el panel tiene que estar a la vista: Finish esta en su titulo pero
            // tambien en el menu Tools, donde puede no estarlo.
            revealPanel(project, ControlId.FINISH_REVIEW)
            if (msg != null) {
                UiMessages.info(project, msg)
            }
        }
    }

    override fun update(e: AnActionEvent) {
        val model = service(e)?.currentModel()
        e.presentation.isEnabled =
            model != null &&
                model.situation == Situation.REVIEW &&
                !model.readonly &&
                !model.busy
    }

    override fun getActionUpdateThread() =
        com.intellij.openapi.actionSystem.ActionUpdateThread.BGT
}

class AbortReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val initial = service(e)?.currentState() ?: return
        val source = initial.state?.source ?: return
        if (!UiMessages.confirm(
                project,
                ControlId.ABORT_REVIEW,
                UserCopy.abortTitle(source),
                UserCopy.ABORT_DETAIL,
                UserCopy.ABORT_BUTTON,
            )
        ) {
            return
        }
        mutations(e)?.runSimple(
            "abortReview",
            expected = captureToken(initial),
            progressTitle = UserCopy.abortingProgress(source),
        )
    }

    override fun update(e: AnActionEvent) {
        val model = service(e)?.currentModel()
        val sit = model?.situation
        e.presentation.isEnabled =
            model != null &&
                !model.busy &&
                (sit == Situation.REVIEW || sit == Situation.FINISH_CONFLICT)
    }

    override fun getActionUpdateThread() =
        com.intellij.openapi.actionSystem.ActionUpdateThread.BGT
}

class SaveReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val initial = service(e)?.currentState() ?: return
        val source = initial.state?.source ?: return
        if (!UiMessages.confirm(
                project,
                ControlId.SAVE_REVIEW,
                UserCopy.saveTitle(source),
                UserCopy.SAVE_DETAIL,
                UserCopy.SAVE_BUTTON,
            )
        ) {
            return
        }
        mutations(e)?.runSimple(
            "saveReview",
            expected = captureToken(initial),
            progressTitle = UserCopy.savingProgress(source),
        )
    }

    override fun update(e: AnActionEvent) {
        val model = service(e)?.currentModel()
        e.presentation.isEnabled =
            model != null &&
                model.situation == Situation.REVIEW &&
                !model.busy
    }

    override fun getActionUpdateThread() =
        com.intellij.openapi.actionSystem.ActionUpdateThread.BGT
}

class UndoFinishAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val m = mutations(e) ?: return
        runUndoFinish(project, m, service(e)?.currentState()?.situation)
    }
}

/** Shared by the menu action and the panel control. */
internal fun runUndoFinish(project: Project, mutations: MutationActions, situation: Situation?) {
    val expected = captureToken(GitReviewService.getInstance(project).currentState())
    val detail = if (situation == Situation.FINISH_CONFLICT) {
        UserCopy.UNDO_DETAIL_CONFLICT
    } else {
        UserCopy.UNDO_DETAIL_PENDING
    }
    if (!UiMessages.confirm(project, ControlId.UNDO_FINISH, UserCopy.UNDO_TITLE, detail, UserCopy.UNDO_BUTTON)) {
        return
    }
    mutations.runSimple(
        "undoFinish",
        ActionParams.UndoFinish(false),
        expected = expected,
        showFailure = false,
        progressTitle = UserCopy.UNDOING_PROGRESS,
    ) { done ->
        if (done.ok || done.stale || done.discarded) return@runSimple
        val text = com.ezevillo.gitreview.domain.flattenCliMessage(done.stderr)
        if (text.isEmpty()) {
            UiMessages.error(project, UserCopy.UNDO_ABORT_FAILED)
            return@runSimple
        }
        // Only when the CLI names --force as the escape (same gate as VS Code).
        if (!text.contains("--force")) {
            UiMessages.error(project, text)
            return@runSimple
        }
        if (!UiMessages.confirm(
                project,
                ControlId.UNDO_FINISH,
                text,
                UserCopy.UNDO_FORCE_DETAIL,
                UserCopy.UNDO_FORCE_BUTTON,
            )
        ) {
            return@runSimple
        }
        mutations.runSimple(
            "undoFinish",
            ActionParams.UndoFinish(true),
            expected = expected,
            progressTitle = UserCopy.FORCE_UNDOING_PROGRESS,
        )
    }
}

class ResumeFinishAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val state = service(e)?.currentState() ?: return
        val onto = state.finish?.onto == true
        mutations(e)?.runSimple(
            "resumeFinish",
            ActionParams.ResumeFinish(onto),
            progressTitle = UserCopy.RESUME_PROGRESS,
        )
    }
}

class OpenEntryAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val state = service.currentState()
        val entry = currentEntry(state.entries, state.state?.position) ?: return
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        OpenEntryActions.openEntry(project, state, entry, cwd)
    }
}

class OpenChangeAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val state = service.currentState()
        val entry = currentEntry(state.entries, state.state?.position) ?: return
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        OpenEntryActions.openChange(project, state, entry, cwd)
    }
}

class OpenAllChangesAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        OpenEntryActions.openAllChanges(project, service.currentState(), cwd)
    }
}

class SetBaseAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val candidates = service.currentState().candidates
        if (candidates.isNullOrEmpty()) {
            Bg.sync(project, "git review config") { service.refreshNow() }
        }
        val list = service.currentState().candidates
        if (list.isNullOrEmpty()) {
            UiMessages.error(project, UserCopy.NO_BRANCHES_FOR_BASE)
            return
        }
        val sorted = branchPickerItems(list)
        val names = sorted.map { branchPickerLabel(it) }.toTypedArray()
        val idx = UiMessages.choose(
            project,
            UserCopy.SET_BASE_PROMPT,
            UserCopy.SET_BASE_TITLE,
            names,
        )
        if (idx < 0) return
        mutations(e)?.runSimple("setBase", ActionParams.SetConfig("base", sorted[idx].name))
    }
}

class SetRemoteAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        Bg.sync(project, "git review config") { service.refreshNow() }
        val remotes = service.currentState().remotes
        if (remotes.isNullOrEmpty()) {
            UiMessages.error(project, UserCopy.NO_REMOTES)
            return
        }
        val sorted = remotes.sortedWith(
            compareByDescending<com.ezevillo.gitreview.domain.CandidateRemote> { it.current }
                .thenBy { it.name },
        )
        val names = sorted.map {
            if (it.current) "${it.name}  (current)" else it.name
        }.toTypedArray()
        val idx = UiMessages.choose(
            project,
            UserCopy.SET_REMOTE_PROMPT,
            UserCopy.SET_REMOTE_TITLE,
            names,
        )
        if (idx < 0) return
        mutations(e)?.runSimple("setRemote", ActionParams.SetConfig("remote", sorted[idx].name))
    }
}

class CleanReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val state = service(e)?.currentState()
        val pending = state?.let { pendingFinishInfo(it) }
        if (pending != null) {
            confirmAndRun(
                project,
                e,
                HousekeepingAction(HousekeepingKind.CLEAN_KEEP_FIXES, pending.first, onto = pending.second,
                    finishWorkspace = state.finishWorkspace != null),
            )
            return
        }
        val kinds = arrayOf(UserCopy.CLEAN_ONE_LABEL, UserCopy.CLEAN_ALL_LABEL)
        val idx = UiMessages.choose(
            project,
            "What to delete",
            UserCopy.CLEAN_PICK_TITLE,
            kinds,
        )
        if (idx < 0) return
        val action = when (idx) {
            0 -> {
                val src = pickSourceName(project, service(e), savedOnly = false, forClean = true)
                    ?: return
                HousekeepingAction(HousekeepingKind.CLEAN_ONE, src)
            }
            else -> HousekeepingAction(HousekeepingKind.CLEAN_ALL)
        }
        confirmAndRun(project, e, action)
    }
}

class ForgetReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val kinds = arrayOf(
            UserCopy.FORGET_SAVED_ONE_LABEL,
            UserCopy.FORGET_SAVED_ALL_LABEL,
            UserCopy.FORGET_DELTA_ONE_LABEL,
            UserCopy.FORGET_DELTA_ALL_LABEL,
            UserCopy.FORGET_DELTA_STALE_LABEL,
        )
        val idx = UiMessages.choose(
            project,
            "What to discard",
            UserCopy.FORGET_PICK_TITLE,
            kinds,
        )
        if (idx < 0) return
        val action = when (idx) {
            0 -> {
                val src = pickSourceName(project, service(e), savedOnly = true, forClean = false)
                    ?: return
                HousekeepingAction(HousekeepingKind.FORGET_SAVED_ONE, src)
            }
            1 -> HousekeepingAction(HousekeepingKind.FORGET_SAVED_ALL)
            2 -> {
                val src = pickSourceName(project, service(e), savedOnly = false, forClean = false)
                    ?: return
                HousekeepingAction(HousekeepingKind.FORGET_DELTA_ONE, src)
            }
            3 -> HousekeepingAction(HousekeepingKind.FORGET_DELTA_ALL)
            else -> HousekeepingAction(HousekeepingKind.FORGET_DELTA_STALE)
        }
        confirmAndRun(project, e, action)
    }
}

class DiscardInventoryAction : StateAction() {
    /**
     * Desde el panel el nombre ya viene de la fila; desde el menú se elige de ese
     * mismo inventario — filtrando al escribir, pero nunca inventando. Este verbo
     * borra ramas, así que un nombre que llega a la CLI sin haber estado en una
     * lista es un nombre que nadie verificó.
     */
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val names = service(e)?.currentState()?.branches.orEmpty()
            .map { it.name }
            .distinct()
        if (names.isEmpty()) {
            UiMessages.error(project, UserCopy.NO_REVIEWS_TO_DISCARD)
            return
        }
        val idx = UiMessages.choose(
            project,
            "Review branch to discard",
            "Discard",
            names.toTypedArray(),
        )
        if (idx < 0) return
        discardResolved(project, names[idx])
    }

    companion object {
        /** Panel path: review name already known from the inventory row. Confirmation still required. */
        fun discardResolved(project: Project, name: String) {
            val expected = captureToken(GitReviewService.getInstance(project).currentState())
            val src = sourceFromReviewName(name)
            val action = if (name.startsWith("review-saved/")) {
                HousekeepingAction(HousekeepingKind.FORGET_SAVED_ONE, src)
            } else {
                HousekeepingAction(HousekeepingKind.CLEAN_ONE, src)
            }
            val copy = confirmCopyFor(action)
            if (!UiMessages.confirm(project, ControlId.DISCARD_INVENTORY, copy.title, copy.detail, copy.button)) return
            MutationActions(project, GitReviewService.getInstance(project)).runHousekeeping(action, expected)
        }
    }
}

class PreviewEditsAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        preview(e, stat = false)
    }

    override fun update(e: AnActionEvent) {
        val model = service(e)?.currentModel()
        val sit = model?.situation
        e.presentation.isEnabled =
            model != null &&
                !model.busy &&
                (sit == Situation.REVIEW || sit == Situation.FINISH_CONFLICT)
    }

    override fun getActionUpdateThread() =
        com.intellij.openapi.actionSystem.ActionUpdateThread.BGT
}

class PreviewEditsStatAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        preview(e, stat = true)
    }
}

private fun preview(e: AnActionEvent, stat: Boolean) {
    val project = e.project ?: return
    val cwd = pickSoleGitRoot(project)?.rootPath ?: return
    val service = GitReviewService.getInstance(project)
    val state = service.currentState()
    if (state.situation != Situation.REVIEW && state.situation != Situation.FINISH_CONFLICT) {
        UiMessages.info(project, UserCopy.NO_ACTIVE_PREVIEW)
        return
    }
    val args = if (stat) listOf("--stat") else emptyList()
    val result = Bg.sync(project, "git review preview") {
        service.cliInvoker.invoke("preview", args, cwd)
    }
    if (result.exitCode != 0 || result.timedOut) {
        UiMessages.cliError(
            project,
            result.stderr,
            UserCopy.PREVIEW_FAILED,
            result.stdout,
        )
        return
    }
    val note = result.stderr.trim()
    if (note.isNotEmpty()) {
        UiMessages.info(project, note.lineSequence().map { it.trim() }.firstOrNull { it.isNotEmpty() } ?: note)
    }
    val body = result.stdout.ifEmpty { UserCopy.PREVIEW_EMPTY + "\n" }
    val suffix = if (stat) "-stat.txt" else ".diff"
    val tmp = File.createTempFile("git-review-preview", suffix)
    tmp.writeText(body)
    tmp.deleteOnExit()
    openInEditor(project, tmp) { UiMessages.info(project, body, "Preview edits") }
}

class CompareReviewAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val service = GitReviewService.getInstance(project)
        val cwd = pickSoleGitRoot(project)?.rootPath ?: return
        val suggestions = Bg.sync(project, UserCopy.COMPARE_TARGET_TITLE) {
            service.cliInvoker.invoke("compare", listOf("--sources", "--porcelain"), cwd)
        }
        val legacy = suggestions.exitCode != 0 && !suggestions.timedOut && suggestions.stderr.contains("unknown option --sources")
        if (!legacy && (suggestions.exitCode != 0 || suggestions.timedOut)) {
            UiMessages.error(project, UiMessages.flatten(suggestions.stderr).ifEmpty { UserCopy.COMPARE_FAILED })
            return
        }
        val literal = if (legacy) Bg.sync(project, UserCopy.COMPARE_TARGET_TITLE) {
            val config = service.cliInvoker.invoke("config", listOf("--porcelain"), cwd)
            com.ezevillo.gitreview.domain.compareRevisionItems(com.ezevillo.gitreview.domain.parseConfigPorcelain(config.stdout).candidates)
                .associate { it.label to it.value }
        } else emptyMap()
        val revisions = suggestions.stdout.lineSequence().map { it.split('\t') }
            .filter { it.size == 5 && it[0] == "compare-source" }.groupBy { it[1] }
        val tags = com.ezevillo.gitreview.domain.compareTagItems(suggestions.stdout).associate { it.label to it.value }
        fun pickRevision(title: String, context: String): String? {
            val name = UiMessages.chooseOrType(project, context, title, (revisions.keys + tags.keys + literal.keys).toTypedArray()) ?: return null
            tags[name]?.let { return it }
            if (legacy) return literal[name] ?: name
            val sources = revisions[name] ?: return name
            val labels = sources.map {
                when (it[2]) {
                    "remote" -> UserCopy.COMPARE_SOURCE_REMOTE.replace("{remote}", it[3])
                    "cached" -> UserCopy.COMPARE_SOURCE_CACHED.replace("{remote}", it[3])
                    else -> UserCopy.COMPARE_SOURCE_LOCAL
                }
            }.toTypedArray()
            val sourceTitle = UserCopy.COMPARE_SOURCE_TITLE.replace("{branch}", name)
            val choice = UiMessages.choose(project, "", sourceTitle, labels)
            return sources.getOrNull(choice)?.get(4)
        }
        val upperRef = pickRevision(UserCopy.COMPARE_TARGET_TITLE, UserCopy.COMPARE_REVISION_PROMPT) ?: return
        val lowerRef = pickRevision(UserCopy.COMPARE_BASE_TITLE, UserCopy.compareBasePrompt(upperRef) + " " + UserCopy.COMPARE_REVISION_PROMPT) ?: return
        val network = listOf(lowerRef, upperRef).any { it.startsWith("fetch:") }
        val report = Bg.sync(project, if (network) UserCopy.COMPARE_PREPARE_PROGRESS else UserCopy.COMPARE_LAYOUT_TITLE) {
            if (legacy) service.cliInvoker.invoke("config", listOf("--porcelain", "--compare", "--", lowerRef, upperRef), cwd)
            else service.cliInvoker.invoke("compare", listOf("--prepare", "--porcelain", "--", lowerRef, upperRef), cwd,
                network = network, timeoutMs = if (network) 300_000L else 120_000L)
        }
        if (report.exitCode != 0 || report.timedOut) {
            UiMessages.error(project, UiMessages.flatten(report.stderr).ifEmpty { UserCopy.COMPARE_FAILED })
            return
        }
        val token = report.stdout.lineSequence().firstOrNull { it.startsWith("comparison-prepared\t") }?.substringAfter('\t')
        if (token == null && !legacy) {
            UiMessages.error(project, UserCopy.COMPARE_FAILED)
            return
        }
        fun release() {
            if (token == null) return
            Bg.sync(project, UserCopy.COMPARE_LAYOUT_TITLE) {
                service.cliInvoker.invoke("compare", listOf("--release", "--", token), cwd)
            }
        }
        var opening = false
        try {
            opening = readComparison(e, project, service, cwd, lowerRef, upperRef, token, report.stdout, ::release)
        } finally {
            if (!opening) release()
        }
    }

    private fun readComparison(e: AnActionEvent, project: Project, service: GitReviewService, cwd: String,
                               lowerRef: String, upperRef: String, token: String?, stdout: String, release: () -> Unit): Boolean {
        val prepared = if (token == null) emptyList() else listOf("--prepared=$token")
        val offers = com.ezevillo.gitreview.domain.parseConfigPorcelain(stdout).offers
        val items = com.ezevillo.gitreview.domain.buildLayoutItems(offers)
        val layoutOptions = items.map { item ->
            val detail = when (item.draft) {
                com.ezevillo.gitreview.domain.DraftStep.CREATE -> UserCopy.COMPARE_DRAFT_DETAIL
                com.ezevillo.gitreview.domain.DraftStep.UPDATE -> UserCopy.COMPARE_DRAFT_UPDATE_DETAIL
                com.ezevillo.gitreview.domain.DraftStep.RESUME -> item.description
                null -> when (item.layout) {
                    ReviewLayout.WALK -> UserCopy.COMPARE_WALK_DETAIL
                    ReviewLayout.KEYS -> UserCopy.COMPARE_KEYS_DETAIL
                    ReviewLayout.STEP -> UserCopy.COMPARE_STEP_DETAIL
                    ReviewLayout.WHOLE -> UserCopy.COMPARE_WHOLE_DETAIL
                }
            }
            "${item.label} — $detail"
        }.toTypedArray()
        val layoutIdx = UiMessages.choose(project, UserCopy.comparisonSummary(lowerRef, upperRef), UserCopy.COMPARE_LAYOUT_TITLE, layoutOptions)
        if (layoutIdx < 0) return false
        val picked = items[layoutIdx]
        if (picked.draft != null) {
            if (picked.draft != com.ezevillo.gitreview.domain.DraftStep.RESUME) {
                val result = service.mutationLock.run {
                    Bg.sync(project, UserCopy.COMPARE_LAYOUT_TITLE) {
                        service.cliInvoker.invoke("walkthrough", listOf("draft", "--porcelain", "--compare") + prepared + listOf("--", lowerRef, upperRef), cwd)
                    }
                } ?: return false
                Bg.sync(project, UserCopy.COMPARE_LAYOUT_TITLE) { service.refreshNow() }
                if (result.exitCode != 0 || result.timedOut) {
                    UiMessages.error(project, UiMessages.flatten(result.stderr).ifEmpty { UserCopy.DRAFT_FAILED })
                    return false
                }
                if (picked.draft == com.ezevillo.gitreview.domain.DraftStep.UPDATE) {
                    com.ezevillo.gitreview.domain.parseMergedRecord(result.stdout)?.let {
                        UiMessages.info(project, UserCopy.draftUpdated(it.kept, it.added, it.dropped))
                    }
                }
            } else Bg.sync(project, UserCopy.COMPARE_LAYOUT_TITLE) { service.refreshNow() }
            revealPanel(project, ControlId.COMPARE_REVIEW)
            return false
        }
        val layout = picked.layout
        if (!UiMessages.confirm(
                project,
                ControlId.COMPARE_REVIEW,
                UserCopy.compareConfirmTitle(lowerRef, upperRef, layout),
                UserCopy.COMPARE_CONFIRM_DETAIL,
                UserCopy.COMPARE_BUTTON,
            )
        ) {
            return false
        }
        val flags = when (layout) {
            ReviewLayout.STEP -> listOf("--step")
            ReviewLayout.WHOLE -> listOf("--no-walk")
            ReviewLayout.KEYS -> listOf("--keys")
            ReviewLayout.WALK -> emptyList()
        }
        val mutation = mutations(e) ?: return false
        mutation.runSimple(
            "compareReview",
            ActionParams.Compare(flags + prepared, lowerRef, upperRef),
            progressTitle = UserCopy.comparingProgress(lowerRef, upperRef),
            onDone = { release() },
        )
        return true
    }
}

/**
 * Init, and the choice between reconciling and starting over, asked BEFORE the
 * verb runs.
 *
 * It used to hang off the CLI FAILING: init ran, and when it died because the
 * file was already there, that is where the overwrite was offered. Since init
 * updates instead of refusing, that path stopped existing -- and with it the only
 * way to reach --force from the panel.
 *
 * Nothing is asked when there is nothing to preserve (no walkthrough), and
 * nothing is asked over a SUPERSEDED one either: that file is another PR's, the
 * CLI starts over on its own, and offering to preserve it would be offering to
 * keep prose about a change that shipped.
 */
class WalkthroughInitAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        val m = mutations(e) ?: return
        val service = e.project?.let { GitReviewService.getInstance(it) }
        val cwd = pickSoleGitRoot(project)?.rootPath
        val state = service?.currentState()?.walkthrough
        val reconcilable = state != null &&
            state.state != WalkthroughState.ABSENT &&
            state.state != WalkthroughState.SUPERSEDED

        var force = false
        if (reconcilable) {
            when (
                UiMessages.choose(
                    project,
                    UserCopy.WALKTHROUGH_EXISTS_TITLE,
                    UserCopy.WALKTHROUGH_EXISTS_DETAIL,
                    UserCopy.WALKTHROUGH_UPDATE_BUTTON,
                    UserCopy.WALKTHROUGH_START_OVER_BUTTON,
                )
            ) {
                UiMessages.Choice.FIRST -> force = false
                UiMessages.Choice.SECOND -> force = true
                UiMessages.Choice.CANCELLED -> return
            }
        }

        m.runSimple(
            "walkthroughInit",
            ActionParams.WalkthroughInit(force),
            progressTitle = if (force) {
                UserCopy.WALKTHROUGH_OVERWRITE_PROGRESS
            } else {
                UserCopy.WALKTHROUGH_INIT_PROGRESS
            },
        ) { result ->
            if (result.ok) openWalkthroughFile(project, cwd)
        }
    }
}

class WalkthroughBuildAction : StateAction() {
    override fun perform(e: AnActionEvent) {
        val project = e.project ?: return
        if (!UiMessages.confirm(
                project,
                ControlId.WALKTHROUGH_BUILD,
                UserCopy.WALKTHROUGH_BUILD_TITLE,
                UserCopy.WALKTHROUGH_BUILD_DETAIL,
                UserCopy.WALKTHROUGH_BUILD_BUTTON,
            )
        ) {
            return
        }
        val cwd = pickSoleGitRoot(project)?.rootPath
        mutations(e)?.runSimple(
            "walkthroughBuild",
            progressTitle = UserCopy.WALKTHROUGH_BUILD_PROGRESS,
        ) { done ->
            if (done.ok) {
                // Sin toast: el build tiene DOS acuses visibles y este era el
                // tercero. El refresco deja la fila del walkthrough con su badge
                // al dia y su par annotated/total recontado, y la linea de abajo
                // abre el archivo en el editor.
                openWalkthroughFile(project, cwd)
            }
        }
    }
}

class InstallCliAction : AnAction(), DumbAware {
    override fun actionPerformed(e: AnActionEvent) {
        // Same as VS Code: open the install docs ("Other install options").
        BrowserUtil.browse(UserCopy.INSTALL_DOCS_URL)
    }
}

class ShowWhyAction : AnAction(), DumbAware {
    override fun actionPerformed(e: AnActionEvent) {
        val project = e.project ?: return
        val model = GitReviewService.getInstance(project).currentModel()
        val text = model.why?.text ?: model.why?.state?.id ?: return
        UiMessages.info(project, text, "Why")
    }
}

private fun confirmAndRun(project: Project, e: AnActionEvent, action: HousekeepingAction) {
    val expected = captureToken(GitReviewService.getInstance(project).currentState())
    val copy = confirmCopyFor(action)
    if (!UiMessages.confirm(project, ControlId.CLEAN_REVIEW, copy.title, copy.detail, copy.button)) return
    mutations(e)?.runHousekeeping(action, expected)
}

/**
 * A qué rama se le aplica un verbo de housekeeping — una de las reviews que este
 * cliente conoce, y sólo ésas. Un marcador --delta puede sobrevivir a toda rama de
 * review que lo hubiera nombrado, pero tipear ese nombre a ciegas no es la salida:
 * "Forget stale delta markers" es exactamente los marcadores cuya rama ya no
 * existe, y "Forget every delta marker" no pide nombrar nada. El picker filtra
 * mientras se escribe, así que escribir sigue llegando a la fila — sin poder
 * inventar una.
 */
private fun pickSourceName(
    project: Project,
    service: GitReviewService?,
    savedOnly: Boolean,
    forClean: Boolean,
): String? {
    val branches = service?.currentState()?.branches.orEmpty()
    val filtered = if (savedOnly) {
        branches.filter { it.saved || it.name.startsWith("review-saved/") }
    } else {
        branches
    }
    val names = filtered.map { sourceFromReviewName(it.name) }.distinct()
    val title = when {
        forClean -> UserCopy.CLEAN_BRANCH_TITLE
        savedOnly -> UserCopy.FORGET_SAVED_SOURCE_TITLE
        else -> UserCopy.FORGET_DELTA_SOURCE_TITLE
    }
    if (names.isEmpty()) {
        UiMessages.error(
            project,
            when {
                forClean -> UserCopy.NO_REVIEWS_TO_CLEAN
                savedOnly -> UserCopy.NO_SAVED_REVIEWS
                else -> UserCopy.NO_DELTA_SOURCES
            },
        )
        return null
    }
    val idx = UiMessages.choose(project, "Source branch name", title, names.toTypedArray())
    return if (idx < 0) null else names[idx]
}

private fun openWalkthroughFile(project: Project, cwd: String?) {
    if (cwd == null) return
    openInEditor(project, File(cwd, ".review/walkthrough.md"))
}

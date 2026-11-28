package com.ezevillo.gitreview.host
import com.ezevillo.gitreview.domain.isContinueReply
import com.ezevillo.gitreview.domain.parseContinueGuard
import com.ezevillo.gitreview.domain.reviewCheckoutPath

import com.ezevillo.gitreview.domain.CLI_PROBE_RETRIES
import com.ezevillo.gitreview.domain.CLI_PROBE_RETRY_DELAY_MS
import com.ezevillo.gitreview.domain.CliVerdict
import com.ezevillo.gitreview.domain.BranchFinish
import com.ezevillo.gitreview.domain.BranchRecord
import com.ezevillo.gitreview.domain.ReviewState
import com.ezevillo.gitreview.domain.Situation
import com.ezevillo.gitreview.domain.isOutdated
import com.ezevillo.gitreview.domain.parseConfigPorcelain
import com.ezevillo.gitreview.domain.parseListFixes
import com.ezevillo.gitreview.domain.parseListPorcelain
import com.ezevillo.gitreview.domain.parsePorcelain
import com.ezevillo.gitreview.domain.situationFor
import com.ezevillo.gitreview.domain.versionVerdict
import com.ezevillo.gitreview.domain.hasNavigationState
import com.ezevillo.gitreview.domain.isNavigationReply
import com.ezevillo.gitreview.domain.parseSaveReply
import com.ezevillo.gitreview.domain.hasSaveState
import com.ezevillo.gitreview.domain.SaveReply
import com.ezevillo.gitreview.domain.CommentsAddReply
import com.ezevillo.gitreview.domain.CommentsReport
import java.util.concurrent.atomic.AtomicLong

/**
 * Coalesced refresh of review state from CLI porcelain. No UI dependency.
 */
class ReviewStateManager(
    private val invoker: CliRunner,
    private val gitReviewPath: () -> String?,
) {
    private val generation = AtomicLong(0)
    private val stateGate = Any()
    @Volatile
    var current: ReviewState = ReviewState(situation = Situation.ERROR, stderr = "not refreshed yet")
        private set
    private var currentGeneration = -1L
    private var currentCwd: String? = null

    private var versionCheckedGeneration: Long = -1

    fun invalidateVersion() {
        versionCheckedGeneration = -1
    }

    private fun accept(gen: Long, state: ReviewState, onPrimary: ((ReviewState) -> Unit)? = null, cwd: String? = null) {
        synchronized(stateGate) {
            if (gen != generation.get()) return
            current = state
            currentGeneration = gen
            currentCwd = cwd
            // Keep publication and its in-memory notification ordered. Otherwise
            // an older callback could launch prose after a newer primary report.
            onPrimary?.invoke(state)
        }
    }

    fun commentsForComposer(cwd: String): CommentsReport? = synchronized(stateGate) {
        if (currentCwd != cwd || currentGeneration != generation.get() || current.guard == null) return@synchronized null
        val report = current.comments ?: return@synchronized null
        val identity = report.records("comments-identity").singleOrNull()?.firstOrNull()
        report.takeIf { it.guard != null && !it.loading && (identity == "fresh" || identity == "resolved") &&
            it.records("comments-diagnostic").none { diagnostic -> diagnostic[1] == "read" } }
    }

    fun captureCommentsAdd() = synchronized(stateGate) { PendingRead(generation.get(), current, null) }

    fun applyCommentsAdd(snapshot: PendingRead, reply: CommentsAddReply): ReviewState? = synchronized(stateGate) {
        if (current !== snapshot.state || snapshot.state.guard != reply.before ||
            !generation.compareAndSet(snapshot.generation, snapshot.generation + 1)) return@synchronized null
        snapshot.state.copy(guard = reply.after, comments = reply.report).also {
            current = it
            currentGeneration = snapshot.generation + 1
        }
    }

    /**
     * Full refresh. When [cwd] is null → multi-root / no-repo error situation.
     */
    fun refresh(cwd: String?, onPrimary: ((ReviewState) -> Unit)? = null): ReviewState =
        read(cwd, includeComments = true, publish = true, onPrimary = onPrimary)

    data class PendingRead(val generation: Long, val state: ReviewState, val cwd: String?)

    fun refreshPrimary(cwd: String?, navigationOutput: String? = null, onPrimary: ((ReviewState) -> Unit)? = null): PendingRead {
        val gen = generation.incrementAndGet()
        // An isolated resume reports state for the new checkout.
        val localOutput = navigationOutput?.takeIf { reviewCheckoutPath(it) == null }
        val saved = localOutput?.let { parseSaveReply(it) }
        val reply = if (saved != null) InvokeResult("", "", 2) else localOutput?.takeIf { isNavigationReply(it) || isContinueReply(it) }?.let { InvokeResult(it, "", 0) }
        val state = read(cwd, false, true, onPrimary, reply, true, gen, saved)
        return PendingRead(gen, state, cwd)
    }

    fun completeComments(pending: PendingRead): ReviewState? {
        if (pending.state.comments?.loading != true || pending.cwd == null || pending.generation != generation.get()) return null
        val report = invoker.invoke("comments", listOf("status", "--porcelain"), pending.cwd)
        val parsed = com.ezevillo.gitreview.domain.parseComments(report.stdout)
        val complete = pending.state.copy(comments = if (report.exitCode == 0 && !report.timedOut && report.errorCode == null) parsed else
            parsed.copy(rows = parsed.rows + com.ezevillo.gitreview.domain.CommentRow("comments-diagnostic", listOf("", "read", report.stderr))))
        accept(pending.generation, complete, cwd = pending.cwd)
        return complete.takeIf { current === it }
    }

    /** The mutation guard needs current product state, not document inventories. */
    fun readForMutation(cwd: String?, continueAction: Boolean = false): ReviewState {
        val captured = current
        if (captured.guard != null || (continueAction && captured.continueGuard != null)) {
            generation.incrementAndGet()
            return captured
        }
        return read(cwd, includeComments = false, publish = false)
    }

    private fun read(cwd: String?, includeComments: Boolean, publish: Boolean, onPrimary: ((ReviewState) -> Unit)? = null,
                     statusReply: InvokeResult? = null, deferComments: Boolean = false, readGeneration: Long? = null, saveReply: SaveReply? = null): ReviewState {
        val gen = readGeneration ?: generation.incrementAndGet()
        if (cwd == null) {
            val state = ReviewState(
                situation = Situation.ERROR,
                stderr = MULTI_ROOT_ERROR,
            )
            if (publish) accept(gen, state)
            return state
        }

        if (statusReply == null && (versionCheckedGeneration != gen || current.situation == Situation.CLI_MISSING)) {
            // Declaring the CLI missing takes EVIDENCE of absence, not any
            // failure at all: the first invocation of a startup is the one most
            // likely to go wrong for reasons that are not the CLI, and that is
            // where the install screen landed on top of an installed CLI. With
            // no evidence the probe is retried and the panel keeps waiting --
            // it has published nothing yet -- instead of answering.
            var ver = invoker.invoke("--version", emptyList(), cwd)
            var verdict = versionVerdict(ver.stderr, ver.exitCode, ver.errorCode, ver.timedOut)
            var attempt = 0
            while (verdict == CliVerdict.UNKNOWN && attempt < CLI_PROBE_RETRIES) {
                attempt++
                Thread.sleep(CLI_PROBE_RETRY_DELAY_MS)
                ver = invoker.invoke("--version", emptyList(), cwd)
                verdict = versionVerdict(ver.stderr, ver.exitCode, ver.errorCode, ver.timedOut)
            }
            if (verdict != CliVerdict.OK) {
                // A CLI that takes too long is the opposite of a CLI that is not
                // there, and offering "install it with npm" there sends the
                // reviewer to install what is already installed.
                val state = if (ver.timedOut) {
                    ReviewState(
                        situation = Situation.ERROR,
                        stderr = VERSION_TIMEOUT,
                    )
                } else {
                    ReviewState(
                        situation = Situation.CLI_MISSING,
                        stderr = ver.stderr.ifBlank { "CLI not found" },
                    )
                }
                if (publish && gen == generation.get()) {
                    accept(gen, state)
                    versionCheckedGeneration = gen
                }
                return state
            }
            // No version line means nothing to compare: the CLI answered, and
            // the status that follows judges better than isOutdated(""), which
            // returns true.
            val version = ver.stdout.trim()
            if (version.isNotEmpty() && isOutdated(version)) {
                val state = ReviewState(
                    situation = Situation.CLI_OUTDATED,
                    stderr = "installed version: $version",
                )
                if (publish && gen == generation.get()) {
                    accept(gen, state)
                    versionCheckedGeneration = gen
                }
                return state
            }
            versionCheckedGeneration = gen
        }

        val status = statusReply ?: invoker.invoke("status", listOf("--porcelain"), cwd)
        if (status.timedOut) {
            val state = ReviewState(
                situation = Situation.ERROR,
                stderr = "status --porcelain timed out",
            )
            if (publish) accept(gen, state)
            return state
        }

        var branches = emptyList<com.ezevillo.gitreview.domain.BranchRecord>()
        var continueGuard: String? = null
        var fixes = emptyList<com.ezevillo.gitreview.domain.FixesRecord>()
        var config: com.ezevillo.gitreview.domain.EffectiveConfig? = null
        var candidates: List<com.ezevillo.gitreview.domain.CandidateBranch>? = null
        var remotes: List<com.ezevillo.gitreview.domain.CandidateRemote>? = null
        var drafts: List<com.ezevillo.gitreview.domain.DraftRecord>? = null
        var guides: List<com.ezevillo.gitreview.domain.GuideRecord>? = null
        var walkthrough: com.ezevillo.gitreview.domain.WalkthroughRecord? = null

        val hasFinishConflict = if (status.exitCode == 0) {
            try {
                parsePorcelain(status.stdout).finish != null
            } catch (_: Exception) {
                false
            }
        } else false

        if (status.exitCode == 2) {
            val list = saveReply?.let { InvokeResult(it.list, "", 0) } ?: invoker.invoke("list", listOf("--porcelain"), cwd)
            if (list.exitCode == 0 && !list.timedOut && list.errorCode == null) {
                try {
                    // One invocation, two readings: the fixes branches travel in
                    // the same output as the inventory, so the footer section
                    // costs no extra process per refresh.
                    branches = parseListPorcelain(list.stdout)
                    continueGuard = parseContinueGuard(list.stdout)
                    fixes = parseListFixes(list.stdout)
                } catch (_: Exception) {
                    branches = emptyList()
                    fixes = emptyList()
                }
            }
            val cfg = saveReply?.let { InvokeResult(it.config, "", 0) } ?: invoker.invoke("config", listOf("--porcelain"), cwd)
            if (cfg.exitCode == 0 && !cfg.timedOut) {
                try {
                    val parsed = parseConfigPorcelain(cfg.stdout)
                    config = parsed.config
                    candidates = parsed.candidates
                    remotes = parsed.remotes
                    drafts = parsed.drafts
                    guides = parsed.guides
                    walkthrough = parsed.walkthrough
                } catch (_: Exception) {
                    // leave null
                }
            }
        }

        val hasFinishPending = branches.any { it.finish?.state == "pending" }
        val situation = situationFor(status.exitCode, hasFinishConflict, hasFinishPending)

        val state = when (situation) {
            Situation.REVIEW, Situation.FINISH_CONFLICT -> {
                try {
                    val porcelain = parsePorcelain(status.stdout)
                    val isolatedClosed = porcelain.finishWorkspace != null && porcelain.finish == null
                    ReviewState(
                        situation = if (isolatedClosed) Situation.FINISH_PENDING else situation,
                        finishWorkspace = porcelain.finishWorkspace,
                        state = porcelain.state,
                        entries = porcelain.entries,
                        files = porcelain.files,
                        branches = if (isolatedClosed) listOf(BranchRecord(porcelain.state.branch, saved = false,
                            current = true, orphan = false, mode = porcelain.state.mode, finish = BranchFinish("pending", false))) else emptyList(),
                        subjects = porcelain.subjects,
                        authors = porcelain.authors,
                        base = porcelain.base,
                        comparison = porcelain.comparison,
                        finish = porcelain.finish,
                        readonly = porcelain.readonly,
                        keysOnly = porcelain.keysOnly,
                        draft = porcelain.draft,
                        draftPath = porcelain.draftPath,
                    )
                } catch (e: Exception) {
                    // Lo que dijo la CLI le gana a lo que dice el parser: una
                    // porcelain ilegible es mas seguido una CLI que ya se
                    // explico que un bug del tokenizador, y sobre lo primero el
                    // revisor puede hacer algo. Los otros dos clientes ya
                    // preferian el stderr; este publicaba el mensaje del parser
                    // y se comia la unica frase accionable.
                    ReviewState(
                        situation = Situation.ERROR,
                        stderr = status.stderr.trim().ifEmpty {
                            e.message ?: "failed to parse status porcelain"
                        },
                    )
                }
            }
            Situation.NO_REVIEW, Situation.FINISH_PENDING -> ReviewState(
                situation = situation,
                continueGuard = continueGuard,
                branches = branches,
                fixes = fixes,
                config = config,
                candidates = candidates,
                remotes = remotes,
                drafts = drafts,
                guides = guides,
                walkthrough = walkthrough,
            )
            Situation.OUT_OF_RANGE -> ReviewState(
                situation = situation,
                stderr = status.stderr,
            )
            else -> ReviewState(
                situation = situation,
                stderr = status.stderr.ifBlank { "status failed (exit ${status.exitCode})" },
            )
        }

        val commentsPending = deferComments && (status.exitCode == 0 || status.exitCode == 2)
        val guarded = state.copy(guard = com.ezevillo.gitreview.domain.parseStateGuard(status.stdout),
            navigationState = hasNavigationState(status.stdout),
            saveState = hasSaveState(status.stdout),
            commentsPaths = com.ezevillo.gitreview.domain.hasCommentPaths(status.stdout),
            inlineWhy = com.ezevillo.gitreview.domain.parseInlineWhy(status.stdout),
            comments = if (commentsPending) com.ezevillo.gitreview.domain.CommentsReport(loading = true) else state.comments)
        val complete = if (includeComments && (status.exitCode == 0 || status.exitCode == 2)) {
            if (publish && gen == generation.get()) {
                val primary = guarded.copy(comments = com.ezevillo.gitreview.domain.CommentsReport(loading = true))
                accept(gen, primary, onPrimary, cwd)
            }
            val report = invoker.invoke("comments", listOf("status", "--porcelain"), cwd)
            val parsed = com.ezevillo.gitreview.domain.parseComments(report.stdout)
            guarded.copy(comments = if (report.exitCode == 0 && !report.timedOut && report.errorCode == null) parsed else
                parsed.copy(rows = parsed.rows + com.ezevillo.gitreview.domain.CommentRow("comments-diagnostic", listOf("", "read", report.stderr))))
        } else guarded
        if (publish) accept(gen, complete, if (deferComments) onPrimary else null, cwd)
        return complete
    }

    companion object {
        /**
         * A version probe that ran out of time: the CLI is there and slow, not
         * absent, so what the panel says is where to look.
         */
        const val VERSION_TIMEOUT: String =
            "`git review --version` did not finish in time and was stopped. " +
                "Run it in a terminal to see how long it takes. " +
                "See the git review log in Help > Show Log."

        const val MULTI_ROOT_ERROR: String =
            "Open a single-folder workspace that is a git repository. git review uses " +
                "one root (like the CLI cwd); multi-root is not supported."
    }
}

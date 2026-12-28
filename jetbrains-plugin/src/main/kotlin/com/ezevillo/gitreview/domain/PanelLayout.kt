package com.ezevillo.gitreview.domain

/**
 * Pure projection of [PanelModel] into an ordered panel layout.
 * Domain-pure: no IntelliJ Platform imports (checkDomainNoIntellij).
 */

/** Loading thresholds (match vscode-extension panelHtml.ts). */
const val SKELETON_DELAY_MS: Long = 120
const val WHY_CEILING_MS: Long = 800

enum class Emphasis {
    PRIMARY, SECONDARY, LINK, ICON;

    val id: String
        get() = when (this) {
            PRIMARY -> "primary"
            SECONDARY -> "secondary"
            LINK -> "link"
            ICON -> "icon"
        }
}

/**
 * Closed set of control ids: body + 5 title bar.
 * Excluded palette-only actions are intentionally not representable here.
 */
enum class ControlId {
    DELETE_COMMENT_ENTRY, DELETE_COMMENTS, ADD_COMMENT, INIT_COMMENTS, OPEN_COMMENTS, COPY_COMMENT_PATH, RENUMBER_COMMENTS, OPEN_COMMENT_DIFF, PREPARE_SHARED_COMMENTS,
    // Body (21)
    OPEN_ENTRY,
    OPEN_CHANGE,
    OPEN_FINISH_RESULT,
    OPEN_ALL_CHANGES,
    SHOW_WHY,
    NEXT,
    PREV,
    GO_TO_ENTRY,
    INSTALL_CLI,
    COPY_CLI_INSTALL,
    OUT_OF_RANGE_HELP,
    CONTINUE_REVIEW,
    START_REVIEW,
    SET_BASE,
    SET_REMOTE,
    UNDO_FINISH,
    RESUME_FINISH,
    DISCARD_INVENTORY,
    // Draft block: four BODY controls, not product actions -- not in the action
    // matrix, not in the Tools menu; the canonical's fixed count of 27 does not
    // move. Same treatment below for the walkthrough row, the fixes section and
    // OPEN_SUPPORT: a control with no row to draw it has no subject.
    OPEN_DRAFT,
    COPY_DRAFT_PROMPT,
    START_FROM_DRAFT,
    DISCARD_DRAFT,
    OPEN_GUIDE,
    CREATE_GUIDE,
    DISCARD_GUIDE,
    OPEN_WALKTHROUGH,
    COPY_WALKTHROUGH_PROMPT,
    DISCARD_FIXES,
    // Whole-section subject, not one row; runs clean --fixes-only with no
    // branch (see noReviewReadyBlocks for why that never touches review/*).
    DISCARD_ALL_FIXES,
    CLEAN_REVIEW,
    COMPARE_REVIEW,
    WALKTHROUGH_INIT,
    WALKTHROUGH_BUILD,
    OPEN_SUPPORT,
    // Title bar (5) — refresh is title-only
    REFRESH,
    FINISH_REVIEW,
    SAVE_REVIEW,
    ABORT_REVIEW,
    PREVIEW_EDITS,
    ;

    val wire: String
        get() = when (this) {
            DELETE_COMMENT_ENTRY -> "deleteCommentEntry"
            DELETE_COMMENTS -> "deleteComments"
            ADD_COMMENT -> "addComment"
            INIT_COMMENTS -> "initComments"
            OPEN_COMMENTS -> "openComments"
            COPY_COMMENT_PATH -> "copyCommentPath"
            RENUMBER_COMMENTS -> "renumberComments"
            OPEN_COMMENT_DIFF -> "openCommentDiff"
            PREPARE_SHARED_COMMENTS -> "prepareSharedComments"
            OPEN_ENTRY -> "openEntry"
            OPEN_CHANGE -> "openChange"
            OPEN_FINISH_RESULT -> "openFinishResult"
            OPEN_ALL_CHANGES -> "openAllChanges"
            SHOW_WHY -> "showWhy"
            NEXT -> "next"
            PREV -> "prev"
            GO_TO_ENTRY -> "goToEntry"
            INSTALL_CLI -> "installCli"
            COPY_CLI_INSTALL -> "copyCliInstall"
            OUT_OF_RANGE_HELP -> "outOfRangeHelp"
            CONTINUE_REVIEW -> "continueReview"
            START_REVIEW -> "startReview"
            SET_BASE -> "setBase"
            SET_REMOTE -> "setRemote"
            UNDO_FINISH -> "undoFinish"
            RESUME_FINISH -> "resumeFinish"
            DISCARD_INVENTORY -> "discardInventory"
            OPEN_DRAFT -> "openDraft"
            COPY_DRAFT_PROMPT -> "copyDraftPrompt"
            START_FROM_DRAFT -> "startFromDraft"
            DISCARD_DRAFT -> "discardDraft"
            OPEN_GUIDE -> "openGuide"
            CREATE_GUIDE -> "createGuide"
            DISCARD_GUIDE -> "discardGuide"
            OPEN_WALKTHROUGH -> "openWalkthrough"
            COPY_WALKTHROUGH_PROMPT -> "copyWalkthroughPrompt"
            DISCARD_FIXES -> "discardFixes"
            DISCARD_ALL_FIXES -> "discardAllFixes"
            CLEAN_REVIEW -> "cleanReview"
            COMPARE_REVIEW -> "compareReview"
            WALKTHROUGH_INIT -> "walkthroughInit"
            WALKTHROUGH_BUILD -> "walkthroughBuild"
            OPEN_SUPPORT -> "openSupport"
            REFRESH -> "refresh"
            FINISH_REVIEW -> "finishReview"
            SAVE_REVIEW -> "saveReview"
            ABORT_REVIEW -> "abortReview"
            PREVIEW_EDITS -> "previewEdits"
        }

    companion object {
        fun fromWire(id: String): ControlId? = entries.find { it.wire == id }
    }
}

/** Controls that show a confirmation dialog before mutating (canonical `confirms:`). */
// START_REVIEW no esta: el asistente ya pregunta cuatro cosas y `start` no
// destruye nada -- se niega solo con el arbol sucio, y una review empezada se
// cancela con un boton del panel. Ver el canonico, bloque no-review.
private val CONFIRMING_IDS: Set<ControlId> = setOf(
    ControlId.DELETE_COMMENTS,
    ControlId.DELETE_COMMENT_ENTRY,
    ControlId.CONTINUE_REVIEW,
    ControlId.DISCARD_INVENTORY,
    ControlId.DISCARD_DRAFT,
    ControlId.DISCARD_GUIDE,
    ControlId.DISCARD_FIXES,
    ControlId.DISCARD_ALL_FIXES,
    ControlId.CLEAN_REVIEW,
    ControlId.UNDO_FINISH,
    ControlId.COMPARE_REVIEW,
    ControlId.WALKTHROUGH_INIT,
    ControlId.WALKTHROUGH_BUILD,
    ControlId.SAVE_REVIEW,
    ControlId.ABORT_REVIEW,
)

fun requiresConfirmation(id: ControlId): Boolean = id in CONFIRMING_IDS

/**
 * Mutaciones que traen el panel a la vista (`reveals:` del canónico): solo las
 * que hacen nacer un bloque que antes no estaba. Ver CLAUDE.md, "La copy de
 * los paneles".
 */
private val REVEALING_IDS: Set<ControlId> = setOf(
    ControlId.ADD_COMMENT,
    ControlId.COMPARE_REVIEW,
    ControlId.START_REVIEW,
    ControlId.START_FROM_DRAFT,
    ControlId.CONTINUE_REVIEW,
    ControlId.FINISH_REVIEW,
)

fun revealsPanel(id: ControlId): Boolean = id in REVEALING_IDS

data class Control(
    val id: ControlId,
    val label: String?,
    val accessibleName: String,
    val emphasis: Emphasis,
    val enabled: Boolean = true,
    val tooltip: String? = null,
    val index: Int? = null,
    /** openSupport allowlist id; null for every other control. */
    val supportLinkId: String? = null,
) {
    init {
        if (label == null) {
            require(emphasis == Emphasis.ICON) {
                "Control ${id.wire}: null label requires ICON emphasis"
            }
            require(accessibleName.isNotEmpty()) {
                "Control ${id.wire}: icon controls need a non-empty accessibleName"
            }
        }
        // index is only allowed on row items; enforced at Block construction time.
    }
}

data class FileRow(
    val display: String,
    val index: Int,
    val lastOpened: Boolean,
)

/**
 * A row of the draft block: branch, CLI-reported progress, and the controls
 * for that row. Labelled controls render as the button pair below; ICON ones
 * sit in the header beside the progress. The renderer splits on emphasis, so
 * this list's order is what each half uses.
 */
data class DraftRow(
    val name: String,
    val meta: String,
    val controls: List<Control>,
) {
    init {
        for (c in controls) {
            require(c.index != null) {
                "Draft control ${c.id.wire} must carry an index"
            }
        }
    }
}

/**
 * A row of the authoring-guide block: which guide, its CLI-reported badge, and
 * the controls for that row. Same two-place shape as [DraftRow]. Discard is
 * the one exception: only the reviewer's own guide has it, since the shared
 * guide is a tracked file and removing it means `git rm` plus a commit.
 */
data class GuideRow(
    val name: String,
    val badge: String,
    val controls: List<Control>,
) {
    init {
        for (c in controls) {
            require(c.index != null) {
                "Guide control ${c.id.wire} must carry an index"
            }
        }
    }
}

data class InventoryRow(
    val name: String,
    val badges: List<String>,
    val meta: String,
    val controls: List<Control>,
    val helpTooltip: String? = null,
) {
    init {
        for (c in controls) {
            require(c.index != null) {
                "Inventory control ${c.id.wire} must carry an index"
            }
        }
        // helpTooltip is required when the row has no controls and is not the
        // current review.
    }
}

enum class SkeletonShape {
    POS, NUM, TITLE, WHY_LINE, BAR,
}

sealed class Block {
    data class IdentityBar(
        val mode: String,
        /**
         * De quién es el orden de lectura: una precisión sobre el modo (el
         * mismo "walk (draft)" que escribe la terminal), no un bloque ni
         * control nuevo -- `panel_layout` no cambia.
         */
        val draft: Boolean = false,
        val name: String,
        val tip: String? = null,
        val position: Int? = null,
        val total: Int? = null,
        val skeleton: Boolean = false,
    ) : Block()

    data class Note(val text: String) : Block()

    /**
     * @param separated a rule above the paragraph: separates "you already have
     *   these reviews" from "this is how you start one". Lives on the
     *   paragraph, not the list, so the empty state is untouched with no
     *   reviews.
     */
    data class Paragraph(
        val text: String,
        val muted: Boolean = false,
        val separated: Boolean = false,
    ) : Block()
    data class Heading(val text: String) : Block()

    data class Banner(
        val paragraphs: List<String>,
        val row: Row,
    ) : Block()

    data class CodeCommand(
        val command: String,
        val copy: Control,
    ) : Block()

    data class EntryHead(
        val position: Int,
        val identifier: String? = null,
        val author: String? = null,
        val badge: String? = null,
        val skeleton: Boolean = false,
    ) : Block()

    data class EntryTitle(
        val text: String,
        val muted: Boolean = false,
        val skeleton: Boolean = false,
    ) : Block()

    data class Why(
        val state: WhyState,
        val text: String? = null,
        val uncovered: Boolean = false,
    ) : Block()

    data class Row(val controls: List<Control>) : Block() {
        init {
            require(controls.size in 1..3) {
                "Row must have 1 to 3 controls, got ${controls.size}"
            }
        }
    }

    /**
     * [filterScope] names the list the filter was typed for — another review or
     * another commit starts without it — and is null when none is offered.
     */
    data class FileRows(val rows: List<FileRow>, val filterScope: String? = null) : Block()
    data class InventoryRows(val rows: List<InventoryRow>) : Block()
    data class DraftRows(val rows: List<DraftRow>) : Block()

    data class GuideRows(val rows: List<GuideRow>) : Block()

    /**
     * The branches of edits a finish left behind, one row each. Reuses
     * [GuideRow] (name, badge, controls) like [WalkthroughRow] does -- one
     * shape covers every row this panel draws.
     */
    data class FixesRows(val rows: List<GuideRow>) : Block()

    /**
     * The author's own walkthrough, one row above the guides. Drawn only when
     * the CLI reports the record; against an older CLI it degrades away like
     * the guides and drafts do.
     */
    data class WalkthroughRow(val row: GuideRow) : Block()

    data class ToolsSection(
        val title: String,
        val blocks: List<Block>,
    ) : Block() {
        init {
            require(blocks.none { it is ToolsSection || it is Banner }) {
                "ToolsSection cannot nest Banner/ToolsSection"
            }
        }
    }

    data class Stderr(val text: String) : Block()

    data class EmptyMessage(
        val text: String,
        val control: Control? = null,
        val stderr: String? = null,
    ) : Block()

    data class Skeleton(val shape: SkeletonShape) : Block()
}

data class ReviewComments(val details: List<Block>, val capture: Block.Row?)

data class PanelLayout(
    val situation: Situation,
    val blocks: List<Block>,
    val titleActions: List<Control>,
    val fillsHeight: Boolean = false,
    val reviewComments: ReviewComments? = null,
) {
    init {
        val controls = collectControls()
        // One PRIMARY per situation, over controls that are NOT row controls: a
        // row control repeats once per row (e.g. per draft), so counting it
        // would make the rule depend on how many rows happen to exist.
        val primaries = controls.count { it.emphasis == Emphasis.PRIMARY && it.index == null }
        require(primaries <= 1) {
            "At most one PRIMARY control per situation, found $primaries"
        }
        // index is only allowed on the row blocks below; FileRows carries its
        // index on FileRow, not on a Control.
        for (c in controls) {
            if (c.index != null) {
                require(hostedByInventory(blocks, c) || reviewComments?.let { hostedByInventory(it.details, c) } == true) {
                    "index only allowed on InventoryRows controls (${c.id.wire})"
                }
            }
        }
    }

    fun collectControls(): List<Control> {
        val out = ArrayList<Control>()
        fun walk(bs: List<Block>) {
            for (b in bs) {
                when (b) {
                    is Block.Row -> out.addAll(b.controls)
                    is Block.Banner -> out.addAll(b.row.controls)
                    is Block.CodeCommand -> out.add(b.copy)
                    is Block.EmptyMessage -> b.control?.let { out.add(it) }
                    is Block.InventoryRows -> b.rows.forEach { out.addAll(it.controls) }
                    is Block.DraftRows -> b.rows.forEach { out.addAll(it.controls) }
                    // GuideRows and FixesRows are collected too, even though
                    // their controls are per-row: this list feeds the contract
                    // gate (and the two invariants above), and skipping either
                    // would make a whole panel section invisible to both.
                    is Block.GuideRows -> b.rows.forEach { out.addAll(it.controls) }
                    is Block.FixesRows -> b.rows.forEach { out.addAll(it.controls) }
                    is Block.WalkthroughRow -> out.addAll(b.row.controls)
                    is Block.ToolsSection -> walk(b.blocks)
                    else -> Unit
                }
            }
        }
        walk(blocks)
        reviewComments?.let {
            walk(it.details)
            it.capture?.let { row -> out.addAll(row.controls) }
        }
        out.addAll(titleActions)
        return out
    }
}

/** Whether [c] is one of the controls of a ROW block reachable from [blocks]. */
private fun hostedByInventory(blocks: List<Block>, c: Control): Boolean = blocks.any { b ->
    when (b) {
        is Block.InventoryRows -> b.rows.any { r -> r.controls.any { it === c } }
        is Block.DraftRows -> b.rows.any { r -> r.controls.any { it === c } }
        is Block.GuideRows -> b.rows.any { r -> r.controls.any { it === c } }
        is Block.FixesRows -> b.rows.any { r -> r.controls.any { it === c } }
        is Block.WalkthroughRow -> b.row.controls.any { it === c }
        is Block.ToolsSection -> hostedByInventory(b.blocks, c)
        else -> false
    }
}

private fun ctrl(
    id: ControlId,
    label: String?,
    emphasis: Emphasis,
    enabled: Boolean = true,
    accessibleName: String? = null,
    tooltip: String? = null,
    index: Int? = null,
    supportLinkId: String? = null,
): Control {
    val name = accessibleName
        ?: label
        ?: id.wire
    return Control(
        id = id,
        label = label,
        accessibleName = name,
        emphasis = emphasis,
        enabled = enabled,
        tooltip = tooltip,
        index = index,
        supportLinkId = supportLinkId,
    )
}

private fun pad(position: Int): String =
    if (position < 10) "0$position" else position.toString()

private fun tipShort(tip: String?): String? = tip?.take(7)

private fun entryBadge(entry: PanelEntry, mode: ReviewMode?): String? = when {
    entry.essential -> "key"
    mode == ReviewMode.WALK && !entry.annotated -> "not covered"
    entry.banked -> "edits"
    else -> null
}

private fun inventoryMeta(r: PanelReview): String = when {
    r.orphan -> "details are gone"
    r.position != null && r.total != null -> "${r.mode?.id ?: "?"} · ${r.position}/${r.total}"
    r.mode != null -> r.mode.id
    else -> "details are gone"
}

private fun inventoryHelp(r: PanelReview): String {
    val finish = r.finish
    if (finish != null) {
        val source = if (r.name.startsWith("review/")) r.name.removePrefix("review/") else r.name
        return if (finish.state == "pending") {
            val dest = if (finish.onto) source else "review-fixes/$source"
            "Finish waiting on $dest — use Undo above."
        } else {
            "Finish stopped mid-conflict — switch to this branch to resolve or undo."
        }
    }
    return "Still active — switch to this branch to work on it."
}

private fun notes(model: PanelModel): List<Block.Note> {
    val out = ArrayList<Block.Note>()
    model.comparison?.let { c -> out.addAll(UserCopy.comparisonLines(c).map { Block.Note(it) }) }
    if (model.readonly) {
        out.add(Block.Note(UserCopy.COMPARE_READONLY_NOTE))
    }
    if (model.keysOnly) {
        out.add(Block.Note("Keys-only: entries marked key, then any file the walkthrough does not cover."))
    }
    if (model.baseMoved) {
        out.add(Block.Note("The base moved: fewer entries remain in range than when the review started."))
    }
    if (model.degraded) {
        out.add(Block.Note("The walkthrough does not cover the review's current range; showing the full range diff."))
    }
    if (model.comparison == null) model.base?.let { out.add(Block.Note("Range built against $it.")) }
    return out
}

private fun identityBar(model: PanelModel, skeleton: Boolean = false): Block.IdentityBar {
    val name = model.source ?: model.branch ?: "?"
    val displayName = if (model.repoLabel != null) "$name · ${model.repoLabel}" else name
    return Block.IdentityBar(
        mode = model.mode?.id ?: "?",
        draft = model.draft,
        name = displayName,
        tip = tipShort(model.tip),
        position = if (skeleton) null else model.position,
        total = if (skeleton) null else model.total,
        skeleton = skeleton,
    )
}

private fun openRow(model: PanelModel, enabled: Boolean): Block.Row {
    return if (model.mode == ReviewMode.STEP) {
        Block.Row(listOf(ctrl(ControlId.OPEN_CHANGE, "Diff", Emphasis.SECONDARY, enabled)))
    } else {
        Block.Row(
            listOf(
                ctrl(ControlId.OPEN_ENTRY, "File", Emphasis.SECONDARY, enabled),
                ctrl(ControlId.OPEN_CHANGE, "Diff", Emphasis.SECONDARY, enabled),
            ),
        )
    }
}

private fun navRow(model: PanelModel, enabled: Boolean): Block.Row {
    val baseEnabled = enabled && !model.busy
    return Block.Row(
        listOfNotNull(
            ctrl(
                ControlId.PREV,
                label = null,
                emphasis = Emphasis.ICON,
                enabled = baseEnabled && !model.atFirst,
                accessibleName = "Previous entry",
            ),
            ctrl(
                ControlId.NEXT,
                label = null,
                emphasis = Emphasis.ICON,
                enabled = baseEnabled && !model.atLast,
                accessibleName = "Next entry",
            ),
            // Walk is the only mode that does not list its files. Opens the diff
            // of the one picked; the cursor stays where it is.
            if (model.mode == ReviewMode.WALK) {
                ctrl(
                    ControlId.GO_TO_ENTRY,
                    label = null,
                    emphasis = Emphasis.ICON,
                    enabled = baseEnabled,
                    accessibleName = "Go to entry",
                )
            } else {
                null
            },
        ),
    )
}

private fun whyBlock(why: PanelWhy, entry: PanelEntry?, mode: ReviewMode?): Block.Why {
    val uncovered = mode == ReviewMode.WALK && entry?.annotated == false
    return when (why.state) {
        WhyState.PRESENT -> Block.Why(WhyState.PRESENT, why.text, uncovered = false)
        WhyState.ABSENT -> Block.Why(
            WhyState.ABSENT,
            text = if (uncovered) {
                "This file changes in the review and the walkthrough does not annotate it."
            } else {
                "This entry has no explanation."
            },
            uncovered = uncovered,
        )
        WhyState.FAILED -> Block.Why(WhyState.FAILED, "Could not read the why for this entry.")
        WhyState.LOADING -> Block.Why(WhyState.LOADING)
    }
}

private fun entryBlocks(model: PanelModel, enabled: Boolean, includeNav: Boolean): List<Block> {
    val current = model.current
    if (current == null) {
        return listOf(
            Block.EmptyMessage("The cursor does not point at any entry in the sequence."),
        )
    }
    val out = ArrayList<Block>()
    val named = model.mode == ReviewMode.STEP && current.subject != null
    out.add(
        Block.EntryHead(
            position = current.position,
            identifier = if (named) current.display else null,
            author = if (named) current.author else null,
            badge = entryBadge(current, model.mode),
        ),
    )
    if (named && current.subject.isEmpty()) {
        out.add(Block.EntryTitle("This commit has no subject.", muted = true))
    } else {
        out.add(Block.EntryTitle(if (named) current.subject else current.display))
    }
    if (model.mode == ReviewMode.WALK) {
        val why = model.why
        if (why != null) {
            out.add(whyBlock(why, current, model.mode))
            if (why.state == WhyState.PRESENT) {
                out.add(
                    Block.Row(
                        listOf(
                            ctrl(ControlId.SHOW_WHY, "open in editor", Emphasis.LINK, enabled),
                        ),
                    ),
                )
            }
        }
    }
    out.add(openRow(model, enabled))
    // Step: file inventory of the current commit under the Diff of the commit
    // (same selectable rows as whole; openChange with index opens one path).
    if (model.mode == ReviewMode.STEP) {
        out.addAll(fileInventoryBlocks(model, enabled, unit = "commit", includeOpenAll = false))
    }
    if (includeNav && !model.navigationLocked) {
        out.add(navRow(model, enabled))
    }
    return out
}

private fun wholeBlocks(model: PanelModel, enabled: Boolean): List<Block> =
    fileInventoryBlocks(model, enabled, unit = "review", includeOpenAll = true)

/**
 * Selectable file list shared by whole (range) and step (current commit).
 * [unit] is "review" or "commit" for the heading / empty copy.
 * [includeOpenAll] is whole-only (step already has Diff on the commit row).
 */
private fun fileInventoryBlocks(
    model: PanelModel,
    enabled: Boolean,
    unit: String,
    includeOpenAll: Boolean,
): List<Block> {
    if (model.files.isEmpty()) {
        val empty = if (unit == "commit") {
            "This commit changes no files."
        } else {
            "This review's range does not touch any files."
        }
        return listOf(Block.EmptyMessage(empty))
    }
    val n = model.files.size
    val heading = if (n == 1) "1 file in this $unit" else "$n files in this $unit"
    val out = ArrayList<Block>()
    out.add(Block.Heading(heading))
    if (includeOpenAll) {
        // Diff opens a single DiffRequestChain window (Prev/Next file), not one tab each.
        out.add(
            Block.Row(
                listOf(
                    ctrl(
                        ControlId.OPEN_ALL_CHANGES,
                        "Diff",
                        Emphasis.SECONDARY,
                        enabled,
                        tooltip = "Open every change in this review at once",
                    ),
                ),
            ),
        )
    }
    out.add(
        Block.FileRows(
            model.files.map { f ->
                FileRow(
                    display = f.display,
                    index = f.position,
                    lastOpened = f.display == model.lastOpened,
                )
            },
            filterScope = if (n < UserCopy.FILE_FILTER_MIN_FILES) {
                null
            } else {
                listOf(model.branch, unit, if (unit == "commit") model.position else null).joinToString("\n")
            },
        ),
    )
    return out
}

private fun finishConflictBanner(enabled: Boolean, workspace: String?): Block.Banner =
    Block.Banner(
        paragraphs = listOf(
            if (workspace == null) "This finish stopped at a conflict. Resolve the markers, then continue — or undo it to go back to editing."
            else UserCopy.finishWorkspaceConflict(workspace),
        ),
        row = Block.Row(
            listOf(
                ctrl(ControlId.UNDO_FINISH, "Undo", Emphasis.SECONDARY, enabled),
                ctrl(ControlId.RESUME_FINISH, "Continue", Emphasis.SECONDARY, enabled),
            ),
        ),
    )

private fun finishCheckoutRow(enabled: Boolean): Block.Row =
    Block.Row(listOf(ctrl(ControlId.OPEN_FINISH_RESULT, UserCopy.OPEN_FINISH_RESULT_LABEL, Emphasis.SECONDARY, enabled)))

private fun finishPendingBlocks(model: PanelModel): List<Block> {
    val pending = model.pendingFinish
    var source = "this branch"
    var destination = "review-fixes/..."
    if (pending != null) {
        source = if (pending.branch.startsWith("review/")) {
            pending.branch.removePrefix("review/")
        } else {
            pending.branch
        }
        destination = if (pending.onto) source else "review-fixes/$source"
    }
    val enabled = !model.busy
    return listOf(
        Block.Banner(
            paragraphs = if (model.finishWorkspace != null) listOf(
                UserCopy.finishWorkspaceReady(model.finishWorkspace),
                UserCopy.FINISH_WORKSPACE_OPEN,
            ) else listOf(
                "Your edits are staged and ready to commit to $destination. Commit them before switching branches.",
                "Commit and push them from Source Control. You can still undo this finish.",
            ),
            row = Block.Row(
                listOf(
                    ctrl(ControlId.CLEAN_REVIEW, "Keep edits & remove Undo", Emphasis.PRIMARY, enabled),
                    ctrl(ControlId.UNDO_FINISH, "Undo Finish", Emphasis.SECONDARY, enabled),
                ),
            ),
        ),
    ) + listOfNotNull(model.finishWorkspace?.let { finishCheckoutRow(enabled) })
}

private fun cliBlocks(model: PanelModel, missing: Boolean): List<Block> {
    val title = if (missing) {
        "The git-review CLI ($MIN_CLI_VERSION or newer) was not found."
    } else {
        "The installed git-review CLI is older than $MIN_CLI_VERSION."
    }
    val hint = if (missing) "Install with npm (recommended):" else "Update with npm (recommended):"
    val cmd = if (missing) NPM_INSTALL_CMD else NPM_UPDATE_CMD
    val out = ArrayList<Block>()
    out.add(Block.Paragraph(title))
    // The hint and reload lines are asides around the command, not the
    // message itself.
    out.add(Block.Paragraph(hint, muted = true))
    out.add(
        Block.CodeCommand(
            command = cmd,
            copy = ctrl(
                ControlId.COPY_CLI_INSTALL,
                "Copy",
                Emphasis.SECONDARY,
                accessibleName = "Copy install command",
                tooltip = "Copy to clipboard",
            ),
        ),
    )
    out.add(
        Block.Paragraph(
            "Reload the window after installing, or wait — the panel checks again every few seconds.",
            muted = true,
        ),
    )
    out.add(
        Block.Row(
            listOf(ctrl(ControlId.INSTALL_CLI, "Other install options", Emphasis.LINK)),
        ),
    )
    if (!model.stderr.isNullOrBlank()) {
        out.add(Block.Stderr(model.stderr))
    }
    return out
}

private fun setupBlocks(model: PanelModel): List<Block> {
    val drafts = if (model.drafts.any { !it.spent }) listOf(Block.Heading("Reading orders you started"), draftRows(model)) else emptyList()
    val remote = model.configuredRemote ?: "origin"
    val enabled = !model.busy
    return drafts + listOf(
        Block.Paragraph("Which branch do pull requests land on in this repo?"),
        Block.Row(listOf(ctrl(ControlId.SET_BASE, "Choose the branch", Emphasis.PRIMARY, enabled))),
        Block.Paragraph(
            "Reviews compare the branch you are reading against it. Usually main or develop.",
        ),
        Block.Paragraph("Remote: $remote (optional)."),
        Block.Row(listOf(ctrl(ControlId.SET_REMOTE, "Change remote", Emphasis.SECONDARY, enabled))),
        Block.Paragraph(UserCopy.COMPARE_SETUP_NOTE),
        Block.ToolsSection("Compare", listOf(Block.Row(listOf(ctrl(ControlId.COMPARE_REVIEW, "Compare revisions", Emphasis.SECONDARY, enabled))))),
    )
}

private fun inventoryRows(model: PanelModel): Block.InventoryRows {
    val enabled = !model.busy
    val rows = model.reviews.mapIndexed { index, r ->
        val badges = buildList {
            if (r.current) add("current")
            if (r.orphan) add("broken")
        }
        val canDiscard = r.saved || r.orphan
        val controls = ArrayList<Control>()
        if (canDiscard) {
            if (r.saved) {
                val tip = when {
                    r.resumable -> null
                    r.orphan -> "This review cannot be resumed — its details are gone"
                    else -> "You are already reviewing this branch"
                }
                controls.add(
                    ctrl(
                        ControlId.CONTINUE_REVIEW,
                        "Continue",
                        Emphasis.SECONDARY,
                        enabled = enabled && r.resumable,
                        tooltip = tip,
                        index = index,
                    ),
                )
            }
            val discardLabel = if (r.orphan) "Delete leftover" else "Delete"
            val discardTip = if (r.saved) {
                "Delete this paused review and its edits"
            } else {
                "Delete this leftover branch"
            }
            controls.add(
                ctrl(
                    ControlId.DISCARD_INVENTORY,
                    discardLabel,
                    Emphasis.SECONDARY,
                    enabled = enabled,
                    tooltip = discardTip,
                    index = index,
                ),
            )
        }
        InventoryRow(
            name = r.name,
            badges = badges,
            meta = inventoryMeta(r),
            controls = controls,
            helpTooltip = if (!canDiscard && !r.current) inventoryHelp(r) else null,
        )
    }
    return Block.InventoryRows(rows)
}

/**
 * The draft block: reading orders the reviewer started and has not paused.
 * First block of the empty state, above the usual body -- unlike the setup
 * gate it doesn't replace that body, since a half-written order still leaves
 * something to do in the panel.
 *
 * Returns only the rows whose [PanelDraft.spent] matches [spent]. Each control
 * keeps the index from the FULL list -- what the host uses to resolve which
 * file it means -- so it survives the split.
 */
private fun draftRows(model: PanelModel, spent: Boolean = false): Block.DraftRows {
    val enabled = !model.busy
    val rows = model.drafts.withIndex().filter { it.value.spent == spent }.map { (index, d) ->
        // The click target (Copy vs Validate) stays fixed by progress so it
        // never slides under the cursor. total == 0 means "no entries", not
        // "complete" -- the CLI reports 0/0 both for an emptied draft and for
        // one an agent is mid-writing (the watcher fires before the first
        // "## N." heading lands), so requiring total > 0 avoids disabling the
        // row's only clickable control right when Copy for agent matters most.
        val filled = d.total > 0 && d.annotated >= d.total
        val controls = ArrayList<Control>()
        // A spent row skips the labelled pair -- both already happened
        // (order written, review started); offering them again would be
        // stale. The two icon controls below stay on every row, spent or
        // not, so the collapsed section can still open or discard the file.
        if (!spent) {
            controls.add(
                ctrl(
                    ControlId.COPY_DRAFT_PROMPT,
                    "Copy for agent",
                    if (filled) Emphasis.SECONDARY else Emphasis.PRIMARY,
                    enabled = true,
                    tooltip = "Copy an instruction naming this file",
                    index = index,
                ),
            )
            // Disabled for two independent reasons. Not startable: no
            // instruction block, so build fails on drift regardless of how
            // complete the order looks. Not filled: the skeleton leaves a
            // placeholder per entry plus one for the heads-up, and build
            // refuses on any of them -- requiring total > 0 avoids offering a
            // start that dies on "the heads-up placeholder is still there".
            //
            // Known cost: the count reads off disk, so unsaved edits keep the
            // button gray until Ctrl+S (the host watches the draft's
            // directory and refreshes on save) -- traded for never offering
            // to restart a half-written order.
            controls.add(
                ctrl(
                    ControlId.START_FROM_DRAFT,
                    "Validate and start",
                    if (filled) Emphasis.PRIMARY else Emphasis.SECONDARY,
                    enabled = enabled && d.startable && filled,
                    tooltip = if (!d.startable) {
                        "This file lost its header, so it cannot be checked. Delete it and write a new one."
                    } else if (filled) {
                        "Check the order, then start reading"
                    } else {
                        "Every file still needs a number and a line saying why it matters"
                    },
                    index = index,
                ),
            )
        }
        // Open/Discard sit outside the button pair as icons: used
        // occasionally, and their subject is the file the pair just named.
        // As full buttons all four made the row twice as tall, and an
        // unfilled button among filled ones reads as disabled -- an icon
        // does not carry that risk.
        //
        // With no visible label, the accessible name IS the control's name;
        // a literal "Open" would repeat once per draft.
        controls.add(
            ctrl(
                ControlId.OPEN_DRAFT,
                null,
                Emphasis.ICON,
                enabled = true,
                accessibleName = "Open the reading order",
                tooltip = "Open the reading order for editing",
                index = index,
            ),
        )
        controls.add(
            ctrl(
                ControlId.DISCARD_DRAFT,
                null,
                Emphasis.ICON,
                enabled = enabled,
                accessibleName = "Discard the reading order",
                tooltip = "Delete this reading order",
                index = index,
            ),
        )
        DraftRow(name = d.branch, meta = "${d.annotated}/${d.total}", controls = controls)
    }
    return Block.DraftRows(rows)
}

/**
 * Rows of "Edits you extracted": branch, badge, and the one control that
 * makes sense here (commit/push are Source Control's, where finish already
 * points). The row you're standing on renders without the control -- the CLI
 * skips it with "skipping (currently checked out)" -- but stays visible: it
 * names a branch no other surface does.
 */
private fun fixesRows(model: PanelModel): Block.FixesRows {
    val enabled = !model.busy
    val rows = model.fixes.mapIndexed { index, f ->
        val discard = ctrl(
            ControlId.DISCARD_FIXES,
            null,
            Emphasis.ICON,
            enabled = enabled && !f.current,
            accessibleName = "Discard the extracted edits",
            tooltip = if (f.current) {
                "You are on this branch; switch away first"
            } else {
                "Delete this branch of edits"
            },
            index = index,
        )
        GuideRow(name = f.name, badge = f.badge, controls = listOf(discard))
    }
    return Block.FixesRows(rows)
}

/**
 * The authoring-guide block, inside the Walkthrough section: two rows, always
 * both, whichever file exists or not -- only each control's enabled state
 * changes, never its presence, so the two rows never build different button
 * sets. Discard is the one exception (see [GuideRow]): the shared guide is
 * tracked, so removing it is a `git rm` plus commit, not this button's call.
 * The CLI agrees from its side, refusing `--delete --team`.
 */
private fun guideRows(model: PanelModel): Block.GuideRows {
    val enabled = !model.busy
    val rows = model.guides.mapIndexed { index, g ->
        val controls = ArrayList<Control>()
        controls.add(
            ctrl(
                ControlId.CREATE_GUIDE,
                "Create",
                Emphasis.SECONDARY,
                enabled = enabled && !g.exists,
                tooltip = if (g.exists) {
                    "It already exists; open it and edit it"
                } else {
                    "Create it empty, then write the conventions into it"
                },
                index = index,
            ),
        )
        // With no visible label the accessible name IS the name of the control,
        // and it names the row: "Open" on its own repeats once per guide.
        controls.add(
            ctrl(
                ControlId.OPEN_GUIDE,
                null,
                Emphasis.ICON,
                enabled = g.exists,
                accessibleName = "Open the guide",
                tooltip = if (g.exists) g.path else "There is no guide yet",
                index = index,
            ),
        )
        if (g.kind == GuideKind.OWN) {
            controls.add(
                ctrl(
                    ControlId.DISCARD_GUIDE,
                    null,
                    Emphasis.ICON,
                    enabled = enabled && g.discardable,
                    accessibleName = "Discard the guide",
                    tooltip = "Delete your guide",
                    index = index,
                ),
            )
        }
        GuideRow(name = g.label, badge = g.badge, controls = controls)
    }
    return Block.GuideRows(rows)
}

/**
 * The author's walkthrough row, first of the section, above the guides. Same
 * two-place shape as the guide rows, plus init/build living on the row (their
 * subject is the file it names) instead of loose above it -- saying
 * "Walkthrough" three times over (title, labels, row name) added no fact, so
 * the labels drop the prefix here (kept in the menu/palette, where nothing
 * else gives context).
 *
 * Badge says "may be out of date", not "out of date": the CLI's per-refresh
 * check is cheap and approximate (has the range moved since the file was
 * written); the exact answer is what Build computes.
 *
 * Copy for agent copies a POINTER to the file, never the brief itself -- the
 * brief lives in the walkthrough's own header comment, the one place it stays
 * current. Two copies would drift, and the agent would read the stale one.
 */
private fun walkthroughRow(model: PanelModel, w: PanelWalkthrough): Block.WalkthroughRow {
    val enabled = !model.busy
    val controls = ArrayList<Control>()
    // Same verb creates and updates; the label follows CLI state -- "Init"
    // over existing prose would promise what the verb no longer does.
    controls.add(
        ctrl(
            ControlId.WALKTHROUGH_INIT,
            when (w.actionLabel) {
                "Update" -> "Update"
                "Start over" -> "Start over"
                else -> "Init"
            },
            Emphasis.SECONDARY,
            enabled,
            index = 0,
        ),
    )
    // Both carry the row's index (always 0 -- one walkthrough row) like every
    // control on a row. Still product actions: the action matrix says so, not
    // this field.
    controls.add(
        ctrl(ControlId.WALKTHROUGH_BUILD, "Build", Emphasis.SECONDARY, enabled, index = 0),
    )
    controls.add(
        ctrl(
            ControlId.COPY_WALKTHROUGH_PROMPT,
            "Copy for agent",
            Emphasis.SECONDARY,
            enabled = w.exists,
            tooltip = if (w.exists) {
                "Copy a pointer to the file; the instructions are inside it"
            } else {
                "Create the walkthrough first, then hand it to an agent"
            },
            index = 0,
        ),
    )
    controls.add(
        ctrl(
            ControlId.OPEN_WALKTHROUGH,
            null,
            Emphasis.ICON,
            enabled = w.exists,
            accessibleName = "Open the walkthrough",
            tooltip = if (w.exists) w.path else "There is no walkthrough to open yet",
            index = 0,
        ),
    )
    val progress = if (w.exists && w.total > 0) "  ${w.annotated}/${w.total}" else ""
    return Block.WalkthroughRow(
        GuideRow(name = w.label + progress, badge = w.badge, controls = controls),
    )
}

private fun noReviewReadyBlocks(model: PanelModel): List<Block> {
    val enabled = !model.busy
    val out = ArrayList<Block>()
    // Only FRESH drafts: a spent one survives (clean leaves hand-written
    // prose; forget is the discard verb) but is no longer pending work, so it
    // moves to its own collapsed footer section.
    val freshDrafts = model.drafts.count { !it.spent }
    if (freshDrafts > 0) {
        out.add(Block.Heading("Reading orders you started"))
        out.add(draftRows(model))
    }
    if (model.reviews.isNotEmpty()) {
        out.add(Block.Heading("Reviews in this repository"))
        out.add(inventoryRows(model))
    }
    out.add(
        Block.Paragraph(
            "No active review on this branch.",
            separated = model.reviews.isNotEmpty() || freshDrafts > 0,
        ),
    )
    out.add(
        Block.Row(listOf(ctrl(ControlId.START_REVIEW, "Start a review", Emphasis.PRIMARY, enabled))),
    )
    // Footer tools.
    //
    // Walkthrough section groups the author's file (init/build/Copy for agent
    // on its row) with the two authoring guides -- one noun, one section.
    // Compare stays separate below: it is unrelated to either.
    val walkthroughKids = ArrayList<Block>()
    model.walkthrough?.let { walkthroughKids.add(walkthroughRow(model, it)) }
    if (model.guides.isNotEmpty()) {
        walkthroughKids.add(guideRows(model))
    }
    out.add(Block.ToolsSection(title = "Walkthrough", blocks = walkthroughKids))
    // Spent drafts: collapsed, not hidden -- a file nothing else names is a
    // state this panel never allows elsewhere, and hiding it would remove the
    // only way to discard it without knowing its branch.
    if (model.drafts.any { it.spent }) {
        out.add(
            Block.ToolsSection(
                title = "Reading orders you finished with",
                blocks = listOf(
                    Block.Paragraph("Their review is over; the files are still here"),
                    draftRows(model, spent = true),
                ),
            ),
        )
    }
    // Edits left behind by a finish. Collapsed below the spent drafts -- same
    // leftover status, but this one may hold work still pending on ANOTHER
    // screen (commit/push are Source Control's).
    //
    // "Discard all" runs clean --fixes-only with no branch, which by clean's
    // own design never touches review/* (live sessions of other branches).
    // Still behind a full-detail confirmation: this is hand-written work, not
    // machine litter, and the rows below stay the default path for deciding
    // branch by branch.
    if (model.fixes.isNotEmpty()) {
        out.add(
            Block.ToolsSection(
                title = "Edits you extracted",
                blocks = listOf(
                    Block.Paragraph(
                        "One branch per finish; commit and push them from Source Control, or drop them here",
                    ),
                    Block.Row(listOf(ctrl(ControlId.DISCARD_ALL_FIXES, "Discard all", Emphasis.SECONDARY, enabled))),
                    fixesRows(model),
                ),
            ),
        )
    }
    // Compare: last of the three footer sections, the only one that mounts
    // something OUTSIDE the review at hand (any two revisions, nothing to
    // start or write) -- so it sits below everything that IS about this
    // review.
    out.add(
        Block.ToolsSection(
            title = "Compare",
            blocks = listOf(
                Block.Row(
                    listOf(ctrl(ControlId.COMPARE_REVIEW, "Compare revisions", Emphasis.SECONDARY, enabled)),
                ),
            ),
        ),
    )
    val settingsKids = ArrayList<Block>()
    model.configuredBase?.let { base ->
        settingsKids.add(Block.Paragraph("Base: $base."))
        settingsKids.add(
            Block.Row(listOf(ctrl(ControlId.SET_BASE, "Change the base branch", Emphasis.SECONDARY, enabled))),
        )
    }
    model.configuredRemote?.let { remote ->
        settingsKids.add(Block.Paragraph("Remote: $remote."))
        settingsKids.add(
            Block.Row(listOf(ctrl(ControlId.SET_REMOTE, "Change remote", Emphasis.SECONDARY, enabled))),
        )
    }
    out.add(Block.ToolsSection(title = "Settings", blocks = settingsKids))
    out.add(
        Block.ToolsSection(
            title = UserCopy.SUPPORT_TITLE,
            blocks = listOf(
                Block.Row(
                    listOf(
                        ctrl(
                            ControlId.OPEN_SUPPORT,
                            UserCopy.SUPPORT_STAR,
                            Emphasis.SECONDARY,
                            supportLinkId = SupportLinks.STAR,
                        ),
                    ),
                ),
                Block.Row(
                    listOf(
                        ctrl(
                            ControlId.OPEN_SUPPORT,
                            UserCopy.SUPPORT_BUG,
                            Emphasis.SECONDARY,
                            supportLinkId = SupportLinks.BUG,
                        ),
                    ),
                ),
                Block.Row(
                    listOf(
                        ctrl(
                            ControlId.OPEN_SUPPORT,
                            UserCopy.SUPPORT_SPONSOR,
                            Emphasis.SECONDARY,
                            supportLinkId = SupportLinks.SPONSOR,
                        ),
                    ),
                ),
                Block.Row(
                    listOf(
                        ctrl(
                            ControlId.OPEN_SUPPORT,
                            UserCopy.SUPPORT_CONTACT,
                            Emphasis.SECONDARY,
                            supportLinkId = SupportLinks.CONTACT,
                        ),
                    ),
                ),
            ),
        ),
    )
    return out
}

private fun diagnosticBlocks(model: PanelModel, outOfRange: Boolean): List<Block> {
    val text = if (outOfRange) {
        "The cursor is out of range: the base moved."
    } else {
        "Something went wrong reading the review state."
    }
    val out = ArrayList<Block>()
    out.add(Block.Paragraph(text))
    out.add(
        Block.Row(
            listOf(ctrl(ControlId.OUT_OF_RANGE_HELP, "How to fix it", Emphasis.PRIMARY)),
        ),
    )
    if (!model.stderr.isNullOrBlank()) {
        out.add(Block.Stderr(model.stderr))
    }
    return out
}

private fun skeletonBody(model: PanelModel): List<Block> {
    val out = ArrayList<Block>()
    out.add(identityBar(model, skeleton = true))
    out.addAll(notes(model))
    out.add(Block.EntryHead(position = model.position ?: 0, skeleton = true))
    out.add(Block.EntryTitle("", skeleton = true))
    if (model.mode == ReviewMode.WALK) {
        out.add(Block.Why(WhyState.LOADING))
    }
    // Real controls, all disabled
    out.add(openRow(model, enabled = false))
    if (model.mode == ReviewMode.STEP) {
        out.addAll(fileInventoryBlocks(model, enabled = false, unit = "commit", includeOpenAll = false))
    }
    if (!model.navigationLocked) {
        out.add(navRow(model, enabled = false))
    }
    return out
}

/**
 * Title-bar actions for the tool window, left-to-right.
 * Refresh is always present; the rest follow view/title when-clauses.
 */
fun titleBarActions(model: PanelModel): List<Control> {
    val out = ArrayList<Control>()
    out.add(ctrl(ControlId.REFRESH, "Refresh", Emphasis.SECONDARY, enabled = true))
    val busy = model.busy
    val sit = model.situation
    if (sit == Situation.REVIEW && !model.readonly && !busy) {
        out.add(ctrl(ControlId.FINISH_REVIEW, "Finish", Emphasis.SECONDARY, enabled = true))
    }
    if (sit == Situation.REVIEW && !busy) {
        out.add(ctrl(ControlId.SAVE_REVIEW, "Save", Emphasis.SECONDARY, enabled = true))
    }
    if ((sit == Situation.REVIEW || sit == Situation.FINISH_CONFLICT) && !busy) {
        out.add(ctrl(ControlId.ABORT_REVIEW, "Cancel", Emphasis.SECONDARY, enabled = true))
    }
    if ((sit == Situation.REVIEW || sit == Situation.FINISH_CONFLICT) && !busy) {
        out.add(ctrl(ControlId.PREVIEW_EDITS, "Preview edits", Emphasis.SECONDARY, enabled = true))
    }
    return out
}

/**
 * Pure layout projection. When [loading] is true, returns the skeleton silhouette
 * for review-readable situations (controls disabled).
 */
fun panelLayout(model: PanelModel, loading: Boolean = false): PanelLayout {
    val title = titleBarActions(model)
    if (loading && isReviewReadable(model.situation) && model.mode != ReviewMode.WHOLE) {
        return PanelLayout(
            situation = model.situation,
            blocks = skeletonBody(model),
            titleActions = title.map { it.copy(enabled = false) },
            reviewComments = reviewComments(model.copy(busy = true)),
        )
    }

    val blocks: List<Block>
    var fills = false
    when (model.situation) {
        Situation.CLI_MISSING -> blocks = cliBlocks(model, missing = true)
        Situation.CLI_OUTDATED -> blocks = cliBlocks(model, missing = false)
        Situation.OUT_OF_RANGE -> blocks = diagnosticBlocks(model, outOfRange = true)
        Situation.ERROR -> blocks = diagnosticBlocks(model, outOfRange = false)
        Situation.FINISH_PENDING -> blocks = finishPendingBlocks(model)
        Situation.NO_REVIEW -> {
            if (model.noBaseConfigured) {
                blocks = setupBlocks(model)
            } else {
                blocks = noReviewReadyBlocks(model)
                fills = true
            }
        }
        Situation.REVIEW, Situation.FINISH_CONFLICT -> {
            val enabled = !model.busy
            val out = ArrayList<Block>()
            out.add(identityBar(model))
            if (model.situation == Situation.FINISH_CONFLICT) {
                out.add(finishConflictBanner(enabled, model.finishWorkspace))
                if (model.finishWorkspace != null) out.add(finishCheckoutRow(enabled))
            }
            out.addAll(notes(model))
            when (model.mode) {
                ReviewMode.WHOLE -> out.addAll(wholeBlocks(model, enabled))
                ReviewMode.WALK, ReviewMode.STEP, null -> {
                    out.addAll(
                        entryBlocks(
                            model,
                            enabled = enabled,
                            includeNav = model.situation == Situation.REVIEW,
                        ),
                    )
                }
            }
            blocks = out
        }
    }
    return PanelLayout(
        situation = model.situation,
        blocks = if (model.situation == Situation.NO_REVIEW) {
            val content = commentsBlocks(model, heading = false)
            val section = if (content.isEmpty()) emptyList() else listOf(Block.ToolsSection(CommentsCopy.title, content))
            if (model.noBaseConfigured) blocks + section else blocks.flatMap { b ->
                if (b is Block.ToolsSection && b.title == "Walkthrough") listOf(b) + section else listOf(b)
            }
        } else if (isReviewReadable(model.situation)) blocks else blocks + commentsBlocks(model),
        titleActions = title,
        fillsHeight = fills,
        reviewComments = if (isReviewReadable(model.situation)) reviewComments(model) else null,
    )
}

private fun canCaptureComment(model: PanelModel): Boolean =
    isReviewReadable(model.situation) && model.comments?.loading == false && model.comments.guard != null

private fun reviewComments(model: PanelModel): ReviewComments? {
    val details = commentsBlocks(model, heading = false)
    val capture = if (canCaptureComment(model)) {
        Block.Row(listOf(ctrl(ControlId.ADD_COMMENT, CommentsCopy.add, Emphasis.SECONDARY, !model.busy)))
    } else null
    return if (details.isEmpty() && capture == null) null else ReviewComments(details, capture)
}

private fun commentsBlocks(model: PanelModel, heading: Boolean = true): List<Block> {
    val report = model.comments ?: return emptyList()
    if (report.loading) return (if (heading) listOf(Block.Heading(CommentsCopy.title)) else emptyList()) + Block.Paragraph(CommentsCopy.reading)
    val capture = canCaptureComment(model)
    fun visibleDocument(doc: CommentDocument) = doc.presence == "present" || doc.kind == "shared" && report.records("comments-delivery").any { it[0] == doc.context && it[1] == "pending" }
    val visible = report.documents.any(::visibleDocument)
    val out = mutableListOf<Block>()
    fun control(id: ControlId, label: String, tooltip: String? = null, index: Int? = null, enabled: Boolean = true) =
        if (id in setOf(ControlId.OPEN_COMMENTS, ControlId.COPY_COMMENT_PATH, ControlId.RENUMBER_COMMENTS, ControlId.OPEN_COMMENT_DIFF, ControlId.DELETE_COMMENTS))
            Control(id, null, label, Emphasis.ICON, !model.busy && enabled, tooltip, index)
        else Control(id, label, label, Emphasis.SECONDARY, !model.busy && enabled, tooltip, index)
    if (visible && heading) out += Block.Heading(CommentsCopy.title)
    fun emptyRow(kind: String, label: String, text: String) {
        if (model.situation == Situation.NO_REVIEW && report.records("comments-diagnostic").isEmpty() && report.documents.none { it.kind == kind && visibleDocument(it) }) {
            out += Block.GuideRows(listOf(GuideRow(label, text, emptyList())))
        }
    }
    emptyRow("local", CommentsCopy.local, CommentsCopy.emptyLocal)
    if (visible) report.documents.forEachIndexed { index, doc ->
        if (!visibleDocument(doc)) return@forEachIndexed
        val context = report.records("comments-context").firstOrNull { it[0] == doc.context }
        val label = (if (context?.get(2) != "active") context?.get(4)?.plus(" · ").orEmpty() else "") + (if (doc.kind == "local") CommentsCopy.local else CommentsCopy.shared)
        val controls = mutableListOf<Control>()
        if (doc.presence == "present") {
            val editable = context?.get(2) in setOf("active", "result") || context?.get(2) == "repository" && doc.kind == "local"
            controls += control(ControlId.OPEN_COMMENTS, CommentsCopy.open, CommentsCopy.tooltipOpen, index)
            if (doc.kind == "local") controls += control(ControlId.COPY_COMMENT_PATH, CommentsCopy.copyPath, CommentsCopy.tooltipCopyPath, index)
            if (editable) controls += control(ControlId.RENUMBER_COMMENTS, CommentsCopy.renumber, CommentsCopy.tooltipRenumber, index, doc.revision != "unreadable")
            controls += control(ControlId.OPEN_COMMENT_DIFF, CommentsCopy.diff, CommentsCopy.tooltipDiff, index, doc.revision != "unreadable")
            if (editable) controls += control(ControlId.DELETE_COMMENTS, CommentsCopy.delete, CommentsCopy.tooltipDelete, index, doc.revision != "unreadable")
        } else if (capture && context?.get(2) == "active") controls += control(ControlId.INIT_COMMENTS, CommentsCopy.create, CommentsCopy.tooltipCreate, index)
        if (doc.kind == "shared" && context?.get(1) == "review" && context[2] == "result" && report.records("comments-delivery").any { it[0] == doc.context && it[1] == "pending" }) controls += control(ControlId.PREPARE_SHARED_COMMENTS, CommentsCopy.prepare, CommentsCopy.tooltipPrepare, index)
        out += Block.GuideRows(listOf(GuideRow(label, doc.count?.toString() ?: "", controls)))
    }
    emptyRow("shared", CommentsCopy.shared, CommentsCopy.emptyShared)
    report.records("comments-diagnostic").forEach { out += Block.Stderr(it[2]) }
    return out
}

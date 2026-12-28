namespace GitReview.Domain;

public sealed record UnopenedDraft(string? File);

/// <summary>
/// User-facing copy shared with the VS Code extension and JetBrains plugin.
/// Keep strings byte-for-byte aligned.
/// </summary>
public static class UserCopy
{
    // The coverage of a walkthrough that does not lead the review: the detail of
    // its offer, and of building an order next to it, where "nobody wrote one"
    // is no longer true.
    public static string WalkCoverageDetail(int covered, int total) => $"covers {covered} of {total} files";

    public static string DraftNextToThinWalk(int covered, int total) =>
        $"the one this PR carries covers only {covered} of {total} files";

    public const string FileFilterPlaceholder = "Filter files";
    public const string FileFilterCount = "{shown} of {total} files";
    public const string FileFilterNoMatch = "No files match.";
    /// <summary>With a single file there is nothing to look for.</summary>
    public const int FileFilterMinFiles = 2;
    public const string OpenFinishResultLabel = "Open result";
    public const string FullPrCheckoutDetail = "Edit and test the full PR in your checkout.";
    public const string FinishDestinationsPrompt = "Choose a destination for your review changes";
    private const string FinishWorkspaceLabel = "A new checkout";
    private const string FinishWorkspaceDetail = "Stages your edits in a new folder. This one stays on the review.";
    private const string FinishSeparateLabel = "A separate branch";
    private const string FinishSeparateDetail = "Stages your edits on a new local branch. The PR branch stays as it is.";
    private const string FinishOntoLabel = "Onto the PR branch itself";
    private const string FinishOntoDetail = "Stages your edits on your local PR branch, to push them to the PR.";
    private const string FinishMissingDetail = "Creates the PR branch locally. Only useful if you can push to the PR.";
    private const string FinishBehindDetail = "Updates your local PR branch to the reviewed commit and stages your edits.";
    public const string FinishLocationWorkspace = FinishWorkspaceLabel + " — " + FinishWorkspaceDetail;
    public static string FinishWorkspaceReady(string path) => $"The finish output is in {path}.";
    public const string FinishWorkspaceOpen = "This folder still shows the whole PR as uncommitted changes. Switching branches here would take them along.";
    public static string FinishWorkspaceConflict(string path) => $"Resolve and stage the conflicts in {path}.";
    public const string FinishDestinationsFailed = "Could not read the available finish destinations.";
    public const string AcceptFinishWorkspace = "Your edits stay in the finish checkout. You will lose the option to undo this finish.";
    public const string FinishLocationCreate = FinishOntoLabel + " — " + FinishMissingDetail;
    public const string FinishLocationUpdate = FinishOntoLabel + " — " + FinishBehindDetail;
    public const string FetchingReviewRevisions = "Fetching review revisions…";
    public const string ProductTitle = "git review";
    public const string SupportTitle = "Support";
    public const string SupportStar = "Star on GitHub";
    public const string SupportBug = "Report a bug";
    public const string SupportSponsor = "Sponsor";
    public const string SupportContact = "Contact";
    public const string DiscardBusy = MutationLock.DiscardReason;

    /// <summary>
    /// Lo que se dice cuando StaleGuard rechaza una mutación porque el repositorio
    /// cambió entre la confirmación y la invocación. Uno solo para los ocho comandos.
    /// <para>
    /// El verbo ("finished", "saved", "undone"...) no es información: es el botón
    /// que el revisor acaba de apretar y todavía tiene bajo el cursor. Lo único que
    /// no puede deducir es POR QUÉ no pasó nada, y eso es idéntico en los ocho casos.
    /// </para>
    /// <para>
    /// No lleva "try again": el panel ya se refrescó solo, así que el estado que se
    /// ve al leer el mensaje es el nuevo.
    /// </para>
    /// </summary>
    public const string Stale = "The repository changed while you were deciding, so nothing happened.";

    public const string NoBranchesForBase = "No branches to pick a base from were found.";
    public const string NoBranchesForReview = "No branches to pick a review from were found.";
    public const string NoRemotes = "No remotes to pick from were found.";
    public const string NoSavedReviews = "No saved reviews.";
    // Los pickers de housekeeping están cerrados sobre lo que la CLI reportó, así que
    // con la lista vacía no hay nada que elegir. El de --delta nombra la salida que sí
    // alcanza a los marcadores huérfanos — el caso por el que ahí había texto libre.
    public const string NoReviewsToClean = "No reviews to clean were found.";
    public const string NoReviewsToDiscard = "No reviews to discard were found.";
    public const string NoDeltaSources =
        "No reviews were found to name a delta marker. "
        + "Use \"Forget stale delta markers\" for markers whose branch is gone.";
    public const string NotResumable = "That review is not resumable.";
    public const string NoActivePreview = "No active review to preview.";
    public const string NoSoleRoot = "Need a single git repository root.";
    public const string CouldNotReadConfig = "Could not read the review configuration.";
    public const string CouldNotParseConfig = "Could not parse the review configuration.";
    public const string CouldNotReadOffers = "Could not read reading options for this branch.";
    public const string ConfigureBaseFirst =
        "Configure a base branch first (git review → Set the Base Branch).";
    public const string ReadonlyFinish =
        "This is a read-only compare review; there is nothing to finish. Use Cancel when done.";
    public const string OutOfRangeFallback =
        "Run 'git review status' in a terminal for the diagnosis and recovery command.";

    // --- Panel draft block -------------------------------------------------------

    public const string DiscardDraftButton = "Discard";

    public static string DiscardDraftTitle(string branch) =>
        $"Discard the reading order you wrote for {branch}?";

    public static string DiscardDraftDetail(string branch, string path) =>
        $"This deletes {path}. It cannot be undone.";

    public static string DiscardDraftProgress(string branch) =>
        $"Discarding the reading order for {branch}…";

    // --- Panel authoring-guide block --------------------------------------------

    public const string DiscardGuideButton = "Discard";

    public const string DiscardGuideTitle = "Discard the authoring guide you wrote?";

    public static string DiscardGuideDetail(string path) =>
        $"This deletes {path}. It cannot be undone.";

    public const string DiscardGuideProgress = "Discarding your authoring guide…";

    public const string CreateGuideProgress = "Creating the authoring guide…";


    /// <summary>
    /// What "Copy for agent" puts on the clipboard for one draft row.
    ///
    /// A pointer, not a prompt: the brief lives inside the file, in the
    /// instruction block at the top, and repeating it here would give an agent
    /// two sources for the same rules. <paramref name="path"/> is the absolute
    /// path the CLI reported for that row — never one this client built.
    /// </summary>
    public static string DraftAgentPrompt(string path) =>
        $"Fill in the reading order at {path}. The instructions are inside the file, "
        + "in the comment at the top. Do not change the file list or the numbering rules.";

    /// <summary>
    /// What "Copy for agent" puts on the clipboard for the author's own
    /// walkthrough.
    ///
    /// A pointer, like the draft one, and for the same reason. Two sentences
    /// differ, and both are about the situation rather than the format: the file
    /// usually already holds finished prose (a walkthrough is written when the PR
    /// is done, and then the PR keeps moving), so the one damaging thing an agent
    /// can do here is rewrite it whole. Saying "fill in the reading order" over a
    /// full file is an instruction to start over, and it would undo exactly what
    /// updating in place exists to preserve.
    /// </summary>
    public static string WalkthroughAgentPrompt(string path) =>
        $"Update the reading order at {path}. The instructions are inside the file, "
        + "in the comment at the top. Entries that already have a number and a why are "
        + "finished: leave them as they are, and fill in only the ones marked \"## ?.\".";

    public const string SetBaseTitle = "Set the base branch";
    public const string SetBasePrompt =
        "Where PRs land (main, develop, …) — full reviews compare against it";
    public const string SetRemoteTitle = "Set the remote";
    public const string SetRemotePrompt = "Remote a full review fetches from";

    public const string StartBranchTitle = "Start a review — branch";
    public const string StartBranchPlaceholder = "Branch to review";
    public const string StartOriginTitle = "Start a review — origin";
    public const string StartOriginPlaceholder = "Remote, local, or offline";
    public const string StartRangeTitle = "Start a review — range";
    public const string StartRangePlaceholder = "Full range, or only what is new since the last review";
    /// <summary>
    /// El ÚLTIMO paso del asistente, y por eso lleva la rama: elegir una forma de
    /// lectura acá ya arranca la review, así que no hay una confirmación después.
    /// </summary>
    public static string StartLayoutTitle(string branch) =>
        $"Start reviewing {branch} — how do you want to read it?";

    /// <summary>
    /// The only thing a draft update says that no row answers: what was kept,
    /// what came in and what fell out. The row shows the NEW annotated/total
    /// pair, never what moved to get there.
    ///
    /// Written here rather than forwarding the CLI's stdout, which says the same
    /// with an absolute path and the next command — and that command is the
    /// "Validate and start" button on that very row. The three numbers arrive in
    /// the `merged` record of <c>walkthrough draft --porcelain</c>.
    ///
    /// Zeroes are not spelled out. An update that adds and drops nothing is a
    /// real outcome — the range moved without changing which files it touches —
    /// and earns its sentence, but making somebody read "0 added, 0 dropped" to
    /// find out neither happened is the noise this sentence exists to avoid.
    /// </summary>
    public static string DraftUpdated(int kept, int added, int dropped)
    {
        if (added == 0 && dropped == 0)
        {
            return $"Reading order updated: nothing moved, {kept} kept.";
        }
        var text = $"Reading order updated: {kept} kept";
        if (added > 0) text += $", {added} added";
        if (dropped > 0) text += $", {dropped} no longer in the PR";
        return text + ".";
    }

    public const string StartLayoutPlaceholder =
        "Walkthrough, commit by commit, keys only, or whole diff";

    public const string DraftFailed = "Could not draft a reading order.";
    public const string DraftBuildFailed = "Could not check your reading order.";
    public const string DraftWaitTitle = "Draft your reading order";
    public const string DraftContinueButton = "Continue";
    public const string DraftKeysPlaceholder =
        "Your draft marks key entries: read all of them, or only those";

    public static string DraftProgress(string branch, bool build) =>
        build ? $"Validating your draft for {branch}…" : $"Drafting a walkthrough for {branch}…";

    public static string DraftWaitMessage(string branch) =>
        $"Fill in the reading order for {branch}, then continue.";

    public static string DraftInvalidMessage(string error) =>
        $"The draft is not valid yet: {error}";

    public static string DraftWaitMessage(string branch, string? error, UnopenedDraft? unopened)
    {
        var head = error is not null ? DraftInvalidMessage(error) : DraftWaitMessage(branch);
        if (unopened is null) return head;
        return unopened.File is not null
            ? $"{head} It could not be opened here — the draft is at {unopened.File}."
            : $"{head} It could not be opened here — look for review-walkthrough/{branch}.md " +
              "inside this repository's git directory.";
    }

    public static readonly IReadOnlyList<(bool KeysOnly, string Label)> DraftKeysLabels = new[]
    {
        (false, "Walkthrough — the whole reading order you wrote"),
        (true, "Walkthrough — keys only — the entries you marked key, then any file not covered"),
    };

    public static readonly IReadOnlyList<(ReviewSource Source, string Label)> SourceLabels = new[]
    {
        (ReviewSource.Remote, "Remote — Fetch the PR branch and base for this review."),
        (ReviewSource.Local,
            "Local — Review the local branch and fetch the remote base."),
        (ReviewSource.Offline,
            "Offline — review the local branch with no network; base is resolved locally"),
    };

    public static readonly IReadOnlyList<(ReviewRange Range, string Label)> RangeLabels = new[]
    {
        (ReviewRange.Full, "Full range — everything since the base branch"),
        (ReviewRange.Delta,
            "Only what is new — commits since your last review of this branch"),
    };

    public static string StartingProgress(string branch) => $"Starting the review of {branch}…";

    public const string StartFailed = "Could not start the review.";

    public static string ContinueTitle(string source) => $"Continue the saved review of {source}?";
    public static string ContinueDetail(string source) =>
        $"This switches to review/{source} and restores your edits in the working tree.";
    public const string ContinueButton = "Continue";
    public static string ContinuingProgress(string source) => $"Continuing the review of {source}…";
    public const string ContinueFailed = "Could not resume the review.";

    public static string AbortTitle(string source) => $"Cancel the review of {source}?";
    public const string AbortDetail =
        "This returns to the branch you started the review from; your uncommitted edits will be discarded.";
    public const string AbortButton = "Cancel Review";
    public static string AbortingProgress(string source) => $"Cancelling the review of {source}…";
    public const string AbortFailed = "Could not cancel the review.";

    public static string SaveTitle(string source) => $"Save the review of {source} for later?";
    public const string SaveDetail =
        "This pauses the review and returns to the branch you started from; your edits are kept and you can resume later.";
    public const string SaveButton = "Save for Later";
    public static string SavingProgress(string source) => $"Saving the review of {source} for later…";
    public const string SaveFailed = "Could not pause the review.";

    public static string FinishLocationTitle(string source) =>
        $"Finish the review of {source} — where do your edits go?";
    public const string FinishLocationPlaceholder =
        "A separate branch, or onto the PR branch itself";
    public const string FinishLocationSeparate =
        FinishSeparateLabel + " — " + FinishSeparateDetail;
    public const string FinishLocationOnto =
        FinishOntoLabel + " — " + FinishOntoDetail;

    public static string FinishingProgress(string source) => $"Finishing the review of {source}…";
    public const string FinishFailed = "Could not finish the review.";

    /// <summary>
    /// El acuse de un finish en verde, o <c>null</c> cuando el panel ya lo dio.
    /// <para>
    /// Pending es el caso normal y devuelve null: el panel entra en finish-pending
    /// y su banner dice lo mismo con más contexto —el destino, que hay que
    /// commitear desde Source Control, y los dos botones—. El toast sería esa
    /// misma frase otra vez, un segundo antes.
    /// </para>
    /// <para>
    /// NoEdits es el residual: sin registro pending no hay banner, así que sin
    /// esta línea un finish exitoso no dejaría ninguna señal.
    /// </para>
    /// </summary>
    public static string? FinishSuccess(string destination, FinishOutcome outcome) => outcome switch
    {
        FinishOutcome.Pending => null,
        _ => $"{destination} is ready.",
    };

    public static string FinishDestination(bool ontoSource, string source) =>
        ontoSource ? source : $"review-fixes/{source}";

    public const string UndoTitle = "Undo this finish?";
    public const string UndoDetailPending =
        "This returns you to the review branch with your edits restored.";
    public const string UndoDetailConflict =
        "This discards any in-progress resolution and returns you to editing the review.";
    public const string UndoButton = "Undo Finish";
    public const string UndoingProgress = "Undoing the finish…";
    public const string UndoAbortFailed = "Could not undo the finish.";
    public const string UndoForceDetail =
        "This permanently discards the work made since the finish. It cannot be undone.";
    public const string UndoForceButton = "Discard Work and Undo";
    public const string ForceUndoingProgress = "Force-undoing the finish…";
    public const string ForceUndoFailed = "Could not undo the finish, even discarding the newer work.";

    public const string ResumeProgress = "Resuming the finish…";
    public const string ResumeFailed = "Could not continue the finish.";

    public const string CompareLayoutTitle = "How to read the comparison";
    public const string CompareLayoutPlaceholder =
        "Walkthrough, keys only, commit by commit, or whole diff";
    public const string CompareConfirmDetail =
        "Opens a separate review for reading. Your working tree must be clean.";
    public const string CompareButton = "Compare";
    public const string CompareFailed = "Could not compare those two revisions.";

    public static string CompareConfirmTitle(string lower, string upper, ReviewLayout layout) =>
        $"{ComparisonSummary(lower, upper)} {LayoutOffers.LayoutSummary(layout)}?";

    public static string ComparingProgress(string lower, string upper) =>
        $"Comparing {RevisionLabel(lower)} → {RevisionLabel(upper)}…";

    /// <summary>
    /// The choice between reconciling a walkthrough and starting it over, asked
    /// BEFORE the verb runs: init now updates instead of refusing, so there's no CLI
    /// failure left to hang the offer off of (and no other way to reach --force).
    /// </summary>
    public const string WalkthroughExistsTitle = "This branch already has a walkthrough.";
    public const string WalkthroughExistsDetail =
        "Update keeps everything you already wrote for files that are still in the PR, and adds the ones that are new.\n\n"
        + "Start over replaces it with a blank list. The file is committed to the PR, so git checkout -- .review/walkthrough.md brings the old one back.";
    /// <summary>
    /// On the REVIEWER's side there is no equivalent pair, and the asymmetry is
    /// deliberate: the CLI now offers draft-update only when there IS something to
    /// reconcile (it holds both tips; the draft record's own state only says whether
    /// the order was read, not whether it still covers the range), so there's no
    /// question left to ask.
    ///
    /// Starting over isn't offered here either: the author's file is tracked and
    /// `git checkout --` brings it back, but the reviewer's lives outside git with
    /// no way back — that belongs in Discard, which confirms, not in a step people
    /// walk straight past.
    /// </summary>
    public const string WalkthroughUpdateButton = "Update";
    public const string WalkthroughStartOverButton = "Start over";

    public const string WalkthroughInitProgress = "Initializing walkthrough…";
    public const string WalkthroughOverwriteProgress = "Overwriting walkthrough…";
    public const string WalkthroughInitFailed = "Could not create the walkthrough.";
    public const string WalkthroughForceFailed = "Could not replace the walkthrough.";

    public const string WalkthroughBuildTitle = "Check and renumber the walkthrough?";
    public const string WalkthroughBuildDetail =
        "This puts the files in the order you wrote and numbers them 1 to N. If something is missing, nothing changes and you will see what to fix.";
    public const string WalkthroughBuildButton = "Build";
    public const string WalkthroughBuildProgress = "Building walkthrough…";
    public const string WalkthroughBuildFailed = "Could not build the walkthrough.";

    public const string PreviewFailed = "Could not preview your edits.";
    public const string PreviewEmpty = "(no edits to preview)";

    public const string CleanPickTitle = "Clean review leftovers";
    public const string CleanOneLabel = "Clean leftovers for one branch…";
    public const string CleanAllLabel = "Clean all leftover review branches";
    public const string CleanBranchTitle = "Branch to clean";
    public const string ForgetPickTitle = "Forget review state";
    public const string ForgetSavedOneLabel = "Discard one saved review…";
    public const string ForgetSavedAllLabel = "Discard every saved review";
    public const string ForgetDeltaOneLabel = "Forget delta marker for one branch…";
    public const string ForgetDeltaAllLabel = "Forget every delta marker";
    public const string ForgetDeltaStaleLabel = "Forget stale delta markers";
    public const string ForgetSavedSourceTitle = "Saved review to discard";
    public const string ForgetDeltaSourceTitle = "Branch for delta marker";

    public const string InstallDocsUrl =
        "https://github.com/EzeVillo/git-review-workflow#readme";

    public static string NavigateFailed(string direction) =>
        direction == "next"
            ? "Could not move to the next entry."
            : "Could not move to the previous entry.";

    public const string OpenRangeFailed = "Could not read the files of this review's range.";
    public static string OpenNoChangesLeft(string display) =>
        $"{display} has no changes left in this review.";
    public static string OpenCommitFailed(string sha) => $"Could not read the files of commit {sha}.";
    public static string OpenCommitEmpty(string sha) => $"Commit {sha} changes no files.";

    public static string FailureFallback(string action, ActionParams? params_ = null)
    {
        params_ ??= ActionParams.Empty.Instance;
        return action switch
        {
            "abortReview" => AbortFailed,
            "saveReview" => SaveFailed,
            "continueReview" => ContinueFailed,
            "finishReview" => FinishFailed,
            "undoFinish" => params_ is ActionParams.UndoFinish { Force: true }
                ? ForceUndoFailed
                : UndoAbortFailed,
            "resumeFinish" => ResumeFailed,
            "compareReview" => CompareFailed,
            "walkthroughInit" => params_ is ActionParams.WalkthroughInit { Force: true }
                ? WalkthroughForceFailed
                : WalkthroughInitFailed,
            "walkthroughBuild" => WalkthroughBuildFailed,
            "previewEdits" or "previewEditsStat" => PreviewFailed,
            "setBase" or "setRemote" => "Could not save the setting.",
            "next" => NavigateFailed("next"),
            "prev" => NavigateFailed("prev"),
            "startReview" => StartFailed,
            "cleanReview" or "forgetReview" =>
                params_ is ActionParams.Housekeeping hk
                && HousekeepingLogic.VerbForHousekeeping(hk.Action) == "forget"
                    ? "Could not forget that."
                    : "Could not clean up.",
            _ => "Something went wrong.",
        };
    }

    public const string ComparisonBase = "Base: {revision} ({oid})";
    public const string ComparisonTarget = "Inspect: {revision} ({oid})";
    public static IReadOnlyList<string> ComparisonLines(ComparisonRecord c)
    {
        string Line(string template, string label, string oid)
        {
            return template.Replace("{oid}", oid.Substring(0, Math.Min(7, oid.Length))).Replace("{revision}", RevisionLabel(label));
        }
        return new[] { Line(ComparisonBase, c.BaseLabel, c.BaseOid), Line(ComparisonTarget, c.TargetLabel, c.TargetOid) };
    }

    public const string CompareDraftDetail = "Write your own reading order for this comparison.";
    public const string CompareDraftUpdateDetail = "The comparison changed; keeps the whys whose files are still in range.";
    public const string CompareWalkLabel = "Walkthrough";
    public const string CompareKeysLabel = "Walkthrough — keys only";
    public const string CompareStepLabel = "Commit by commit";
    public const string CompareWholeLabel = "Whole diff";
    public const string CompareTargetTitle = "What do you want to review?";
    public const string CompareBaseTitle = "Compare against what?";
    public const string CompareBasePrompt = "Reviewing {target}.";
    public const string CompareRevisionPrompt = "Branch, tag or commit";
    public const string CompareSourceTitle = "Which version of {branch}?";
    public const string CompareSourceLocal = "Local branch";
    public const string CompareSourceRemote = "Fetch from {remote}";
    public const string CompareSourceCached = "{remote} from last fetch";
    public const string CompareSourceFetched = "{revision} (fetched)";
    public const string CompareTagLabel = "{tag} (tag)";
    public const string ComparePrepareProgress = "Fetching comparison revisions…";
    public const string CompareUseAsTyped = "Use as typed";
    public const string CompareSummary = "Review {target} against {base}";
    public const string CompareWalkDetail = "Your draft or the author's order; whole diff if neither applies.";
    public const string CompareKeysDetail = "Entries marked key, then any file not covered; requires a draft or walkthrough with keys.";
    public const string CompareStepDetail = "Commits unique to the destination; skips merges and side branches.";
    public const string CompareWholeDetail = "Changes from the base's content to the revision to inspect.";
    public const string CompareReadonlyNote = "Read-only comparison. Local comments are kept when you close it.";
    public const string CompareSetupNote = "Compare any two revisions without configuring a base.";

    public static string RevisionLabel(string value)
    {
        if (value.StartsWith("fetch:", StringComparison.Ordinal))
        {
            var separator = value.IndexOf(':', 6);
            if (separator >= 0) return CompareSourceFetched.Replace("{revision}", value.Substring(6, separator - 6) + "/" + value.Substring(separator + 1));
        }
        var prefix = new[] { "refs/heads/", "refs/remotes/", "refs/tags/" }.FirstOrDefault(p => value.StartsWith(p, StringComparison.Ordinal));
        return prefix is null ? value : value.Substring(prefix.Length);
    }
    public static string ComparisonSummary(string bas, string target) => System.Text.RegularExpressions.Regex.Replace(CompareSummary, @"\{(base|target)\}", match => RevisionLabel(match.Groups[1].Value == "base" ? bas : target));
    public static string CompareBasePromptText(string target) => CompareBasePrompt.Replace("{target}", RevisionLabel(target));
}

public static class CommentsCopy
{
    public const string reading = "Reading comments…";
    public const string details = "Details";
    public const string close = "Close";
    public const string originalUnversioned = "The captured lines included unsaved changes; this view shows the recorded Git version.";
    public const string body = "Comment";
    public const string openDiff = "Open diff";
    public const string originalChanges = "Original changes";
    public const string locationUnavailable = "Location unavailable";
    public const string rangeUnavailable = "The recorded lines are not available in this version.";
    public const string noBody = "This comment has no text.";
    public const string images = "Images";
    public const string attach = "Attach image";
    public const string removeImage = "Remove image";
    public const string imageFormats = "PNG, JPEG, GIF or WebP, up to 5 MiB each.";
    public const string imageUnsupported = "This file is not a PNG, JPEG, GIF or WebP image.";
    public const string imageTooLarge = "This image is larger than 5 MiB.";
    public const string imageMissing = "Image unavailable";

    public const string scope = "Scope";
    public const string selection = "Selected code";
    public const string file = "File";
    public const string saving = "Saving…";
    public const string delete = "Delete";
    public const string deleteEntryTitle = "Delete this comment?";
    public const string deleteEntryDetail = "This permanently deletes the selected comment. An already delivered copy is kept.";
    public const string deleteTitle = "Delete comments?";
    public const string deleteDetail = "This deletes the chosen comment document from this review. It does not remove an already delivered copy.";
    public const string tooltipDelete = "Delete this comment document";
    public const string baseSide = "Previous version";
    public const string headSide = "New version";
    public const string selectionHint = "Select code to comment on that exact fragment.";
    public const string unreadable = "The comment document cannot be read.";
    public const string title = "Comments";
    public const string local = "Local";
    public const string shared = "Shared";
    public const string emptyLocal = "No local comments.";
    public const string emptyShared = "No shared comments.";
    public const string add = "Add comment";
    public const string create = "Create";
    public const string open = "Open";
    public const string copyPath = "Copy path";
    public const string pathCopied = "Path copied";
    public const string renumber = "Renumber";
    public const string diff = "View changes";
    public const string prepare = "Prepare";
    public const string destination = "Choose a destination";
    public const string submit = "Save";
    public const string cancel = "Cancel";
    public const string general = "General comment";
    public const string chooseContext = "Continue a previous review?";
    public const string newContext = "Start a new review";
    public const string contextHint = "Shared comments come from this branch in either case.";
    public const string localContextHint = "Choose whether to restore previous Local notes.";
    public const string newContextDetail = "Keep previous Local notes separate.";
    public const string continueContext = "Continue";
    public const string continueContextDetail = "Restore previous Local notes.";
    public const string localDestination = "Local (only for you)";
    public const string sharedDestination = "Shared (to share with the PR)";
    public const string entries = "Choose a comment";
    public const string empty = "No comments are available.";
    public const string failed = "Could not update the comments.";
    public const string saveFailed = "Could not save the comment document. Your comment is still open.";
    public const string historyFailed = "Could not open the historical changes.";
    public const string unversioned = "The buffer has unsaved changes; its contents cannot be reproduced from Git.";
    public const string opaque = "This viewer does not identify its original side. You can add a general comment.";
    public const string tooltipOpen = "Open this comment document";
    public const string tooltipCreate = "Create this comment document";
    public const string tooltipCopyPath = "Copy this document's path";
    public const string tooltipRenumber = "Number this document's entries in their current order";
    public const string tooltipDiff = "Choose an entry and open its original changes";
    public const string tooltipPrepare = "Prepare this shared document for delivery";
    public const string compareDelivery = "Compare documents";
    public const string retryDelivery = "Prepare";
    public const string deliveryTitle = "Shared delivery";
}

using GitReview.Domain;

namespace GitReview.Host;

/// <summary>
/// Refresh pipeline: version probe → status --porcelain → list/config when needed.
/// Sole source of ReviewState for the panel.
/// </summary>
public sealed class ReviewStateManager
{
    public Action? PrimaryReadStarting { get; set; }
    private readonly CliInvoker _cli;
    private readonly Func<IReadOnlyList<string>> _repoRoots;
    private readonly Func<string?> _gitReviewPath;
    private ReviewState _state = new(Situation.CliMissing);
    private readonly object _gate = new();
    private int _refreshGen;
    private int _publishedGen = -1;
    private string? _publishedCwd;

    public event Action<ReviewState>? StateChanged;

    public ReviewState Current
    {
        get { lock (_gate) return _state; }
    }

    /// <summary>
    /// False until a refresh has resolved a state. The seed above is a placeholder,
    /// not an answer, and drawing it tells the reviewer the CLI is missing before
    /// anyone has looked -- so the panel waits instead. Same rule as the JetBrains
    /// service's hasResolvedState and the extension's empty webview.
    /// </summary>
    public bool HasResolved { get; private set; }

    public ReviewStateManager(
        CliInvoker cli,
        Func<IReadOnlyList<string>> repoRoots,
        Func<string?>? gitReviewPath = null)
    {
        _cli = cli;
        _repoRoots = repoRoots;
        _gitReviewPath = gitReviewPath ?? (() => null);
    }

    public Task<ReviewState> RefreshAsync(CancellationToken ct = default) => ReadAsync(ct, true, true);

    public Task<ReviewState> RefreshPrimaryAsync(CancellationToken ct = default, string? navigationOutput = null)
    {
        PrimaryReadStarting?.Invoke();
        // An isolated resume reports state for the new checkout.
        if (navigationOutput is not null && Porcelain.ReviewCheckoutPath(navigationOutput) is not null)
            navigationOutput = null;
        var saved = navigationOutput is null ? null : SaveReply.Parse(navigationOutput);
        return ReadAsync(ct, false, true, true, saved is not null ? new InvokeResult("", "", 2) :
            navigationOutput is not null && (NavigationReply.IsValid(navigationOutput) || ContinueReply.IsValid(navigationOutput)) ? new InvokeResult(navigationOutput, "", 0) : null, saved);
    }

    public void InvalidatePendingReads() => Interlocked.Increment(ref _refreshGen);

    public CommentsReport? CommentsForComposer(string cwd)
    {
        lock (_gate)
        {
            var report = _state.Comments;
            if (_publishedGen != Volatile.Read(ref _refreshGen) ||
                !string.Equals(_publishedCwd, cwd, StringComparison.OrdinalIgnoreCase) ||
                _state.Guard is null || report is null || report.Guard is null || report.Loading ||
                report.Records("comments-identity").FirstOrDefault()?.FirstOrDefault() is not ("fresh" or "resolved") ||
                report.Records("comments-diagnostic").Any(diagnostic => diagnostic[1] == "read")) return null;
            return report;
        }
    }

    public (ReviewState State, int Generation) CaptureCommentsAdd()
    {
        lock (_gate) return (_state, Volatile.Read(ref _refreshGen));
    }

    public bool ApplyCommentsAdd((ReviewState State, int Generation) snapshot, string cwd, CommentsAddReply reply)
    {
        if (!string.Equals(SoleTarget.PickSoleTarget(_repoRoots()), cwd, StringComparison.OrdinalIgnoreCase)) return false;
        ReviewState next;
        lock (_gate)
        {
            if (!ReferenceEquals(_state, snapshot.State) || snapshot.State.Guard != reply.Before ||
                Interlocked.CompareExchange(ref _refreshGen, snapshot.Generation + 1, snapshot.Generation) != snapshot.Generation) return false;
            next = snapshot.State with { Guard = reply.After, Comments = reply.Report };
            _state = next;
            _publishedGen = snapshot.Generation + 1;
            _publishedCwd = cwd;
        }
        StateChanged?.Invoke(next);
        return true;
    }

    public Task<ReviewState> ReadForMutationAsync(CancellationToken ct = default, bool continueAction = false)
    {
        var captured = Current;
        if (captured.Guard is null && !(continueAction && captured.ContinueGuard is not null)) return ReadAsync(ct, false, false);
        Interlocked.Increment(ref _refreshGen);
        return Task.FromResult(captured);
    }

    private async Task<ReviewState> ReadAsync(CancellationToken ct, bool includeComments, bool publish,
        bool deferComments = false, InvokeResult? statusReply = null, SaveReply? saveReply = null)
    {
        var gen = Interlocked.Increment(ref _refreshGen);
        var roots = _repoRoots();
        var sole = SoleTarget.PickSoleTarget(roots);
        ReviewState Complete(ReviewState state) => publish ? Publish(state, gen, sole) : state;

        if (roots.Count > 1)
        {
            return Complete(new ReviewState(
                Situation.Error,
                Stderr: "Open a single-folder workspace that is a git repository. git review uses one root (like the CLI cwd); multi-root is not supported."));
        }

        if (sole is null)
        {
            return Complete(new ReviewState(
                Situation.Error,
                Stderr: UserCopy.NoSoleRoot));
        }

        // Version probe: `git review --version` (verb is the flag after "review").
        // Declaring the CLI missing takes EVIDENCE of absence, not any failure at all:
        // the first invocation of a startup is the one most likely to go wrong for
        // reasons that are not the CLI, and that is where the install screen landed on
        // top of an installed CLI. With no evidence the probe is retried and the panel
        // keeps waiting -- nothing has been published yet -- instead of answering.
        if (statusReply is null)
        {
            var ver = await _cli.InvokeAsync("--version", Array.Empty<string>(), sole, cancellationToken: ct)
                .ConfigureAwait(false);
            var verdict = CliProbe.VersionVerdict(ver.Stderr, ver.ExitCode, ver.ErrorCode, ver.TimedOut);
            for (var attempt = 0; verdict == CliVerdict.Unknown && attempt < CliProbe.CliProbeRetries; attempt++)
            {
                await Task.Delay(CliProbe.CliProbeRetryDelayMs, ct).ConfigureAwait(false);
                ver = await _cli.InvokeAsync("--version", Array.Empty<string>(), sole, cancellationToken: ct)
                    .ConfigureAwait(false);
                verdict = CliProbe.VersionVerdict(ver.Stderr, ver.ExitCode, ver.ErrorCode, ver.TimedOut);
            }

            if (verdict != CliVerdict.Ok)
            {
                // A CLI that takes too long is the opposite of a CLI that is not there, and
                // offering "install it with npm" there sends the reviewer to install what is
                // already installed.
                return Complete(ver.TimedOut
                    ? new ReviewState(Situation.Error, Stderr: VersionTimeout)
                    : new ReviewState(
                        Situation.CliMissing,
                        Stderr: string.IsNullOrWhiteSpace(ver.Stderr) ? "not found" : ver.Stderr));
            }

            var versionLine = CliMessage.FirstCliLine(ver.Stdout);
            if (string.IsNullOrEmpty(versionLine))
            {
                // Some builds print version on stderr or fail only on status; continue.
            }
            else if (CliVersion.IsOutdated(versionLine))
            {
                return Complete(new ReviewState(Situation.CliOutdated, Stderr: versionLine));
            }

        }

        var status = statusReply ?? await _cli.InvokeAsync(
                "status", new[] { "--porcelain" }, sole, cancellationToken: ct)
            .ConfigureAwait(false);

        if (IsMissing(status))
        {
            return Complete(new ReviewState(
                Situation.CliMissing,
                Stderr: CliMessage.CliErrorText(status.Stderr, status.Stdout, "CLI not found")));
        }

        if (status.TimedOut)
        {
            return Complete(new ReviewState(
                Situation.Error,
                Stderr: "status --porcelain timed out"));
        }

        var exit = status.ExitCode;
        ReviewState next;

        if (exit == 3)
        {
            // Out of range: the walk cursor no longer meets the range, usually because
            // the reviewer committed on top of the staged diff. The CLI writes that to
            // stderr and prints no porcelain at all, so this must not be parsed -- it
            // used to be, which made the entry that the reviewer can act on ("undo the
            // commits with git reset --soft, or abort") come out of the panel as
            // "porcelain output has no state record" under a generic error.
            next = new ReviewState(Situation.OutOfRange, Stderr: status.Stderr);
        }
        else if (exit == 0)
        {
            try
            {
                var parsed = Porcelain.ParsePorcelain(status.Stdout);
                var hasConflict = parsed.Finish is not null;
                var isolatedClosed = !string.IsNullOrEmpty(parsed.FinishWorkspace) && !hasConflict;
                var situation = isolatedClosed ? Situation.FinishPending : SituationIds.For(exit, hasConflict, hasFinishPending: false);
                next = new ReviewState(
                    Situation: situation,
                    State: parsed.State,
                    Entries: parsed.Entries,
                    Files: parsed.FilesList,
                    Branches: isolatedClosed ? new[] { new BranchRecord(parsed.State.Branch, Saved: false, Current: true,
                        Orphan: false, Mode: parsed.State.Mode, Finish: new BranchFinish("pending", false)) } : null,
                    FinishWorkspace: parsed.FinishWorkspace,
                    Subjects: parsed.Subjects,
                    Authors: parsed.Authors,
                    Base: parsed.Base,
                    Comparison: parsed.Comparison,
                    Finish: parsed.Finish,
                    Readonly: parsed.Readonly,
                    KeysOnly: parsed.KeysOnly,
                    Draft: parsed.Draft,
                    DraftPath: parsed.DraftPath);
            }
            catch (Exception e)
            {
                // What the CLI said beats what the parser says: porcelain it could not
                // read is more often a CLI that already explained itself than a bug in
                // the tokenizer, and the reviewer can act on the former.
                next = new ReviewState(
                    Situation.Error,
                    Stderr: status.Stderr.Trim().Length > 0 ? status.Stderr : e.Message);
            }
        }
        else if (exit == 2)
        {
            // no-review: list + config
            var listTask = saveReply is not null ? Task.FromResult(new InvokeResult(saveReply.List, "", 0)) : _cli.InvokeAsync("list", new[] { "--porcelain" }, sole, cancellationToken: ct);
            var configTask = saveReply is not null ? Task.FromResult(new InvokeResult(saveReply.Config, "", 0)) : _cli.InvokeAsync("config", new[] { "--porcelain" }, sole, cancellationToken: ct);
            await Task.WhenAll(listTask, configTask).ConfigureAwait(false);
            var list = await listTask.ConfigureAwait(false);
            var config = await configTask.ConfigureAwait(false);

            var branches = list.ExitCode == 0
                ? Porcelain.ParseListPorcelain(list.Stdout)
                : Array.Empty<BranchRecord>();
            // One invocation, two readings: the fixes branches travel in the same
            // output as the inventory, so the footer section costs no extra
            // process per refresh.
            var fixes = list.ExitCode == 0
                ? Porcelain.ParseListFixes(list.Stdout)
                : Array.Empty<FixesRecord>();
            EffectiveConfig? eff = null;
            IReadOnlyList<CandidateBranch>? candidates = null;
            IReadOnlyList<CandidateRemote>? remotes = null;
            IReadOnlyList<DraftRecord>? drafts = null;
            // The guides and the walkthrough row come from THIS report, not from
            // status: outside a review status is what exits 2, so the only verb
            // that can carry them is this one. Without them the empty state drew
            // a Walkthrough section with two buttons and nothing else, while the
            // other two clients drew the rows.
            IReadOnlyList<GuideRecord>? guides = null;
            WalkthroughRecord? walkthrough = null;
            if (config.ExitCode == 0)
            {
                try
                {
                    var cp = ConfigPorcelain.ParseConfigPorcelain(config.Stdout);
                    eff = cp.Config;
                    candidates = cp.Candidates;
                    remotes = cp.Remotes;
                    drafts = cp.Drafts;
                    guides = cp.Guides;
                    walkthrough = cp.Walkthrough;
                }
                catch { /* leave null */ }
            }

            var hasPending = branches.Any(b => b.Finish?.State == "pending");
            var situation = SituationIds.For(2, hasFinishConflict: false, hasFinishPending: hasPending);
            next = new ReviewState(
                Situation: situation,
                Branches: branches,
                ContinueGuard: list.ExitCode == 0 && !list.TimedOut && list.ErrorCode is null ? ContinueReply.ParseGuard(list.Stdout) : null,
                Fixes: fixes,
                Config: eff,
                Candidates: candidates,
                Remotes: remotes,
                Drafts: drafts,
                Guides: guides,
                Walkthrough: walkthrough);
        }
        else
        {
            next = new ReviewState(
                Situation.Error,
                Stderr: CliMessage.CliErrorText(
                    status.Stderr, status.Stdout, "Something went wrong reading the review state."));
        }

        next = next with { Guard = StaleGuard.Parse(status.Stdout), NavigationState = NavigationReply.Supported(status.Stdout), SaveState = SaveReply.Supported(status.Stdout), CommentsPaths = CommentPaths.Supported(status.Stdout), InlineWhy = NavigationReply.InlineWhy(status.Stdout) };
        if (deferComments && (status.ExitCode is 0 or 2))
        {
            var primary = Complete(next with { Comments = new CommentsReport(Array.Empty<CommentRow>(), Loading: true) });
            _ = CompleteCommentsAsync(primary, gen, sole, ct);
            return primary;
        }
        if (includeComments && (status.ExitCode is 0 or 2))
        {
            if (publish) Publish(next with { Comments = new CommentsReport(Array.Empty<CommentRow>(), Loading: true) }, gen, sole);
            var response = await _cli.InvokeAsync("comments", new[]{"status", "--porcelain"}, sole, cancellationToken: ct).ConfigureAwait(false);
            var comments = Comments.Parse(response.Stdout);
            if (response.ExitCode != 0 || response.TimedOut || response.ErrorCode is not null)
                comments = comments with { Rows = comments.Rows.Concat(new[]{new CommentRow("comments-diagnostic", new[]{"", "read", response.Stderr})}).ToArray() };
            next = next with { Comments = comments };
        }
        return Complete(next);
    }

    private async Task CompleteCommentsAsync(ReviewState primary, int gen, string cwd, CancellationToken ct)
    {
        if (gen != Volatile.Read(ref _refreshGen)) return;
        CommentsReport comments;
        try
        {
            var response = await _cli.InvokeAsync("comments", new[]{"status", "--porcelain"}, cwd, cancellationToken: ct).ConfigureAwait(false);
            comments = Comments.Parse(response.Stdout);
            if (response.ExitCode != 0 || response.TimedOut || response.ErrorCode is not null)
                comments = comments with { Rows = comments.Rows.Concat(new[]{new CommentRow("comments-diagnostic", new[]{"", "read", response.Stderr})}).ToArray() };
        }
        catch (OperationCanceledException) { return; }
        catch (Exception ex)
        {
            comments = new CommentsReport(new[]{new CommentRow("comments-diagnostic", new[]{"", "read", ex.Message})});
        }
        Publish(primary with { Comments = comments }, gen, cwd);
    }

    /// <summary>
    /// A version probe that ran out of time: the CLI is there and slow, not absent, so
    /// what the panel says is where to look.
    /// </summary>
    private const string VersionTimeout =
        "`git review --version` did not finish in time and was stopped. "
        + "Run it in a terminal to see how long it takes. "
        + "See the git review pane of the Output window.";

    private static bool IsMissing(InvokeResult r) =>
        r.ErrorCode is not null
        || (r.ExitCode is not null and not 0
            && (r.Stderr.Contains("is not a git command", StringComparison.OrdinalIgnoreCase)
                || r.Stderr.Contains("not found", StringComparison.OrdinalIgnoreCase)
                || r.Stderr.Contains("ENOENT", StringComparison.OrdinalIgnoreCase)
                || r.ErrorCode is "Win32Exception" or "FileNotFoundException"));

    private ReviewState Publish(ReviewState state, int gen, string? cwd)
    {
        lock (_gate)
        {
            if (gen != Volatile.Read(ref _refreshGen)) return _state;
            HasResolved = true;
            _state = state;
            _publishedGen = gen;
            _publishedCwd = cwd;
        }
        StateChanged?.Invoke(state);
        return state;
    }
}

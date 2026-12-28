using System.Windows;
using System.Windows.Controls;
using System.Windows.Media;
using GitReview.Domain;
using GitReview.Fixtures;
using GitReview.VS.Preview;
using GitReview.VS.ToolWindows;

namespace GitReview.VS;

/// <summary>
/// Entry point for standalone preview / smoke runs.
/// Inside Visual Studio the MEF / package class is the entry (when VSIX is packed).
/// </summary>
public static class Program
{
    [STAThread]
    public static int Main(string[] args)
    {
        if (args.Any(a => a is "--preview" or "-p"))
            return PreviewApp.Run();

        if (args.Any(a => a is "--verify" or "-v"))
            return RunVerify();

        Console.WriteLine("git review workflow — Visual Studio client");
        Console.WriteLine();
        Console.WriteLine("  --preview   Open WPF panel fixture gallery (←/→)");
        Console.WriteLine("  --verify    Run layout + constant smoke checks (no xUnit)");
        Console.WriteLine();
        Console.WriteLine("Domain constants (anti-drift):");
        Console.WriteLine($"  min_cli_version = {CliVersion.MinCliVersion}");
        Console.WriteLine($"  npm_install     = {InstallHint.NpmInstallCmd}");
        Console.WriteLine($"  npm_update      = {InstallHint.NpmUpdateCmd}");
        Console.WriteLine($"  support.star    = {SupportLinks.StarUrl}");
        Console.WriteLine($"  support.bug     = {SupportLinks.BugUrl}");
        Console.WriteLine($"  multi-root fragment present: multi-root is not supported");
        return 0;
    }

    /// <summary>
    /// Structural smoke: every fixture produces a layout; walk/setup/cli labels match
    /// the product surface (same gate as PanelLayoutContractTests).
    /// </summary>
    private static int RunVerify()
    {
        var failures = 0;
        void Check(string name, bool ok, string detail = "")
        {
            if (ok) Console.WriteLine($"  ok  {name}");
            else
            {
                failures++;
                Console.WriteLine($"  FAIL {name} {detail}");
            }
        }

        Check("min_cli_version", CliVersion.MinCliVersion == "0.13.0");
        // openAllChanges is not_in: [visualstudio].
        Check("product_actions_27", ActionArgvMap.ProductActions.Count == 27);
        Check("npm_install", InstallHint.NpmInstallCmd.Contains("git-review-workflow"));
        Check("support_star", SupportLinks.StarUrl.Contains("git-review-workflow"));

        // Every fixture has to produce a layout the panel can actually draw, in both
        // the resolved and the loading pass: "at least one control" passes for almost
        // anything, so the shape checks below are what actually has to hold true.
        foreach (var (name, model) in PanelFixtures.All())
        {
            try
            {
                var layout = PanelLayoutBuilder.PanelLayout(model);
                var problems = LayoutProblems(layout);
                var loading = PanelLayoutBuilder.PanelLayout(model, loading: true);
                problems.AddRange(LayoutProblems(loading).Select(p => $"loading: {p}"));
                Check($"fixture:{name}", problems.Count == 0, string.Join("; ", problems));
            }
            catch (Exception ex)
            {
                Check($"fixture:{name}", false, ex.Message);
            }
        }

        var walk = PanelLayoutBuilder.PanelLayout(PanelFixtures.ReviewWalk());
        var walkIds = walk.CollectControls()
            .Where(c => c.Id is not (ControlId.Refresh or ControlId.FinishReview
                or ControlId.SaveReview or ControlId.AbortReview or ControlId.PreviewEdits))
            .Select(c => c.Id.Wire())
            .ToList();
        Check("walk:openEntry", walkIds.Contains("openEntry"));
        Check("walk:openChange", walkIds.Contains("openChange"));
        Check("walk:showWhy", walkIds.Contains("showWhy"));
        Check("walk:prev", walkIds.Contains("prev"));
        Check("walk:next", walkIds.Contains("next"));
        Check("walk:goToEntry", walkIds.Contains("goToEntry"));

        var setup = PanelLayoutBuilder.PanelLayout(PanelFixtures.NoReviewSetup());
        var setupLabels = setup.CollectControls().Select(c => c.Label).ToList();
        Check("setup:Choose the branch", setupLabels.Contains("Choose the branch"));

        var cli = PanelLayoutBuilder.PanelLayout(PanelFixtures.CliMissing());
        var title = cli.Blocks.OfType<Block.Paragraph>().First().Text;
        Check("cli-missing:title", title.Contains(CliVersion.MinCliVersion) && title.Contains("was not found"));

        var outdated = PanelLayoutBuilder.PanelLayout(PanelFixtures.CliOutdated());
        var ot = outdated.Blocks.OfType<Block.Paragraph>().First().Text;
        Check("cli-outdated:installed", ot.Contains("The installed git-review CLI is older than"));

        var whole = PanelLayoutBuilder.PanelLayout(PanelFixtures.ReviewWhole());
        // No "open every change at once" here: this host would open one comparison
        // window per file. Contract: not_in: [visualstudio]. Checked by id and
        // against the action list — the enum has no OpenAllChanges member, so a
        // label check could never have failed.
        Check("whole:no-open-all",
            whole.CollectControls().All(c => c.Id.Wire() != "openAllChanges")
            && !ActionArgvMap.ProductActions.Contains("openAllChanges"));
        Check("whole:file-rows", whole.Blocks.Any(b => b is Block.FileRows));

        VerifyChrome("dark", PanelChrome.DefaultDark, Check);
        VerifyChrome("light", PanelChrome.DefaultLight, Check);
        VerifyButtons(Check);
        VerifyCommentFooter(Check);
        VerifyFileFilter(Check);
        CommentsComposerChecks.Verify(Check);

        Console.WriteLine(failures == 0
            ? $"verify: ok ({PanelFixtures.All().Count} fixtures)"
            : $"verify: {failures} failure(s)");
        return failures == 0 ? 0 : 1;
    }

    /// <summary>
    /// The filter over the rendered tree: it hides rows, outlives a redraw — skeleton
    /// included — and starts empty on another review. And the walk's three glyphs all
    /// get drawn: a row used to stop at two.
    /// </summary>
    private static void VerifyFileFilter(Action<string, bool, string> check)
    {
        var model = PanelFixtures.ReviewWhole(12);
        var target = model.FilesList[4].Display;
        var panel = new PanelView { ShowTitleActions = false };
        void Draw(PanelModel m, bool loading = false)
        {
            panel.Render(PanelLayoutBuilder.PanelLayout(m, loading));
            Layout(panel, 320, 700);
        }
        TextBox Field() => Descendants(panel).OfType<TextBox>()
            .Single(t => System.Windows.Automation.AutomationProperties.GetName(t) == UserCopy.FileFilterPlaceholder);
        int Shown() => Descendants(panel).OfType<Button>().Count(b => b.Visibility == Visibility.Visible
            && model.FilesList.Any(f => f.Display == System.Windows.Automation.AutomationProperties.GetName(b)));
        bool Says(string text) => Descendants(panel).OfType<TextBlock>()
            .Any(t => t.Text == text && t.Visibility == Visibility.Visible);

        Draw(model);
        check("file-filter:unfiltered", Shown() == 12 && Says(UserCopy.FileFilterPlaceholder), $"{Shown()} rows");
        Field().Text = target.ToUpperInvariant();
        check("file-filter:hides", Shown() == 1 && Says("1 of 12 files"), $"{Shown()} rows");
        Draw(model with { LastOpened = target });
        Draw(model, loading: true);
        Draw(model);
        check("file-filter:survives-redraw", Field().Text == target.ToUpperInvariant() && Shown() == 1, $"{Shown()} rows");
        Field().Text = "no-such-file";
        check("file-filter:no-match", Shown() == 0 && Says(UserCopy.FileFilterNoMatch), $"{Shown()} rows");
        Draw(model with { Branch = "review/other" });
        check("file-filter:other-review", Field().Text.Length == 0 && Shown() == 12, $"{Shown()} rows");

        Draw(PanelFixtures.ReviewWalk());
        var nav = Descendants(panel).OfType<Button>().Select(b => b.Content as string)
            .Where(c => c is PanelView.GlyphPrev or PanelView.GlyphNext or PanelView.GlyphSearch).ToList();
        check("walk:three-glyphs",
            nav.SequenceEqual(new[] { PanelView.GlyphPrev, PanelView.GlyphNext, PanelView.GlyphSearch }),
            string.Join(" ", nav));
    }

    private static void VerifyCommentFooter(Action<string, bool, string> check)
    {
        const double width = 320, height = 400;
        var whole = PanelFixtures.ReviewWhole(60);
        var step = PanelFixtures.ReviewStep() with { Files = whole.Files, EntryCount = 60 };
        var why = new PanelWhy(WhyState.Present, string.Concat(Enumerable.Repeat("Read before editing.\n", 60)));
        var walk = PanelFixtures.ReviewWalk() with { Why = why };
        var reports = Enumerable.Range(1, 30).Select(i =>
            $"comments-context\tc{i}\treview\tactive\tg\tFeature\ncomments-document\t/l{i}\tc{i}\tlocal\tpresent\tr");
        var report = Comments.Parse("comments-guard\tg\n" + string.Join("\n", reports));

        foreach (var (name, model) in new[]
        {
            ("whole", whole), ("step", step), ("walk", walk),
            ("compare", whole with { Readonly = true }),
            ("conflict", step with { Situation = Situation.FinishConflict }),
        })
        {
            var panel = new PanelView { ShowTitleActions = false };
            var actions = new List<string>();
            panel.ActionRequested += (id, _, _) => actions.Add(id);
            panel.Render(PanelLayoutBuilder.PanelLayout(model with { Comments = report }));
            Layout(panel, width, height);
            var buttons = Descendants(panel).OfType<Button>().ToList();
            var add = buttons.Single(b => (b.Content as string) == CommentsCopy.add);
            var before = add.TranslatePoint(new Point(0, 0), panel).Y;
            var initiallyVisible = before >= 0 && add.ActualHeight > 0 && before + add.ActualHeight <= height;

            buttons.Single(b => (b.Content as string) == "▶ " + CommentsCopy.title)
                .RaiseEvent(new RoutedEventArgs(System.Windows.Controls.Primitives.ButtonBase.ClickEvent));
            Layout(panel, width, height);
            var scrolls = Descendants(panel).OfType<ScrollViewer>().Where(s => s.ScrollableHeight > 0).ToList();
            foreach (var scroll in scrolls) scroll.ScrollToEnd();
            Layout(panel, width, height);
            var after = add.TranslatePoint(new Point(0, 0), panel).Y;
            add.RaiseEvent(new RoutedEventArgs(System.Windows.Controls.Primitives.ButtonBase.ClickEvent));

            check($"comment-footer:{name}", initiallyVisible && Math.Abs(before - after) < 1 && scrolls.Count == 2
                && scrolls.All(s => !add.IsDescendantOf(s) && s.VerticalOffset > 0)
                && actions.SequenceEqual(new[] { "addComment" }),
                $"button y={before:0}/{after:0}, height={add.ActualHeight:0}, scrolling regions={scrolls.Count}");
        }
    }

    /// <summary>
    /// What the WPF renderer needs of a layout, checked on every fixture: a screen
    /// with nothing on it, a control with no accessible name, or a row the panel
    /// cannot lay out are all things that draw as a blank pane rather than throw.
    /// </summary>
    private static List<string> LayoutProblems(PanelLayout layout)
    {
        var problems = new List<string>();
        if (layout.Blocks.Count == 0) problems.Add("no blocks");

        var controls = layout.CollectControls();
        if (!controls.Any(c => c.Id == ControlId.Refresh))
            problems.Add("no refresh in the title bar");
        foreach (var c in controls)
        {
            if (string.IsNullOrWhiteSpace(c.AccessibleName))
                problems.Add($"{c.Id.Wire()} has no accessible name");
            if (c.Label is null && c.Emphasis != Emphasis.Icon)
                problems.Add($"{c.Id.Wire()} has no label and is not an icon");
        }
        // Row controls are exempt, for the same reason PanelLayout's own invariant
        // exempts them: a row control is a per-row affordance repeated once per
        // row, so counting them would make the rule depend on how many drafts or
        // reviews the reviewer happens to have.
        if (controls.Count(c => c.Emphasis == Emphasis.Primary && c.Index is null) > 1)
            problems.Add("more than one primary");

        foreach (var block in Flatten(layout.Blocks))
        {
            switch (block)
            {
                case Block.Row row when row.Controls.Count is < 1 or > 3:
                    problems.Add($"row with {row.Controls.Count} controls");
                    break;
                case Block.Paragraph p when string.IsNullOrWhiteSpace(p.Text):
                    problems.Add("empty paragraph");
                    break;
                case Block.Heading h when string.IsNullOrWhiteSpace(h.Text):
                    problems.Add("empty heading");
                    break;
                case Block.InventoryRows inv:
                    foreach (var row in inv.Rows)
                    {
                        if (string.IsNullOrWhiteSpace(row.Name)) problems.Add("inventory row with no name");
                        if (row.Controls.Count == 0 && string.IsNullOrWhiteSpace(row.HelpTooltip))
                            problems.Add($"inventory row {row.Name} has neither controls nor a tooltip");
                    }
                    break;
            }
        }
        return problems;
    }

    private static IEnumerable<Block> Flatten(IEnumerable<Block> blocks)
    {
        foreach (var b in blocks)
        {
            yield return b;
            if (b is Block.ToolsSection ts)
                foreach (var nested in Flatten(ts.NestedBlocks)) yield return nested;
        }
    }

    /// <summary>
    /// Both chrome variants have to stand on their own: <see cref="VsTheme"/> takes
    /// the host's colors where an environment key owns one, but every brush with no
    /// key behind it is served from here, and the fallback serves all of them. Two
    /// ways that went wrong before, both invisible until someone opened the panel in
    /// the other theme: a brush defaulting to <c>SystemColors</c>, which follows
    /// Windows rather than the IDE, and a fill picked for one variant sitting under
    /// text picked for the other.
    /// </summary>
    private static void VerifyChrome(string variant, PanelChrome chrome, Action<string, bool, string> check)
    {
        var system = typeof(SystemColors).GetProperties()
            .Where(p => typeof(Brush).IsAssignableFrom(p.PropertyType))
            .Select(p => p.GetValue(null))
            .OfType<Brush>()
            .ToList();

        var brushes = typeof(PanelChrome).GetProperties()
            .Where(p => p.PropertyType == typeof(Brush))
            .Select(p => (p.Name, Brush: (Brush)p.GetValue(chrome)!))
            .ToList();

        var borrowed = brushes.Where(b => system.Any(sc => ReferenceEquals(sc, b.Brush))).ToList();
        check($"chrome:{variant}:no-system-colors", borrowed.Count == 0,
            string.Join(", ", borrowed.Select(b => b.Name)));

        // Text over its own fill. The thresholds are WCAG AA: 4.5 for body text,
        // 3 for the muted and link weights.
        Contrast("foreground", chrome.Background, chrome.Foreground, 4.5);
        Contrast("muted", chrome.Background, chrome.MutedForeground, 3.0);
        Contrast("link", chrome.Background, chrome.LinkForeground, 3.0);
        Contrast("badge", chrome.BadgeBackground, chrome.BadgeForeground, 4.5);
        Contrast("code", chrome.CodeBackground, chrome.Foreground, 4.5);
        Contrast("warning", chrome.WarningBackground, chrome.Foreground, 4.5);
        Contrast("primary", chrome.PrimaryBackground, chrome.PrimaryForeground, 4.5);
        Contrast("row-selected", chrome.RowSelected, chrome.Foreground, 3.0);
        Contrast("secondary", chrome.SecondaryBackground, chrome.Foreground, 4.5);
        // A disabled label is exempt from AA, but not from being read: this is the
        // pair that used to come out of WPF's stock template as #838383 on #F4F4F4.
        Contrast("disabled", chrome.DisabledBackground, chrome.DisabledForeground, 3.0);

        // Fills that carry no text still have to be visible against the panel.
        Contrast("skeleton", chrome.Background, chrome.Skeleton, 1.1);
        Contrast("border", chrome.Background, chrome.Border, 1.1);
        Contrast("row-hover", chrome.Background, chrome.RowHover, 1.02);
        // Hover has to differ from rest, and a disabled button from the panel it sits on.
        Contrast("button-hover", chrome.SecondaryBackground, chrome.ButtonHover, 1.1);
        Contrast("primary-hover", chrome.PrimaryBackground, chrome.PrimaryHover, 1.1);
        Contrast("disabled-fill", chrome.Background, chrome.DisabledBackground, 1.1);

        void Contrast(string name, Brush back, Brush front, double min)
        {
            var ratio = Ratio(Solid(back), Solid(front));
            check($"chrome:{variant}:{name}", ratio >= min, $"{ratio:0.00} < {min:0.00}");
        }
    }

    /// <summary>
    /// The panel's buttons have to keep taking their colors from the style in
    /// <see cref="PanelButtons"/>, never from assignments on the instance — a local
    /// value beats a style trigger (see CLAUDE.md, "un trigger de Style pierde
    /// contra un valor local"), which is how a disabled Continue once came out as
    /// the Windows fill with a #838383 label, a white block over the dark theme.
    /// Renders for real (Main is STA), because that's the only place the triggers
    /// have run.
    /// </summary>
    private static void VerifyButtons(Action<string, bool, string> check)
    {
        // A repository whose saved reviews cannot all be resumed: one has an active
        // review of the same branch, one has no metadata. Both keep Continue disabled.
        var listPorcelain = string.Join("\n", new[]
        {
            "branch\treview/feature/i18n\t0\t0\t1",
            "branch\treview-saved/feature/i18n\t1\t0\t0\twhole",
            "branch\treview-saved/feature/search\t1\t0\t0\twalk\t2\t3",
        });
        var model = PanelModelBuilder.BuildPanelModel(
            new ReviewState(
                Situation.NoReview,
                Config: new EffectiveConfig("main", "origin"),
                Branches: Porcelain.ParseListPorcelain(listPorcelain)),
            new PanelInputs(false));

        var chrome = PanelChrome.DefaultDark;
        var panel = new PanelView(chrome) { Width = 380, Height = 700 };
        panel.Render(PanelLayoutBuilder.PanelLayout(model));
        panel.Measure(new Size(380, 700));
        panel.Arrange(new Rect(0, 0, 380, 700));
        panel.UpdateLayout();

        // busy is what switches the draft controls off: without a second panel
        // the check would only ever see enabled buttons and the disabled pair
        // below would go unread.
        var drafts = new PanelView(chrome) { Width = 380, Height = 700 };
        drafts.Render(PanelLayoutBuilder.PanelLayout(PanelFixtures.NoReviewDraftsBusy()));
        drafts.Measure(new Size(380, 700));
        drafts.Arrange(new Rect(0, 0, 380, 700));
        drafts.UpdateLayout();

        var buttons = Descendants(panel).OfType<System.Windows.Controls.Button>()
            .Concat(Descendants(drafts).OfType<System.Windows.Controls.Button>())
            .ToList();
        check("buttons:styled", buttons.Count > 0 && buttons.All(b => b.Style is not null),
            $"{buttons.Count(b => b.Style is null)} of {buttons.Count} on the stock template");

        // A row header's glyph carries no fill, so it has no disabled pair to swap
        // in — it dims by opacity instead. Asking it for the pair below would fail
        // the check for doing the right thing, so the question goes to buttons
        // that do have a fill.
        var disabled = buttons
            .Where(b => !b.IsEnabled && !PanelView.BareTag.Equals(b.Tag as string))
            .ToList();
        check("buttons:disabled-present", disabled.Count > 0, "fixture stopped producing one");

        // And the dimming itself, which is the whole of what says "disabled"
        // there: without it a bare glyph looks the same enabled and not.
        var bareDisabled = buttons
            .Where(b => !b.IsEnabled && PanelView.BareTag.Equals(b.Tag as string))
            .ToList();
        check("buttons:bare-disabled-dimmed",
            bareDisabled.Count > 0 && bareDisabled.All(b => b.Opacity < 1.0),
            bareDisabled.Count == 0
                ? "fixture stopped producing one"
                : string.Join(", ", bareDisabled
                    .Where(b => b.Opacity >= 1.0)
                    .Select(b => $"{b.Content}")));

        // What a disabled button must not do is take the stock template's fill:
        // it has to come out in the chrome's disabled pair, and stay readable.
        check("buttons:disabled-fill",
            disabled.All(b => ReferenceEquals(b.Background, chrome.DisabledBackground)),
            string.Join(", ", disabled
                .Where(b => !ReferenceEquals(b.Background, chrome.DisabledBackground))
                .Select(b => $"{b.Content}={Describe(b.Background)}")));
        check("buttons:disabled-text",
            disabled.All(b => ReferenceEquals(b.Foreground, chrome.DisabledForeground)),
            string.Join(", ", disabled
                .Where(b => !ReferenceEquals(b.Foreground, chrome.DisabledForeground))
                .Select(b => $"{b.Content}={Describe(b.Foreground)}")));

        // Every icon control draws its OWN glyph; the default arm of that switch is
        // Next's arrow, so an unmapped id comes out as a ▶ — which is how Discard
        // the guide, and later Discard the extracted edits, drew one. Checked over
        // EVERY fixture, not a hand-written list of tooltips: a hand-written list
        // is exactly what let the second one through.
        var stray = new List<string>();
        var unmarked = new List<string>();
        var localFg = new List<string>();
        var iconsSeen = 0;
        var labelledSeen = 0;
        // The verbs that open something wear the mark of what they open, the same
        // as their rows do.
        var leadGlyph = new Dictionary<ControlId, string>
        {
            [ControlId.OpenChange] = PanelView.GlyphDiff,
            [ControlId.OpenEntry] = PanelView.GlyphFile,
        };
        foreach (var (fixtureName, fixtureModel) in PanelFixtures.All())
        {
            var layout = PanelLayoutBuilder.PanelLayout(fixtureModel);
            // Name -> id: two rows of the same block repeat one accessible name,
            // and they always carry the same id, so the first one answers for all.
            var iconIds = layout.CollectControls()
                .Where(c => c.Emphasis == Emphasis.Icon && !string.IsNullOrEmpty(c.AccessibleName))
                .GroupBy(c => c.AccessibleName!, StringComparer.Ordinal)
                .ToDictionary(g => g.Key, g => g.First().Id, StringComparer.Ordinal);
            // Counted by their rendered content and NOT looked up by accessible
            // name: a button that lost its glyph also loses the automation name
            // that came with it, so a name-keyed check answers about a button it
            // can no longer find — which is to say it passes.
            var leads = layout.CollectControls()
                .Where(c => c.Emphasis != Emphasis.Icon && c.Emphasis != Emphasis.Link
                    && leadGlyph.ContainsKey(c.Id))
                .GroupBy(c => (c.Id, Label: c.Label ?? c.AccessibleName ?? ""))
                .ToList();
            if (iconIds.Count == 0 && leads.Count == 0) continue;

            var view = new PanelView(chrome) { Width = 380, Height = 700 };
            view.Render(layout);
            view.Measure(new Size(380, 700));
            view.Arrange(new Rect(0, 0, 380, 700));
            view.UpdateLayout();

            var rendered = Descendants(view).OfType<System.Windows.Controls.Button>().ToList();
            foreach (var g in leads)
            {
                var want = leadGlyph[g.Key.Id] + "  " + g.Key.Label;
                labelledSeen += g.Count();
                if (rendered.Count(b => (b.Content as string) == want) < g.Count())
                    unmarked.Add($"{fixtureName}:{g.Key.Label}");
            }

            foreach (var b in rendered)
            {
                // A content that paints its own text colour beats the style's
                // disabled setter and leaves a disabled button reading as live:
                // the same class of bug as the disabled pair below, one level
                // deeper, where neither of those two checks can see it.
                if (b.Content is System.Windows.Controls.TextBlock tb && HasLocalForeground(tb))
                    localFg.Add($"{fixtureName}:{TextOf(tb)}");

                var an = System.Windows.Automation.AutomationProperties.GetName(b);
                if (an is null || !iconIds.TryGetValue(an, out var id)) continue;
                iconsSeen++;
                // Next is the one control the arrow belongs to; on anything else
                // it is the default arm answering for an unmapped id.
                if (id != ControlId.Next && (b.Content as string) == "▶")
                    stray.Add($"{fixtureName}:{an}");
            }
        }
        check("icons:own-glyph", stray.Count == 0,
            $"{string.Join(", ", stray.Distinct())} fell through to Next's arrow");
        // Without this the sweep passes empty the day CollectControls stops
        // seeing a block of rows, which is the other half of the same bug.
        check("icons:own-glyph-coverage", iconsSeen >= 12, $"only {iconsSeen} icon controls rendered");
        check("icons:labelled-glyph", unmarked.Count == 0,
            $"{string.Join(", ", unmarked.Distinct())} lost the mark of what they open");
        check("icons:labelled-glyph-coverage", labelledSeen >= 3,
            $"only {labelledSeen} labelled open-verbs rendered");
        check("buttons:content-inherits-foreground", localFg.Count == 0,
            string.Join(", ", localFg.Distinct()));

        // And the file rows, whose content is a TextBlock and not a string: the
        // mark rides the SAME TextBlock as the path, because split across a panel
        // the path is handed an unbounded width and loses its ellipsis.
        var fileRows = new PanelView(chrome) { Width = 380, Height = 700 };
        fileRows.Render(PanelLayoutBuilder.PanelLayout(PanelFixtures.ReviewWhole()));
        fileRows.Measure(new Size(380, 700));
        fileRows.Arrange(new Rect(0, 0, 380, 700));
        fileRows.UpdateLayout();
        var paths = Descendants(fileRows).OfType<System.Windows.Controls.Button>()
            .Select(b => b.Content as System.Windows.Controls.TextBlock)
            .Where(t => t is not null && t.TextTrimming == TextTrimming.CharacterEllipsis)
            .Select(t => TextOf(t!))
            .ToList();
        check("icons:file-row-glyph",
            paths.Count > 0 && paths.All(t => t.StartsWith(PanelView.GlyphDiff)),
            paths.Count == 0
                ? "fixture stopped producing a file row"
                : string.Join(" | ", paths.Where(t => !t.StartsWith(PanelView.GlyphDiff))) + " unmarked");

        // The footer with every section open: it's capped and scrolls, so the body
        // above it survives. DockPanel hands the Bottom band whatever height it asks
        // for, so without the cap the panel became the footer — and its own tail was
        // then clipped by the window with no scrollbar to reach it.
        const double h = 460;
        var footerView = new PanelView(chrome) { Width = 320, Height = h, ShowTitleActions = false };
        footerView.Render(PanelLayoutBuilder.PanelLayout(PanelFixtures.NoReviewFixes()));
        Layout(footerView, 320, h);
        foreach (var t in Descendants(footerView).OfType<System.Windows.Controls.Button>()
                     .Where(b => (b.Content as string)?.StartsWith("▶ ") == true).ToList())
        {
            t.RaiseEvent(new RoutedEventArgs(System.Windows.Controls.Primitives.ButtonBase.ClickEvent));
        }
        Layout(footerView, 320, h);
        var scrolls = Descendants(footerView).OfType<ScrollViewer>().ToList();
        var footerScroll = scrolls.FirstOrDefault(sv => sv.Content is StackPanel sp
            && Descendants(sp).OfType<System.Windows.Controls.Button>()
                .Any(b => (b.Content as string)?.EndsWith(" Support") == true));
        check("footer:capped", footerScroll is not null && footerScroll.ActualHeight <= h * PanelView.FooterMaxFraction + 1,
            footerScroll is null
                ? "no scroll viewer holds the footer sections"
                : $"footer took {footerScroll.ActualHeight:0} of {h:0}");
        check("footer:scrolls", footerScroll is not null && footerScroll.ScrollableHeight > 0,
            "the capped footer does not scroll, so its tail is unreachable");
    }

    /// <summary>Measure + arrange + update, the three every check needs before it reads a size.</summary>
    private static void Layout(FrameworkElement view, double width, double height)
    {
        view.Measure(new Size(width, height));
        view.Arrange(new Rect(0, 0, width, height));
        view.UpdateLayout();
    }

    /// <summary>
    /// The text of a block, inlines included: the Text property answers empty
    /// once the content was built out of runs, which is how a check on it passes
    /// for the wrong reason.
    /// </summary>
    private static string TextOf(System.Windows.Controls.TextBlock tb) =>
        tb.Inlines.Count > 0
            ? string.Concat(tb.Inlines.OfType<System.Windows.Documents.Run>().Select(r => r.Text))
            : tb.Text;

    /// <summary>
    /// Whether a run of text paints its own colour instead of inheriting the
    /// button's — asked of the block and of every inline inside it.
    /// </summary>
    private static bool HasLocalForeground(System.Windows.Controls.TextBlock tb) =>
        tb.ReadLocalValue(System.Windows.Controls.TextBlock.ForegroundProperty) != DependencyProperty.UnsetValue
        || tb.Inlines.Any(i => i.ReadLocalValue(System.Windows.Documents.TextElement.ForegroundProperty)
            != DependencyProperty.UnsetValue);

    private static string Describe(Brush? b) =>
        b is SolidColorBrush s ? s.Color.ToString() : b?.ToString() ?? "null";

    private static IEnumerable<DependencyObject> Descendants(DependencyObject root)
    {
        var count = VisualTreeHelper.GetChildrenCount(root);
        for (var i = 0; i < count; i++)
        {
            var child = VisualTreeHelper.GetChild(root, i);
            yield return child;
            foreach (var d in Descendants(child)) yield return d;
        }
    }

    private static Color Solid(Brush b) => ((SolidColorBrush)b).Color;

    private static double Ratio(Color a, Color b)
    {
        var (la, lb) = (Luminance(a), Luminance(b));
        var (hi, lo) = la > lb ? (la, lb) : (lb, la);
        return (hi + 0.05) / (lo + 0.05);
    }

    private static double Luminance(Color c) =>
        0.2126 * Channel(c.R) + 0.7152 * Channel(c.G) + 0.0722 * Channel(c.B);

    private static double Channel(byte v)
    {
        var s = v / 255.0;
        return s <= 0.03928 ? s / 12.92 : Math.Pow((s + 0.055) / 1.055, 2.4);
    }
}

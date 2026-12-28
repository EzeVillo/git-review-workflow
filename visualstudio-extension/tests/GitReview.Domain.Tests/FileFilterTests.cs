using GitReview.Fixtures;
using Xunit;

namespace GitReview.Domain.Tests;

/// <summary>Mirror of <c>FileFilterTest</c> in the JetBrains client.</summary>
public class FileFilterTests
{
    private static readonly string[] Paths = { "README.md", "src/Views/Panel.kt", "test/views/PanelTest.kt" };

    [Fact]
    public void Matches_anywhere_in_the_path_ignoring_case_and_the_direction_of_the_slash()
    {
        Assert.Equal(new[] { 1, 2 }, FileFilter.Rows(Paths, " VIEWS "));
        Assert.Equal(new[] { 1 }, FileFilter.Rows(Paths, "src\\views"));
        Assert.Equal(new[] { 0, 1, 2 }, FileFilter.Rows(Paths, ""));
    }

    [Fact]
    public void The_status_only_speaks_while_something_is_typed()
    {
        Assert.Equal("", FileFilter.Status("  ", 3, 3));
        Assert.Equal("2 of 3 files", FileFilter.Status("views", 2, 3));
        Assert.Equal("No files match.", FileFilter.Status("zzz", 0, 3));
    }

    private static string? Scope(PanelModel model) =>
        PanelLayoutBuilder.PanelLayout(model).Blocks.OfType<Block.FileRows>().Single().FilterScope;

    [Fact]
    public void The_filter_is_offered_from_two_files_on_and_belongs_to_one_list()
    {
        Assert.Null(Scope(PanelFixtures.ReviewWhole(1)));
        var whole = PanelFixtures.ReviewWhole(2);
        Assert.NotNull(Scope(whole));
        // Opening a file redraws the panel and must not clear what was typed.
        Assert.Equal(Scope(whole), Scope(whole with { LastOpened = "x" }));
        Assert.NotEqual(Scope(whole), Scope(whole with { Branch = "review/other" }));

        var step = PanelFixtures.ReviewStep() with { Files = whole.Files };
        Assert.NotEqual(Scope(step), Scope(step with { Position = (step.Position ?? 1) + 1 }));
    }

    [Fact]
    public void Only_a_walk_carries_the_magnifier()
    {
        static bool Has(PanelModel model) =>
            PanelLayoutBuilder.PanelLayout(model).CollectControls().Any(c => c.Id == ControlId.GoToEntry);
        Assert.True(Has(PanelFixtures.ReviewWalk()));
        Assert.False(Has(PanelFixtures.ReviewStep()));
        Assert.False(Has(PanelFixtures.ReviewWhole()));
    }
}

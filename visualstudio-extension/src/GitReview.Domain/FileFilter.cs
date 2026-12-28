namespace GitReview.Domain;

/// <summary>
/// The filter of the panel's file list (the canonical's <c>file_filter:</c>): which rows
/// stay, and what the line under the field says. Matching is <see cref="PickerRows"/>'s,
/// over the whole path; git writes paths with <c>/</c>, so one pasted from Windows
/// matches just the same.
/// </summary>
public static class FileFilter
{
    public static IReadOnlyList<int> Rows(IReadOnlyList<string> paths, string needle) =>
        PickerRows.Rows(paths, needle.Replace('\\', '/'), freeText: false);

    /// <summary>Empty without a filter: the list's heading already says how many there are.</summary>
    public static string Status(string needle, int shown, int total)
    {
        if (string.IsNullOrWhiteSpace(needle)) return string.Empty;
        return shown == 0
            ? UserCopy.FileFilterNoMatch
            : UserCopy.FileFilterCount
                .Replace("{shown}", shown.ToString())
                .Replace("{total}", total.ToString());
    }
}

using System.Text.RegularExpressions;

namespace GitReview.Domain;

/// The images of a comment. The CLI stores each one next to the document, in
/// assets/&lt;sha256&gt;.&lt;ext&gt;, and the Markdown names it with that relative path.
/// The client checks what it sends the same way the CLI will, so that a refusal
/// shows in the form instead of after the save.
public static class CommentImages
{
    public const int MaxBytes = 5 * 1024 * 1024;
    public static readonly IReadOnlyList<string> Extensions = new[] { "png", "jpg", "jpeg", "gif", "webp" };

    /// The format by its signature; SVG stays out because it can carry scripts.
    public static string? Kind(byte[] bytes)
    {
        bool Starts(byte[] sig, int at = 0) => bytes.Length >= at + sig.Length && sig.Select((b, i) => bytes[at + i] == b).All(x => x);
        bool Ascii(string text, int at = 0) => Starts(text.Select(c => (byte)c).ToArray(), at);
        if (Starts(new byte[] { 0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a })) return "png";
        if (Starts(new byte[] { 0xff, 0xd8, 0xff })) return "jpg";
        if (Ascii("GIF87a") || Ascii("GIF89a")) return "gif";
        if (bytes.Length >= 12 && Ascii("RIFF") && Ascii("WEBP", 8)) return "webp";
        return null;
    }

    /// Why the CLI would refuse these bytes, or null.
    public static string? Refusal(byte[] bytes) =>
        bytes.Length > MaxBytes ? CommentsCopy.imageTooLarge : Kind(bytes) is null ? CommentsCopy.imageUnsupported : null;

    public sealed record Ref(string Alt, string Name);
    private static readonly Regex Pattern = new(@"!\[([^\]\n]*)\]\(assets/([0-9a-f]{64}\.(?:png|jpg|gif|webp))\)", RegexOptions.CultureInvariant);

    /// The images that a comment shows, in order and each once.
    public static IReadOnlyList<Ref> Refs(string body) =>
        Pattern.Matches(body).Cast<Match>().Select(m => new Ref(m.Groups[1].Value, m.Groups[2].Value)).GroupBy(r => r.Name).Select(g => g.First()).ToArray();
}

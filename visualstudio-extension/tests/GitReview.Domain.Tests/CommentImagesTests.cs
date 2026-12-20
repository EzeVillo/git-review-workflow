using Xunit;

namespace GitReview.Domain.Tests;

public sealed class CommentImagesTests
{
    private static byte[] Bytes(string text) => text.Select(c => (byte)c).ToArray();

    [Fact] public void RecognizesTheFourFormatsBySignatureOnly() {
        Assert.Equal("png", CommentImages.Kind(new byte[]{0x89,0x50,0x4e,0x47,0x0d,0x0a,0x1a,0x0a,1}));
        Assert.Equal("jpg", CommentImages.Kind(new byte[]{0xff,0xd8,0xff,0xe0}));
        Assert.Equal("gif", CommentImages.Kind(Bytes("GIF87a..")));
        Assert.Equal("webp", CommentImages.Kind(Bytes("RIFF\0\0\0\0WEBPVP8 ")));
        Assert.Null(CommentImages.Kind(Bytes("<svg xmlns='http://www.w3.org/2000/svg'/>")));
        Assert.Equal(CommentsCopy.imageUnsupported, CommentImages.Refusal(Bytes("text")));
        Assert.Equal(CommentsCopy.imageTooLarge, CommentImages.Refusal(new byte[CommentImages.MaxBytes + 1]));
    }
    [Fact] public void ReadsOnlyTheImagesTheCliWritesEachOnce() {
        var name = new string('a', 64) + ".png";
        var refs = CommentImages.Refs($"Look.\n\n![red](assets/{name})\n![again](assets/{name})\n![x](https://example.invalid/x.png)\n![y](assets/short.png)");
        Assert.Equal(new[]{ new CommentImages.Ref("red", name) }, refs);
    }
    [Fact] public void CapabilityComesFromTheCli() {
        Assert.True(Comments.Parse("comments-add-reply\t1\ncomments-add-attach\t1").SupportsAttach);
        Assert.False(Comments.Parse("comments-add-reply\t1").SupportsAttach);
    }
}

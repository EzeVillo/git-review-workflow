package com.ezevillo.gitreview.ui

import com.ezevillo.gitreview.domain.*
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test
import java.awt.datatransfer.DataFlavor
import java.io.File
import java.nio.file.Files
import javax.swing.SwingUtilities

class CommentImagesTest {
    private fun edt(test: () -> Unit) = SwingUtilities.invokeAndWait(test)
    private val png = byteArrayOf(0x89.toByte(), 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3)

    @Test fun recognizesTheFourFormatsBySignatureOnly() {
        assertEquals("png", CommentImages.kind(png))
        assertEquals("jpg", CommentImages.kind(byteArrayOf(0xff.toByte(), 0xd8.toByte(), 0xff.toByte(), 0)))
        assertEquals("gif", CommentImages.kind("GIF89a..".toByteArray()))
        assertEquals("webp", CommentImages.kind("RIFF\u0000\u0000\u0000\u0000WEBPVP8 ".toByteArray()))
        assertNull(CommentImages.kind("<svg xmlns='http://www.w3.org/2000/svg'/>".toByteArray()))
        assertEquals(CommentsCopy.imageUnsupported, CommentImages.refusal("text".toByteArray()))
        assertEquals(CommentsCopy.imageTooLarge, CommentImages.refusal(ByteArray(CommentImages.MAX_BYTES + 1)))
    }
    @Test fun readsOnlyTheImagesTheCliWritesEachOnce() {
        val name = "a".repeat(64) + ".png"
        val body = "Look.\n\n![red](assets/$name)\n![again](assets/$name)\n![x](https://example.invalid/x.png)\n![y](assets/short.png)"
        assertEquals(listOf(CommentImages.Ref("red", name)), CommentImages.refs(body))
    }
    @Test fun capabilityComesFromTheCli() {
        assertTrue(parseComments("comments-add-reply\t1\ncomments-add-attach\t1\n").supportsAttach)
        assertFalse(parseComments("comments-add-reply\t1\n").supportsAttach)
    }
    @Test fun anImageAloneCanBeSavedAndARefusedFileIsNotAdded() = edt {
        val dir = Files.createTempDirectory("comment-images-test").toFile()
        val image = File(dir, "capture.png").apply { writeBytes(png) }
        val text = File(dir, "notes.png").apply { writeText("plain") }
        val form = CommentForm(null, listOf("local"), attach = true, pickFiles = { listOf(image, text) }) {}
        assertFalse(form.canSave)
        form.attachButton.doClick()
        assertEquals(listOf(image), form.images)
        assertEquals(CommentsCopy.imageUnsupported, form.imageError.text)
        assertTrue(form.canSave)
        form.removeImage(image)
        assertFalse(form.canSave)
        dir.deleteRecursively()
    }
    @Test fun pastesFilesAndImagesWithoutTextAndLeavesTextToTheEditor() = edt {
        val form = CommentForm(null, listOf("local"), attach = true) {}
        fun takes(vararg flavors: DataFlavor) = form.takesImages { it in flavors }
        assertTrue(takes(DataFlavor.imageFlavor))
        assertTrue(takes(DataFlavor.javaFileListFlavor, DataFlavor.stringFlavor))
        assertFalse(takes(DataFlavor.imageFlavor, DataFlavor.stringFlavor))
        assertFalse(takes(DataFlavor.stringFlavor))
        assertFalse(CommentForm(null, listOf("local")) {}.takesImages { true })
    }
    @Test fun withoutTheCapabilityTheFormHasNoImageControls() = edt {
        val form = CommentForm(null, listOf("local")) {}
        assertNull(form.attachButton.parent)
    }
}

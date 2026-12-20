package com.ezevillo.gitreview.ui

import com.intellij.BundleBase
import com.intellij.openapi.ui.DialogWrapper
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/**
 * Message dialogs run their title and buttons through the platform's mnemonic
 * parsers, so these go through the same parsers, in the same order, instead of
 * pinning the escape sequences.
 */
class UiMessagesTest {
    private val labels = listOf("Keep edits & remove Undo", "Delete a&b", "Delete feature/a_b", "Delete")

    @Test
    fun `a dialog title is drawn with its ampersands`() {
        for (text in labels + "Keep your edits & remove Undo?") {
            assertEquals(text, BundleBase.replaceMnemonicAmpersand(UiMessages.titleText(text)))
        }
    }

    @Test
    fun `a dialog button is drawn with its ampersands and underscores`() {
        for (text in labels) {
            val name = BundleBase.replaceMnemonicAmpersand(UiMessages.buttonText(text))
            val drawn = DialogWrapper.extractMnemonic(name)
            assertEquals(text, drawn.second)
            assertEquals(0, drawn.first, "\"$text\" must not gain a mnemonic")
        }
    }
}

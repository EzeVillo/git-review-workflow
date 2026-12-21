package com.ezevillo.gitreview.ui

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.File

/**
 * Tools > git review works with a panel nobody ever opened, and then nobody read
 * the review state: Compare answered that the repository had changed, Continue
 * that there were no saved reviews. The actions need a live IDE to run, so this
 * reads the source: every one goes through [StateAction], which reads first.
 */
class MenuStateTest {
    private val source = File("src/main/kotlin/com/ezevillo/gitreview/ui/actions/ReviewActions.kt").readText()

    @Test
    fun `every menu action reads the state before running`() {
        val parents = Regex("""class (\w+) : (\w+)\(\)""").findAll(source).associate { it.groupValues[1] to it.groupValues[2] }
        assertTrue("CompareReviewAction" in parents && "ContinueReviewAction" in parents, "no actions found: $parents")
        // These two only open a page, or repeat what the panel already shows.
        assertEquals(setOf("StateAction", "InstallCliAction", "ShowWhyAction"), parents.filterValues { it == "AnAction" }.keys)
    }

    @Test
    fun `the shared entry resolves the state first and cannot be bypassed`() {
        val base = source.substringAfter("abstract class StateAction").substringBefore("\n}")
        assertTrue("final override fun actionPerformed" in base, base)
        assertTrue(base.indexOf("resolveState()") in 0 until base.indexOf("perform(e)"), base)
    }
}

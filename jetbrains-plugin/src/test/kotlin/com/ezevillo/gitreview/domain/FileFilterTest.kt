package com.ezevillo.gitreview.domain

import com.ezevillo.gitreview.fixtures.PanelFixtures
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** Espejo de `FileFilterTests` del cliente de Visual Studio. */
class FileFilterTest {
    private val paths = listOf("README.md", "src/Views/Panel.kt", "test/views/PanelTest.kt")

    @Test
    fun `matches anywhere in the path ignoring case and the direction of the slash`() {
        assertEquals(listOf(1, 2), FileFilter.rows(paths, " VIEWS "))
        assertEquals(listOf(1), FileFilter.rows(paths, "src\\views"))
        assertEquals(listOf(0, 1, 2), FileFilter.rows(paths, ""))
    }

    @Test
    fun `the status only speaks while something is typed`() {
        assertEquals("", FileFilter.status("  ", 3, 3))
        assertEquals("2 of 3 files", FileFilter.status("views", 2, 3))
        assertEquals("No files match.", FileFilter.status("zzz", 0, 3))
    }

    private fun scope(model: PanelModel) =
        panelLayout(model).blocks.filterIsInstance<Block.FileRows>().single().filterScope

    @Test
    fun `the filter is offered from two files on and belongs to one list`() {
        assertNull(scope(PanelFixtures.reviewWhole(1)))
        val whole = PanelFixtures.reviewWhole(2)
        assertNotNull(scope(whole))
        assertEquals(scope(whole), scope(whole.copy(lastOpened = "x")), "abrir un archivo no lo borra")
        assertNotEquals(scope(whole), scope(whole.copy(branch = "review/other")))

        val step = PanelFixtures.reviewStep().copy(files = whole.files)
        assertNotEquals(scope(step), scope(step.copy(position = (step.position ?: 1) + 1)), "otro commit, otra lista")
    }

    @Test
    fun `only a walk carries the magnifier`() {
        fun has(model: PanelModel) = panelLayout(model).collectControls().any { it.id == ControlId.GO_TO_ENTRY }
        assertEquals(true, has(PanelFixtures.reviewWalk()))
        assertEquals(false, has(PanelFixtures.reviewStep()))
        assertEquals(false, has(PanelFixtures.reviewWhole()))
        assertEquals(false, has(PanelFixtures.finishConflict()))
    }
}

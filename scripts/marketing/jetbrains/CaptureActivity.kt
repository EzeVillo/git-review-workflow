package com.ezevillo.gitreview.marketing

import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.application.ModalityState
import com.intellij.openapi.editor.colors.EditorColorsManager
import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.openapi.project.Project
import com.intellij.openapi.startup.StartupActivity
import com.intellij.openapi.wm.ToolWindowManager
import java.awt.Component
import java.awt.Container
import java.awt.Dialog
import java.awt.Point
import java.awt.Rectangle
import java.awt.Window
import java.io.File
import javax.swing.AbstractButton
import javax.swing.JComponent
import javax.swing.JLabel
import javax.swing.JMenu

// Capture harness: it is added only to the container's copy of the plugin.
// It answers where a control or a piece of code is on screen, and never acts on
// the product: capture.cjs uses the real pointer and keyboard.
class CaptureActivity : StartupActivity.DumbAware {
  override fun runActivity(project: Project) {
    ApplicationManager.getApplication().executeOnPooledThread {
      onEdt {
        val scheme = EditorColorsManager.getInstance().globalScheme
        scheme.editorFontSize = 20
        scheme.consoleFontSize = 17
      }
      File("/tmp/jb-ready").writeText("ready")
      var previous = ""
      while (!project.isDisposed) {
        Thread.sleep(40)
        val line = File("/tmp/jb-query").takeIf { it.exists() }?.readText()?.trim() ?: continue
        if (line == previous || line.isEmpty()) continue
        previous = line
        val (id, kind, wanted) = line.split(' ', limit = 3)
        var answer = "none"
        try { onEdt { answer = answer(project, kind, wanted) } } catch (e: Throwable) { answer = "error $e" }
        File("/tmp/jb-answer.part").writeText("$id $answer")
        File("/tmp/jb-answer.part").renameTo(File("/tmp/jb-answer"))
      }
    }
  }

  // Any modality: the wizard and the comment form are modal dialogs.
  private fun onEdt(body: () -> Unit) = ApplicationManager.getApplication().invokeAndWait(body, ModalityState.any())

  private fun answer(project: Project, kind: String, wanted: String): String = when (kind) {
    "control" -> Window.getWindows().filter { it.isShowing }.asReversed().firstNotNullOfOrNull { find(it, wanted) }?.let(::onScreen)
    "code" -> code(project, wanted)
    "dialog" -> Window.getWindows().filterIsInstance<Dialog>().lastOrNull { it.isShowing }?.title
    "tab" -> FileEditorManager.getInstance(project).selectedFiles.firstOrNull()?.name
    "window" -> { ToolWindowManager.getInstance(project).getToolWindow(wanted)?.let { it.show(); "shown" } }
    "hide" -> { ToolWindowManager.getInstance(project).getToolWindow(wanted)?.let { it.hide(); "hidden" } }
    "names" -> buildList { Window.getWindows().filter { it.isShowing }.forEach { names(it, this) } }.joinToString(" | ")
    else -> null
  } ?: "none"

  private fun label(c: Component): List<String> = listOfNotNull(
    (c as? AbstractButton)?.text, (c as? JLabel)?.text, (c as? JComponent)?.toolTipText,
    c.accessibleContext?.accessibleName, c.javaClass.simpleName.takeIf { c is javax.swing.JTextArea },
  ).filter { it.isNotBlank() }

  private fun find(c: Component, wanted: String): Component? {
    if (!c.isShowing) return null
    // The IDE has a File menu and the panel has a File button.
    if (c !is JMenu && c.isEnabled && c.width > 0 && label(c).any { it == wanted }) return c
    return (c as? Container)?.components?.firstNotNullOfOrNull { find(it, wanted) }
  }

  private fun names(c: Component, out: MutableList<String>) {
    if (!c.isShowing) return
    label(c).firstOrNull()?.let { out += "${c.javaClass.simpleName}:${it.take(60)}" }
    (c as? Container)?.components?.forEach { names(it, out) }
  }

  private fun onScreen(c: Component): String {
    val at = c.locationOnScreen
    return Rectangle(at.x, at.y, c.width, c.height).let { "${it.x} ${it.y} ${it.width} ${it.height}" }
  }

  private fun code(project: Project, wanted: String): String? {
    val editor = FileEditorManager.getInstance(project).selectedTextEditor ?: return null
    val from = editor.document.text.indexOf(wanted).takeIf { it >= 0 } ?: return null
    val a = editor.offsetToXY(from)
    val b = editor.offsetToXY(from + wanted.length)
    val origin: Point = editor.contentComponent.locationOnScreen
    return "${origin.x + a.x} ${origin.y + a.y} ${b.x - a.x} ${editor.lineHeight}"
  }
}

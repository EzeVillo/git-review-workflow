package com.ezevillo.gitreview.ui

import com.ezevillo.gitreview.domain.*
import com.intellij.openapi.actionSystem.ActionUpdateThread
import com.intellij.openapi.actionSystem.AnActionEvent
import com.intellij.openapi.actionSystem.CommonShortcuts
import com.intellij.openapi.ide.CopyPasteManager
import com.intellij.openapi.project.DumbAwareAction
import com.intellij.openapi.project.Project
import com.intellij.openapi.ui.DialogWrapper
import java.awt.event.ActionEvent
import javax.swing.*

/** Frozen code context, explicit destination, and a single in-flight save. */
class CommentsComposer(project: Project, captured: CommentCapture?, destinations: List<String>, warning: String? = null, attach: Boolean = false, private val submit: (String, String, CommentScope, List<String>, (String?) -> Unit) -> Unit) : DialogWrapper(project) {
    private val form = CommentForm(captured, destinations, warning, attach) { update() }
    init {
        title = CommentsCopy.add; setOKButtonText(CommentsCopy.submit); init(); update()
        form.text.inputMap.put(KeyStroke.getKeyStroke("control ENTER"), "save-comment")
        // The IDE keeps the paste shortcut for itself and ignores a clipboard without
        // text, so an image never reaches the text area unless this action takes it.
        if (attach) object : DumbAwareAction() {
            override fun getActionUpdateThread() = ActionUpdateThread.EDT
            override fun update(e: AnActionEvent) {
                e.presentation.isEnabled = form.takesImages { CopyPasteManager.getInstance().areDataFlavorsAvailable(it) }
            }
            override fun actionPerformed(e: AnActionEvent) {
                val contents = CopyPasteManager.getInstance().contents ?: return
                form.text.transferHandler.importData(TransferHandler.TransferSupport(form.text, contents))
            }
        }.registerCustomShortcutSet(CommonShortcuts.getPaste(), form.text, disposable)
        form.text.actionMap.put("save-comment", object : AbstractAction() { override fun actionPerformed(e: ActionEvent) { if (isOKActionEnabled) doOKAction() } })
    }
    private fun update() {
        isOKActionEnabled = form.canSave
        cancelAction.isEnabled = !form.busy
        setOKButtonText(if (form.busy) CommentsCopy.saving else CommentsCopy.submit)
    }
    override fun createCenterPanel(): JComponent = form
    override fun getPreferredFocusedComponent(): JComponent = form.text
    override fun doCancelAction() { if (form.canCancel) super.doCancelAction() }
    override fun dispose() { form.cleanup(); super.dispose() }
    override fun doOKAction() {
        if (!form.canSave) return
        setErrorText(null)
        val images = form.images.map { it.path }
        form.save({ kind, text, scope, done -> submit(kind, text, scope, images, done) }) { error ->
            // DialogWrapper.doOKAction checks the disabled OK action and refuses to close.
            if (error == null) close(OK_EXIT_CODE) else setErrorText(error)
        }
    }
}

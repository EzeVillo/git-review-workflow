package com.ezevillo.gitreview.host

import com.intellij.openapi.fileEditor.FileEditorManager
import com.intellij.openapi.project.Project
import com.intellij.openapi.vfs.LocalFileSystem
import com.intellij.openapi.vfs.VfsUtil
import com.intellij.openapi.vfs.VirtualFile
import java.io.File
import com.intellij.openapi.application.ApplicationManager
import com.intellij.openapi.fileEditor.FileDocumentManager

fun openCommentText(project: Project, text: String) {
    val file = com.intellij.testFramework.LightVirtualFile(com.ezevillo.gitreview.domain.CommentsCopy.diff, com.intellij.openapi.fileTypes.PlainTextFileType.INSTANCE, text)
    file.isWritable = false
    FileEditorManager.getInstance(project).openFile(file, true)
}

/** null cannot prove clean and therefore keeps the ownership query. No VFS lookup. */
fun hasUnsavedEditorDocuments(): Boolean? = runCatching {
    val app = ApplicationManager.getApplication()
    var dirty = true
    val read = Runnable { dirty = FileDocumentManager.getInstance().unsavedDocuments.isNotEmpty() }
    if (app.isDispatchThread) read.run() else app.invokeAndWait(read)
    dirty
}.getOrNull()

enum class CommentBufferSave { UNCHANGED, SAVED, FAILED }

/** Called off EDT: VFS resolution here, selective save and verification on EDT. */
fun saveCommentFiles(paths: List<String>): CommentBufferSave {
    check(!ApplicationManager.getApplication().isDispatchThread)
    val files = paths.mapNotNull { refreshAndFind(File(it)) }
    var outcome = CommentBufferSave.UNCHANGED
    ApplicationManager.getApplication().invokeAndWait {
        val manager = FileDocumentManager.getInstance()
        for (file in files) {
            val document = manager.getCachedDocument(file) ?: continue
            if (!manager.isDocumentUnsaved(document)) continue
            try { manager.saveDocument(document) } catch (_: Exception) {
                outcome = CommentBufferSave.FAILED
                break
            }
            if (manager.isDocumentUnsaved(document)) {
                outcome = CommentBufferSave.FAILED
                break
            }
            outcome = CommentBufferSave.SAVED
        }
    }
    return outcome
}

/**
 * The plugin's only door to the VFS, and the reason there is exactly one: resolving a
 * path is two operations wearing one name. `refreshAndFindFileBy*` looks the file up
 * and, when the VFS has never seen it, creates the node and fires the creation event --
 * a mutation of the platform's model, so it needs the write-intent lock and counts as a
 * slow operation. A panel button's ActionListener has neither: it enters through plain
 * Swing, not through an AnAction the platform wraps, so the call died with "Access is
 * allowed from write thread only" and the file never opened.
 *
 * Which files take that branch is not a corner case: the reviewer's draft and their own
 * authoring guide live in the gitdir, the one place no editor indexes, so they are
 * always the node the VFS has to create. The author's walkthrough sits in the working
 * tree and only ever hit the cache, which is why the same line read as fine next to it.
 *
 * So resolution runs off the EDT and the editor opens back on it, with [Bg.async] doing
 * both halves -- the same shape the diff path already used.
 *
 * It also rereads the contents. Finding a path the VFS already knows returns the cached
 * node as it was last read, and every file opened here is written from outside the IDE,
 * by the CLI or an agent, mostly in the gitdir, where nothing tells the VFS to look again.
 */
fun openInEditor(project: Project, path: String, onMissing: () -> Unit = {}) =
    openInEditor(project, File(path), onMissing = onMissing)

fun openInEditor(project: Project, file: File, onMissing: () -> Unit = {}) {
    Bg.async(
        project,
        "git review: opening ${file.name}",
        work = {
            refreshAndFind(file)?.also { vf ->
                VfsUtil.markDirtyAndRefresh(false, false, false, vf)
            }
        },
        then = { vf ->
            if (vf != null && vf.isValid) {
                FileEditorManager.getInstance(project).openFile(vf, true)
            } else {
                onMissing()
            }
        },
    )
}

/**
 * Brings the tabs already open on [paths] up to date with the disk, without opening or
 * focusing any. Off the EDT, and asynchronous so a caller holding a lock never waits for
 * the write action. Files no editor has loaded are left for [openInEditor] to reread.
 */
fun refreshLoadedFiles(paths: List<String>) {
    val manager = FileDocumentManager.getInstance()
    val loaded = paths.mapNotNull { LocalFileSystem.getInstance().findFileByIoFile(File(it)) }
        .filter { manager.getCachedDocument(it) != null }
    if (loaded.isNotEmpty()) VfsUtil.markDirtyAndRefresh(true, false, false, *loaded.toTypedArray())
}

/**
 * Resolves one path, refreshing the VFS when it does not know the file yet.
 *
 * **Never on the EDT** -- see above. Anything that ends in an editor tab goes through
 * [openInEditor]; this is for the callers that need the file as a value (the diff
 * sides), and they already run inside a [Bg.async] `work` block.
 */
fun refreshAndFind(file: File): VirtualFile? =
    LocalFileSystem.getInstance().refreshAndFindFileByIoFile(file)
        ?: LocalFileSystem.getInstance().findFileByIoFile(file)

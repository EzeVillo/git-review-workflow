package com.ezevillo.gitreview.ui

import com.ezevillo.gitreview.domain.*
import java.awt.BorderLayout
import java.awt.Dimension
import java.awt.FlowLayout
import java.awt.GridBagLayout
import java.awt.GridBagConstraints
import java.awt.Image
import java.awt.Insets
import java.awt.datatransfer.DataFlavor
import java.awt.image.BufferedImage
import java.io.File
import java.nio.file.Files
import javax.imageio.ImageIO
import javax.swing.*
import javax.swing.event.DocumentEvent
import javax.swing.event.DocumentListener
import javax.swing.filechooser.FileNameExtensionFilter

class CommentForm(
    private val captured: CommentCapture?, private val destinations: List<String>, warning: String? = null,
    private val attach: Boolean = false, private val pickFiles: (java.awt.Component) -> List<File> = ::chooseImages, private val changed: () -> Unit,
) : JPanel(BorderLayout(8, 8)) {
    val scopes = captured?.scopes ?: listOf(CommentScope.GENERAL)
    val scope = JComboBox(scopes.map { captured?.label(it) ?: CommentsCopy.general }.toTypedArray())
    val destination = JComboBox(destinations.map { if (it == "local") CommentsCopy.localDestination else CommentsCopy.sharedDestination }.toTypedArray()).apply {
        selectedIndex = if (destinations.size == 1) 0 else -1
        isVisible = destinations.size > 1
        renderer = object : DefaultListCellRenderer() {
            override fun getListCellRendererComponent(list: JList<*>?, value: Any?, index: Int, selected: Boolean, focused: Boolean): java.awt.Component =
                super.getListCellRendererComponent(list, value ?: CommentsCopy.destination, index, selected, focused)
        }
        accessibleContext.accessibleName = CommentsCopy.destination
    }
    val text = JTextArea(12, 60).apply { lineWrap = true; wrapStyleWord = true }
    val preview = JTextArea().apply { isEditable = false; lineWrap = true; wrapStyleWord = true }
    val previewPane = JScrollPane(preview).apply { preferredSize = Dimension(560, 88) }
    val textPane = JScrollPane(text).apply { preferredSize = Dimension(560, 240) }
    var busy = false; private set
    val canCancel get() = !busy
    val selectedScope get() = scopes[scope.selectedIndex]
    val canSave get() = !busy && destination.selectedIndex >= 0 && (text.text.isNotBlank() || images.isNotEmpty())
    /** The images to attach, in order: picked files, or pasted ones in a folder of this form. */
    val images = mutableListOf<File>()
    val imageError = JLabel().apply { foreground = javax.swing.UIManager.getColor("Label.errorForeground") ?: java.awt.Color.RED; isVisible = false }
    val imagesPanel = JPanel(FlowLayout(FlowLayout.LEFT, 8, 0)).apply { accessibleContext.accessibleName = CommentsCopy.images }
    val attachButton = JButton(CommentsCopy.attach).apply { addActionListener { if (!busy) addFiles(pickFiles(this@CommentForm)) } }
    private var scratch: File? = null
    init {
        val header = JPanel(GridBagLayout())
        var row = 0
        fun field(component: JComponent) {
            header.add(component, GridBagConstraints().apply {
                gridx = 0; gridy = row++; weightx = 1.0; fill = GridBagConstraints.HORIZONTAL
                anchor = GridBagConstraints.WEST; insets = Insets(0, 0, 8, 0)
            })
        }
        if (warning != null) field(JLabel(warning))
        if (captured?.unversioned == true) field(JTextArea(CommentsCopy.unversioned, 2, 60).apply { isEditable = false; isOpaque = false; lineWrap = true; wrapStyleWord = true })
        field(JLabel(CommentsCopy.scope)); field(scope)
        field(previewPane); field(destination)
        field(JLabel(CommentsCopy.body).apply { labelFor = this@CommentForm.text })
        add(header, BorderLayout.NORTH)
        add(textPane, BorderLayout.CENTER)
        if (attach) {
            add(JPanel(BorderLayout(0, 6)).apply {
                add(JPanel(FlowLayout(FlowLayout.LEFT, 8, 0)).apply { add(attachButton); add(JLabel(CommentsCopy.imageFormats)) }, BorderLayout.NORTH)
                add(imagesPanel, BorderLayout.CENTER)
                add(imageError, BorderLayout.SOUTH)
            }, BorderLayout.SOUTH)
            acceptImages()
        }
        text.document.addDocumentListener(object : DocumentListener {
            override fun insertUpdate(e: DocumentEvent) = changed()
            override fun removeUpdate(e: DocumentEvent) = changed()
            override fun changedUpdate(e: DocumentEvent) = changed()
        })
        destination.addActionListener { changed() }
        scope.addActionListener { updatePreview(); changed() }
        updatePreview()
    }
    private fun updatePreview() {
        previewPane.isVisible = selectedScope == CommentScope.SELECTION
        preview.text = if (previewPane.isVisible) captured?.snippet.orEmpty() else ""
        revalidate(); repaint()
        preview.caretPosition = 0
    }
    /** What the form adds as images: files, or an image that comes without text. */
    fun takesImages(available: (DataFlavor) -> Boolean) = attach && !busy &&
        (available(DataFlavor.javaFileListFlavor) || available(DataFlavor.imageFlavor) && !available(DataFlavor.stringFlavor))
    /** Pasting or dropping an image adds it; text keeps the text area's own handling. */
    private fun acceptImages() {
        val original = text.transferHandler
        text.transferHandler = object : TransferHandler() {
            override fun canImport(support: TransferSupport) = !busy && (support.isDataFlavorSupported(DataFlavor.imageFlavor) ||
                support.isDataFlavorSupported(DataFlavor.javaFileListFlavor)) || original.canImport(support)
            override fun importData(support: TransferSupport): Boolean {
                if (!busy && support.isDataFlavorSupported(DataFlavor.javaFileListFlavor)) {
                    val files = (support.transferable.getTransferData(DataFlavor.javaFileListFlavor) as List<*>).filterIsInstance<File>()
                    if (files.isNotEmpty()) { addFiles(files); return true }
                }
                if (!busy && support.isDataFlavorSupported(DataFlavor.imageFlavor) && !support.isDataFlavorSupported(DataFlavor.stringFlavor)) {
                    (support.transferable.getTransferData(DataFlavor.imageFlavor) as? Image)?.let { addPasted(it); return true }
                }
                return original.importData(support)
            }
            override fun getSourceActions(c: JComponent) = original.getSourceActions(c)
            override fun exportToClipboard(comp: JComponent, clip: java.awt.datatransfer.Clipboard, action: Int) = original.exportToClipboard(comp, clip, action)
        }
    }
    fun addFiles(files: List<File>) {
        var refused: String? = null
        for (file in files) {
            val bytes = try { if (file.length() > CommentImages.MAX_BYTES) null else file.readBytes() } catch (_: Exception) { ByteArray(0) }
            val why = if (bytes == null) CommentsCopy.imageTooLarge else CommentImages.refusal(bytes)
            if (why != null) refused = why else images += file
        }
        showImages(refused)
    }
    /** A pasted image has no file of its own: it becomes a PNG in a folder of this form. */
    fun addPasted(image: Image) {
        val buffered = image as? BufferedImage ?: BufferedImage(image.getWidth(null).coerceAtLeast(1), image.getHeight(null).coerceAtLeast(1), BufferedImage.TYPE_INT_ARGB).also {
            it.createGraphics().apply { drawImage(image, 0, 0, null); dispose() }
        }
        val folder = (scratch ?: Files.createTempDirectory("git-review-image-").toFile().also { scratch = it }).resolve((images.size + 1).toString()).apply { mkdirs() }
        val file = folder.resolve("image.png")
        ImageIO.write(buffered, "png", file)
        addFiles(listOf(file))
    }
    fun removeImage(file: File) { images.remove(file); showImages(null) }
    private fun showImages(error: String?) {
        imagesPanel.removeAll()
        for (file in images) imagesPanel.add(JPanel(BorderLayout(0, 4)).apply {
            val icon = try { ImageIO.read(file)?.let { ImageIcon(it.getScaledInstance(-1, 64, Image.SCALE_SMOOTH)) } } catch (_: Exception) { null }
            add(JLabel(file.name, icon, SwingConstants.CENTER).apply {
                verticalTextPosition = SwingConstants.BOTTOM; horizontalTextPosition = SwingConstants.CENTER; putClientProperty("html.disable", true)
            }, BorderLayout.CENTER)
            add(JButton(CommentsCopy.removeImage).apply { isEnabled = !busy; addActionListener { if (!busy) removeImage(file) } }, BorderLayout.SOUTH)
        })
        imageError.text = error.orEmpty(); imageError.isVisible = error != null
        revalidate(); repaint(); changed()
    }
    /** The pasted images go once the form closes; the CLI keeps its own copy. */
    fun cleanup() { scratch?.deleteRecursively(); scratch = null }
    fun save(submit: (String, String, CommentScope, (String?) -> Unit) -> Unit, completed: (String?) -> Unit) {
        if (!canSave) return
        val kind = destinations[destination.selectedIndex]
        val body = text.text
        val target = selectedScope
        saving(true)
        var settled = false
        val done: (String?) -> Unit = { error ->
            if (!settled) {
                settled = true
                if (error != null) saving(false)
                completed(error)
            }
        }
        try { submit(kind, body, target, done) } catch (error: Exception) { done(error.message ?: CommentsCopy.failed) }
    }
    fun saving(value: Boolean) {
        busy = value
        scope.isEnabled = !value; destination.isEnabled = !value; text.isEditable = !value
        attachButton.isEnabled = !value
        for (card in imagesPanel.components) (card as? JPanel)?.components?.filterIsInstance<JButton>()?.forEach { it.isEnabled = !value }
        changed()
    }
}

/** The file chooser of the form: the four formats the CLI takes. */
fun chooseImages(parent: java.awt.Component): List<File> {
    val chooser = JFileChooser().apply {
        isMultiSelectionEnabled = true; dialogTitle = CommentsCopy.attach
        fileFilter = FileNameExtensionFilter(CommentsCopy.images, *CommentImages.extensions.toTypedArray())
    }
    return if (chooser.showOpenDialog(parent) == JFileChooser.APPROVE_OPTION) chooser.selectedFiles.toList() else emptyList()
}

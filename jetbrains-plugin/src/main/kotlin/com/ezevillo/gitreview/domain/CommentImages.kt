package com.ezevillo.gitreview.domain

/**
 * The images of a comment. The CLI stores each one next to the document, in
 * assets/<sha256>.<ext>, and the Markdown names it with that relative path. The
 * client checks what it sends the same way the CLI will, so that a refusal
 * shows in the form instead of after the save.
 */
object CommentImages {
    const val MAX_BYTES = 5 * 1024 * 1024
    val extensions = listOf("png", "jpg", "jpeg", "gif", "webp")

    /** The format by its signature; SVG stays out because it can carry scripts. */
    fun kind(bytes: ByteArray): String? {
        fun starts(sig: IntArray, at: Int = 0) = bytes.size >= at + sig.size && sig.indices.all { bytes[at + it].toInt() and 0xff == sig[it] }
        fun ascii(text: String, at: Int = 0) = starts(text.map { it.code }.toIntArray(), at)
        return when {
            starts(intArrayOf(0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a)) -> "png"
            starts(intArrayOf(0xff, 0xd8, 0xff)) -> "jpg"
            ascii("GIF87a") || ascii("GIF89a") -> "gif"
            bytes.size >= 12 && ascii("RIFF") && ascii("WEBP", 8) -> "webp"
            else -> null
        }
    }

    /** Why the CLI would refuse these bytes, or null. */
    fun refusal(bytes: ByteArray): String? = when {
        bytes.size > MAX_BYTES -> CommentsCopy.imageTooLarge
        kind(bytes) == null -> CommentsCopy.imageUnsupported
        else -> null
    }

    data class Ref(val alt: String, val name: String)
    private val ref = Regex("""!\[([^\]\n]*)]\(assets/([0-9a-f]{64}\.(?:png|jpg|gif|webp))\)""")

    /** The images that a comment shows, in order and each once. */
    fun refs(body: String): List<Ref> = ref.findAll(body).map { Ref(it.groupValues[1], it.groupValues[2]) }.distinctBy { it.name }.toList()
}

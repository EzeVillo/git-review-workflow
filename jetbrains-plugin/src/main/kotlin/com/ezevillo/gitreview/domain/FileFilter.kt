package com.ezevillo.gitreview.domain

/**
 * El filtro de la lista de archivos del panel (`file_filter:` del canónico): qué
 * filas quedan y qué dice la línea de abajo del campo. La coincidencia es la de
 * [PickerRows], sobre la ruta entera; git escribe las rutas con `/`, así que una
 * pegada desde Windows se busca igual.
 */
object FileFilter {
    fun rows(paths: List<String>, needle: String): List<Int> =
        PickerRows.rows(paths, needle.replace('\\', '/'), freeText = false)

    /** Vacío sin filtro: el encabezado de la lista ya dice cuántos son. */
    fun status(needle: String, shown: Int, total: Int): String = when {
        needle.isBlank() -> ""
        shown == 0 -> UserCopy.FILE_FILTER_NO_MATCH
        else -> UserCopy.FILE_FILTER_COUNT
            .replace("{shown}", shown.toString())
            .replace("{total}", total.toString())
    }
}

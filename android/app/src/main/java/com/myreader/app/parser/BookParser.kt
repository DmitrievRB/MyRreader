package com.myreader.app.parser

import java.io.File

/**
 * Dispatches book parsing across all supported Android formats (`.fb2`, `.fb2.zip`, `.epub`).
 */
object BookParser {

    fun parseFile(
        file: File,
        bookId: Long = 0L,
        mediaOutputDir: File? = null,
    ): ParsedBook {
        return when (FileHasher.detectFormat(file.name)) {
            "epub" -> EpubParser.parseFile(file = file, bookId = bookId, mediaOutputDir = mediaOutputDir)
            "fb2", "fb2.zip" -> Fb2Parser.parseFile(file = file, bookId = bookId, mediaOutputDir = mediaOutputDir)
            else -> throw IllegalArgumentException("Unsupported book format: ${file.name}")
        }
    }
}

package com.myreader.app.parser

import java.io.File

data class TocItem(
    val id: String,
    val title: String,
    val level: Int,
    val chapterIdx: Int,
)

data class FootnoteContent(
    val id: String,
    val title: String,
    val html: String,
    val text: String,
)

data class ParsedChapter(
    val index: Int,
    val id: String,
    val title: String,
    val html: String,
    val plainText: String,
    val charLength: Int,
    val startChar: Int,
    val startPct: Double,
    val endPct: Double,
)

data class AssetInfo(
    val id: String,
    val contentType: String,
    val file: File? = null,
    val width: Int = 0,
    val height: Int = 0,
    val bytes: ByteArray? = null,
)

data class ParsedBook(
    val title: String,
    val author: String,
    val series: String,
    val seriesIndex: Int,
    val lang: String,
    val genres: List<String>,
    val annotation: String,
    val excerpt: String,
    val format: String,
    val coverAsset: AssetInfo?,
    val chapters: List<ParsedChapter>,
    val toc: List<TocItem>,
    val notes: Map<String, FootnoteContent>,
    val assets: Map<String, AssetInfo>,
    val totalChars: Int,
)

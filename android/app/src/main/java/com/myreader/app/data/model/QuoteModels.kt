package com.myreader.app.data.model

import com.myreader.app.data.db.QuoteEntity
import com.myreader.app.data.db.QuoteTagEntity
import kotlinx.serialization.Serializable
import java.util.Locale

object QuoteKind {
    const val QUOTE = "quote"
    const val TAG_ANCHOR = "tag_anchor"
    const val BOOKMARK = "bookmark"

    fun isValid(value: String): Boolean = value == QUOTE || value == TAG_ANCHOR || value == BOOKMARK
}

object QuoteRole {
    const val YELLOW = "yellow"
    const val GREEN = "green"
    const val RED = "red"

    fun isValid(value: String): Boolean = value == YELLOW || value == GREEN || value == RED
}

object QuoteStatus {
    const val INBOX = "inbox"
    const val PROCESSED = "processed"
    const val REPOSITORY = "repository"
    const val ARCHIVE = "archive"

    fun isValid(value: String): Boolean =
        value == INBOX || value == PROCESSED || value == REPOSITORY || value == ARCHIVE
}

object QuoteSyncStatus {
    const val PENDING = "pending"
    const val SYNCED = "synced"
    const val DELETED = "deleted"
}

fun cleanTagDisplay(raw: String): String {
    var s = raw.trim()
    while (s.startsWith("#")) {
        s = s.substring(1)
    }
    s = s.trim()
    if (s.isEmpty()) return ""
    val sb = StringBuilder(s.length)
    var inSpace = false
    for (ch in s) {
        if (ch.isWhitespace()) {
            if (!inSpace) {
                sb.append(' ')
                inSpace = true
            }
        } else {
            inSpace = false
            sb.append(ch)
        }
    }
    return sb.toString().trim()
}

fun normalizeTagName(raw: String): String {
    val cleaned = cleanTagDisplay(raw)
    if (cleaned.isEmpty()) return ""
    return cleaned.lowercase(Locale.ROOT)
}

data class QuoteWithTags(
    val quote: QuoteEntity,
    val tags: List<QuoteTagEntity>,
)

data class CreateQuoteRequest(
    val uuid: String = "",
    val bookId: Long? = null,
    val bookFileMd5: String = "",
    val bookFilename: String = "",
    val bookTitle: String = "",
    val bookAuthor: String = "",
    val kind: String = QuoteKind.QUOTE,
    val role: String = QuoteRole.YELLOW,
    val text: String,
    val contextBefore: String = "",
    val contextAfter: String = "",
    val comment: String = "",
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val textAnchorJson: String = "",
    val progressPercent: Double = 0.0,
    val status: String = QuoteStatus.INBOX,
    val deviceId: String = "android",
    val tags: List<String> = emptyList(),
)

data class UpdateQuoteRequest(
    val id: Long,
    val role: String = "",
    val comment: String = "",
    val status: String = "",
    val tags: List<String> = emptyList(),
)

data class CreateTagAnchorRequest(
    val uuid: String = "",
    val name: String,
    val anchorBookId: Long? = null,
    val anchorBookMd5: String = "",
    val anchorChapterIdx: Int = 0,
    val anchorCharOffset: Int = 0,
    val anchorTextAnchorJson: String = "",
    val anchorExcerpt: String = "",
)

@Serializable
data class QuoteSyncPacket(
    val schemaVersion: Int = 1,
    val entityType: String,
    val entityUuid: String,
    val action: String,
    val deviceId: String = "",
    val timestampMs: Long = 0L,
    val quote: QuoteSyncBody? = null,
    val tag: TagSyncBody? = null,
)

@Serializable
data class QuoteSyncBody(
    val bookFileMd5: String = "",
    val bookFilename: String = "",
    val bookTitle: String = "",
    val bookAuthor: String = "",
    val kind: String = QuoteKind.QUOTE,
    val role: String = "",
    val text: String = "",
    val contextBefore: String = "",
    val contextAfter: String = "",
    val comment: String = "",
    val chapterIdx: Int = 0,
    val charOffset: Int = 0,
    val textAnchorJson: String = "",
    val progressPercent: Double = 0.0,
    val status: String = QuoteStatus.INBOX,
    val tags: List<String> = emptyList(),
    val createdAt: Long = 0L,
    val updatedAt: Long = 0L,
    val deletedAt: Long = 0L,
)

@Serializable
data class TagSyncBody(
    val name: String = "",
    val normalizedName: String = "",
    val isAnchor: Boolean = false,
    val anchorBookMd5: String = "",
    val anchorChapterIdx: Int = 0,
    val anchorCharOffset: Int = 0,
    val anchorTextAnchorJson: String = "",
    val anchorExcerpt: String = "",
    val createdAt: Long = 0L,
    val updatedAt: Long = 0L,
    val deletedAt: Long = 0L,
)

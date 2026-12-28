package com.myreader.app.sync

import com.myreader.app.data.db.BookEntity
import java.io.File
import java.util.Locale

/**
 * Deterministic 3-pass 1-to-1 book reconciliation between local SQLite books and Google Drive files:
 * Pass 1: `drive_file_id` -> Pass 2: `file_md5` -> Pass 3: `filename` (case-insensitive).
 *
 * Parity with Go `internal/gdrive/match.go`.
 */
object BookMatcher {

    enum class MatchKind {
        DRIVE_ID,
        MD5,
        FILENAME,
        FILENAME_CONFLICT,
        LOCAL_ONLY,
        REMOTE_ONLY,
    }

    data class BookMatch(
        val localBookId: Long = 0L,
        val localTitle: String = "",
        val localAuthor: String = "",
        val localFilename: String = "",
        val localMd5: String = "",
        val localDriveFileId: String = "",
        val remoteFile: DriveFile? = null,
        val matchedBy: MatchKind,
        val needsLink: Boolean = false,
        val contentChanged: Boolean = false,
    )

    fun isSupportedDriveBookFile(name: String): Boolean {
        val lower = name.trim().lowercase(Locale.ROOT)
        if (lower.isEmpty() || lower.startsWith(".")) return false
        return lower.endsWith(".fb2.zip") || lower.endsWith(".fb2") || lower.endsWith(".epub")
    }

    fun isAndroidImportableBookFile(name: String): Boolean {
        val lower = name.trim().lowercase(Locale.ROOT)
        if (lower.isEmpty() || lower.startsWith(".")) return false
        return lower.endsWith(".fb2.zip") || lower.endsWith(".fb2") || lower.endsWith(".epub")
    }

    fun reconcileBooks(localBooks: List<BookEntity>, remoteFiles: List<DriveFile>): List<BookMatch> {
        val remoteBooks = remoteFiles.filter { !it.isFolder && !it.trashed && isSupportedDriveBookFile(it.name) }
        val localMatched = BooleanArray(localBooks.size)
        val remoteMatched = BooleanArray(remoteBooks.size)
        val matches = ArrayList<BookMatch>(localBooks.size + remoteBooks.size)

        val remoteById = HashMap<String, Int>(remoteBooks.size)
        val remoteByMd5 = HashMap<String, MutableList<Int>>(remoteBooks.size)
        val remoteByName = HashMap<String, MutableList<Int>>(remoteBooks.size)

        remoteBooks.forEachIndexed { idx, rf ->
            if (rf.id.isNotEmpty()) {
                remoteById[rf.id] = idx
            }
            val md5 = rf.md5Checksum.trim().lowercase(Locale.ROOT)
            if (md5.isNotEmpty()) {
                remoteByMd5.getOrPut(md5) { mutableListOf() }.add(idx)
            }
            val norm = normalizeFilename(rf.name)
            if (norm.isNotEmpty()) {
                remoteByName.getOrPut(norm) { mutableListOf() }.add(idx)
            }
        }

        // Pass 1: drive_file_id
        localBooks.forEachIndexed { li, lb ->
            if (lb.driveFileId.isEmpty()) return@forEachIndexed
            val ri = remoteById[lb.driveFileId] ?: return@forEachIndexed
            if (remoteMatched[ri]) return@forEachIndexed
            val rf = remoteBooks[ri]
            localMatched[li] = true
            remoteMatched[ri] = true
            val changed = lb.fileMd5.isNotEmpty() &&
                rf.md5Checksum.isNotEmpty() &&
                !lb.fileMd5.equals(rf.md5Checksum, ignoreCase = true)
            matches.add(newBookMatch(lb, rf, MatchKind.DRIVE_ID, needsLink = false, changed = changed))
        }

        // Pass 2: file_md5
        localBooks.forEachIndexed { li, lb ->
            if (localMatched[li]) return@forEachIndexed
            val localMd5 = lb.fileMd5.trim().lowercase(Locale.ROOT)
            if (localMd5.isEmpty()) return@forEachIndexed
            val candidates = remoteByMd5[localMd5].orEmpty()
            val picked = pickPreferredRemote(candidates, remoteMatched, remoteBooks, localFilename(lb))
            if (picked < 0) return@forEachIndexed
            val rf = remoteBooks[picked]
            localMatched[li] = true
            remoteMatched[picked] = true
            matches.add(newBookMatch(lb, rf, MatchKind.MD5, needsLink = lb.driveFileId != rf.id, changed = false))
        }

        // Pass 3: filename
        localBooks.forEachIndexed { li, lb ->
            if (localMatched[li]) return@forEachIndexed
            val norm = normalizeFilename(localFilename(lb))
            if (norm.isEmpty()) return@forEachIndexed
            val picked = remoteByName[norm].orEmpty().firstOrNull { !remoteMatched[it] } ?: -1
            if (picked < 0) return@forEachIndexed
            val rf = remoteBooks[picked]
            localMatched[li] = true
            remoteMatched[picked] = true
            if (lb.fileMd5.isNotEmpty() && rf.md5Checksum.isNotEmpty() && !lb.fileMd5.equals(rf.md5Checksum, ignoreCase = true)) {
                matches.add(newBookMatch(lb, rf, MatchKind.FILENAME_CONFLICT, needsLink = false, changed = true))
            } else {
                matches.add(newBookMatch(lb, rf, MatchKind.FILENAME, needsLink = lb.driveFileId != rf.id, changed = false))
            }
        }

        // Remaining local-only
        localBooks.forEachIndexed { li, lb ->
            if (!localMatched[li]) {
                matches.add(newBookMatch(lb, null, MatchKind.LOCAL_ONLY, needsLink = false, changed = false))
            }
        }

        // Remaining remote-only
        remoteBooks.forEachIndexed { ri, rf ->
            if (!remoteMatched[ri]) {
                matches.add(BookMatch(remoteFile = rf, matchedBy = MatchKind.REMOTE_ONLY))
            }
        }

        return matches
    }

    private fun pickPreferredRemote(
        candidates: List<Int>,
        remoteMatched: BooleanArray,
        remoteBooks: List<DriveFile>,
        localName: String,
    ): Int {
        val normLocal = normalizeFilename(localName)
        var firstFree = -1
        for (ri in candidates) {
            if (remoteMatched[ri]) continue
            if (firstFree < 0) firstFree = ri
            if (normLocal.isNotEmpty() && normalizeFilename(remoteBooks[ri].name) == normLocal) {
                return ri
            }
        }
        return firstFree
    }

    private fun newBookMatch(
        lb: BookEntity,
        rf: DriveFile?,
        matchedBy: MatchKind,
        needsLink: Boolean,
        changed: Boolean,
    ): BookMatch {
        return BookMatch(
            localBookId = lb.id,
            localTitle = lb.title,
            localAuthor = lb.author,
            localFilename = localFilename(lb),
            localMd5 = lb.fileMd5.trim().lowercase(Locale.ROOT),
            localDriveFileId = lb.driveFileId,
            remoteFile = rf,
            matchedBy = matchedBy,
            needsLink = needsLink,
            contentChanged = changed,
        )
    }

    fun localFilename(book: BookEntity): String {
        val name = book.filename.trim()
        if (name.isNotEmpty()) return name
        val path = book.filePath.trim()
        if (path.isNotEmpty()) return File(path).name
        return ""
    }

    fun normalizeFilename(name: String): String {
        val trimmed = name.trim()
        if (trimmed.isEmpty()) return ""
        return File(trimmed).name.lowercase(Locale.ROOT)
    }
}

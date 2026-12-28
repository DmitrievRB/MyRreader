package com.myreader.app.sync.transport

import com.myreader.app.sync.DriveApi
import com.myreader.app.sync.DriveApiException
import com.myreader.app.sync.DriveFile
import com.myreader.app.sync.DriveNeedsReconnectException
import com.myreader.app.sync.DriveNotConfiguredException
import com.myreader.app.sync.DriveNotConnectedException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.io.IOException
import java.io.InputStream
import java.util.Locale

/**
 * Adapts [DriveApi] (`gdrive_legacy` full-scope or future `gdrive` drive.file mode)
 * to [SyncTransport], mirroring Go `internal/gdrive/transport.go`.
 *
 * Maintains a thread-safe `path -> provider_id` cache synchronized with an optional
 * [ProviderIdStore] (`remote_state`), resolves duplicate Drive names deterministically
 * (newest `modifiedMs`, tie-break lexicographically by `id`), and updates existing files
 * in place on [put] without creating duplicates.
 */
class GoogleDriveTransport(
    private val drive: DriveApi,
    private val rootIdProvider: () -> String = { drive.status().booksFolderId.ifBlank { "root" } },
    private val providerIdStore: ProviderIdStore? = null,
    override val id: String = LEGACY_TRANSPORT_ID,
    override val displayName: String = "Google Drive",
    private val logger: (String) -> Unit = {},
) : SyncTransport {

    private data class CachedNode(
        val id: String,
        val parentId: String,
        val isDir: Boolean,
    )

    private val cacheMutex = Mutex()
    private val idCache = HashMap<String, CachedNode>()

    override val capabilities: TransportCapabilities = TransportCapabilities(
        contentMd5 = true,
        contentSha256 = false,
        quota = true,
        conditionalWrite = false,
        nativeMove = true,
    )

    private fun effectiveRootId(): String = rootIdProvider().trim().ifEmpty { "root" }

    override suspend fun ping(): TransportQuota = mapErrors {
        drive.getStorageQuota()
    }

    override suspend fun ensureDir(relDir: String) {
        val clean = TransportPath.cleanRelDir(relDir)
        ensureDirId(clean)
    }

    override suspend fun list(relDir: String): List<RemoteFile> {
        val clean = TransportPath.cleanRelDir(relDir)
        val dirId = resolveDirId(clean)
        val children = try {
            mapErrors { drive.listChildren(dirId, onlyFolders = false) }
        } catch (nf: TransportException.NotFound) {
            if (clean.isNotEmpty()) evictPath(clean)
            throw nf
        }

        val selected = selectBestByName(children, clean)
        val out = ArrayList<RemoteFile>(selected.size)
        for (f in selected) {
            val childRel = if (clean.isEmpty()) f.name else "$clean/${f.name}"
            val childClean = runCatching { TransportPath.cleanRelPath(childRel) }.getOrNull() ?: continue
            putCache(childClean, CachedNode(id = f.id, parentId = dirId, isDir = f.isFolder))
            out.add(f.toRemoteFile(childClean))
        }
        return out.sortedBy { TransportPath.pathKey(it.name) }
    }

    override suspend fun stat(relPath: String): RemoteFile {
        val clean = TransportPath.cleanRelPath(relPath)
        val (file, _) = resolveFile(clean)
        return file.toRemoteFile(clean)
    }

    override suspend fun <T> open(relPath: String, reader: suspend (InputStream, RemoteFile) -> T): T {
        val clean = TransportPath.cleanRelPath(relPath)
        val (file, parentId) = resolveFile(clean)
        if (file.isFolder) {
            throw TransportException.NotFound("transport: $clean is a directory")
        }
        return try {
            mapErrors {
                drive.openFileStream(file.id) { stream ->
                    reader(stream, file.toRemoteFile(clean))
                }
            }
        } catch (nf: TransportException.NotFound) {
            evictPath(clean)
            val (fresh, _) = resolveFile(clean)
            if (fresh.id == file.id || fresh.isFolder) throw nf
            mapErrors {
                drive.openFileStream(fresh.id) { stream ->
                    putCache(clean, CachedNode(id = fresh.id, parentId = parentId, isDir = false))
                    reader(stream, fresh.toRemoteFile(clean))
                }
            }
        }
    }

    override suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions,
        bodyProvider: () -> InputStream,
    ): RemoteFile {
        val clean = TransportPath.cleanRelPath(relPath)
        val (parent, base) = TransportPath.splitDirBase(clean)
        val parentId = ensureDirId(parent)
        val mimeType = guessMimeType(base)

        val existing = try {
            resolveChildInParent(parentId, clean, base).first
        } catch (_: TransportException.NotFound) {
            null
        }

        val uploaded = if (existing != null) {
            if (existing.isFolder) {
                throw TransportException.Conflict("transport: $clean is a directory")
            }
            try {
                mapErrors {
                    drive.updateFileStream(existing.id, base, mimeType, size, bodyProvider)
                }
            } catch (_: TransportException.NotFound) {
                evictPath(clean)
                mapErrors {
                    drive.uploadStream(parentId, base, mimeType, size, bodyProvider)
                }
            }
        } else {
            mapErrors {
                drive.uploadStream(parentId, base, mimeType, size, bodyProvider)
            }
        }

        putCache(clean, CachedNode(id = uploaded.id, parentId = parentId, isDir = false))
        return uploaded.toRemoteFile(clean)
    }

    override suspend fun move(srcPath: String, dstPath: String) {
        val srcClean = TransportPath.cleanRelPath(srcPath)
        val dstClean = TransportPath.cleanRelPath(dstPath)

        val (srcFile, srcParentId) = resolveFile(srcClean)
        if (srcFile.isFolder) {
            throw TransportException.InvalidPath("transport: moving directories not supported: $srcClean")
        }

        val (dstParent, dstBase) = TransportPath.splitDirBase(dstClean)
        val dstParentId = ensureDirId(dstParent)

        val dstExisting = try {
            resolveChildInParent(dstParentId, dstClean, dstBase).first
        } catch (_: TransportException.NotFound) {
            null
        }

        if (dstExisting != null && dstExisting.id != srcFile.id) {
            if (dstExisting.isFolder) {
                throw TransportException.Conflict("transport: destination $dstClean is a directory")
            }
            mapErrors { drive.deleteFile(dstExisting.id) }
            evictPath(dstClean)
        }

        val addParent = if (dstParentId != srcParentId) dstParentId else ""
        val removeParent = if (dstParentId != srcParentId) srcParentId else ""
        val moved = mapErrors {
            drive.moveFile(srcFile.id, addParentId = addParent, removeParentId = removeParent, newName = dstBase)
        }

        evictPath(srcClean)
        putCache(dstClean, CachedNode(id = moved.id, parentId = dstParentId, isDir = false))
    }

    override suspend fun delete(relPath: String) {
        val clean = TransportPath.cleanRelPath(relPath)
        val file = try {
            resolveFile(clean).first
        } catch (_: TransportException.NotFound) {
            evictPath(clean)
            return
        }
        try {
            mapErrors { drive.deleteFile(file.id) }
        } catch (_: TransportException.NotFound) {
            // Idempotent delete.
        }
        evictPath(clean)
    }

    private suspend fun resolveDirId(cleanDir: String): String {
        if (cleanDir.isEmpty()) return effectiveRootId()
        getCache(cleanDir)?.let { if (it.isDir) return it.id }

        var parentId = effectiveRootId()
        var cur = ""
        for (seg in cleanDir.split('/')) {
            cur = if (cur.isEmpty()) seg else "$cur/$seg"
            val cached = getCache(cur)
            if (cached != null && cached.isDir) {
                parentId = cached.id
                continue
            }
            val (child, _) = resolveChildInParent(parentId, cur, seg)
            if (!child.isFolder) {
                throw TransportException.InvalidPath("transport: $cur is not a directory")
            }
            parentId = child.id
        }
        return parentId
    }

    private suspend fun ensureDirId(cleanDir: String): String {
        if (cleanDir.isEmpty()) return effectiveRootId()
        var parentId = effectiveRootId()
        var cur = ""
        for (seg in cleanDir.split('/')) {
            cur = if (cur.isEmpty()) seg else "$cur/$seg"
            val cached = getCache(cur)
            if (cached != null && cached.isDir) {
                parentId = cached.id
                continue
            }
            val existing = try {
                resolveChildInParent(parentId, cur, seg).first
            } catch (_: TransportException.NotFound) {
                null
            }
            if (existing != null) {
                if (!existing.isFolder) {
                    throw TransportException.Conflict("transport: $cur is a file")
                }
                parentId = existing.id
                continue
            }
            val created = mapErrors { drive.createFolder(parentId, seg) }
            putCache(cur, CachedNode(id = created.id, parentId = parentId, isDir = true))
            parentId = created.id
        }
        return parentId
    }

    private suspend fun resolveFile(cleanPath: String): Pair<DriveFile, String> {
        val (parent, base) = TransportPath.splitDirBase(cleanPath)
        val parentId = resolveDirId(parent)
        val cached = getCache(cleanPath)
        if (cached != null) {
            try {
                val meta = mapErrors { drive.getFile(cached.id) }
                if (!meta.trashed) {
                    return meta to parentId
                }
            } catch (_: TransportException.NotFound) {
                // Evict stale ID and fall back to listing parent.
            }
            evictPath(cleanPath)
        }
        return resolveChildInParent(parentId, cleanPath, base)
    }

    private suspend fun resolveChildInParent(
        parentId: String,
        cleanPath: String,
        base: String,
    ): Pair<DriveFile, String> {
        val children = mapErrors { drive.listChildren(parentId, onlyFolders = false) }
        val targetKey = TransportPath.pathKey(base)
        val matches = children.filter { !it.trashed && TransportPath.pathKey(it.name) == targetKey }
        if (matches.isEmpty()) {
            throw TransportException.NotFound("transport: not found: $cleanPath")
        }
        val best = pickNewestDriveFile(matches, cleanPath)
        putCache(cleanPath, CachedNode(id = best.id, parentId = parentId, isDir = best.isFolder))
        return best to parentId
    }

    private fun selectBestByName(children: List<DriveFile>, cleanDir: String): List<DriveFile> {
        val groups = LinkedHashMap<String, MutableList<DriveFile>>()
        for (ch in children) {
            if (ch.trashed) continue
            val key = TransportPath.pathKey(ch.name)
            groups.getOrPut(key) { mutableListOf() }.add(ch)
        }
        return groups.values.map { list ->
            val label = if (cleanDir.isEmpty()) list.first().name else "$cleanDir/${list.first().name}"
            pickNewestDriveFile(list, label)
        }
    }

    private fun pickNewestDriveFile(matches: List<DriveFile>, label: String): DriveFile {
        if (matches.size == 1) return matches.first()
        val sorted = matches.sortedWith(
            compareByDescending<DriveFile> { it.modifiedMs }
                .thenBy { it.id }
        )
        val winner = sorted.first()
        logger("GoogleDriveTransport: duplicate name '$label' (${matches.size} files), picked id=${winner.id}")
        return winner
    }

    private suspend fun getCache(cleanPath: String): CachedNode? {
        val key = TransportPath.pathKey(cleanPath)
        cacheMutex.withLock {
            idCache[key]?.let { return it }
        }
        val storedId = providerIdStore?.getProviderId(id, cleanPath)?.takeIf { it.isNotBlank() } ?: return null
        return CachedNode(id = storedId, parentId = "", isDir = false).also { node ->
            cacheMutex.withLock { idCache[key] = node }
        }
    }

    private suspend fun putCache(cleanPath: String, node: CachedNode) {
        val key = TransportPath.pathKey(cleanPath)
        cacheMutex.withLock {
            idCache[key] = node
        }
        providerIdStore?.setProviderId(id, cleanPath, node.id)
    }

    private suspend fun evictPath(cleanPath: String) {
        val key = TransportPath.pathKey(cleanPath)
        cacheMutex.withLock {
            idCache.remove(key)
        }
        providerIdStore?.deleteProviderId(id, cleanPath)
    }

    private fun DriveFile.toRemoteFile(cleanPath: String): RemoteFile = RemoteFile(
        path = cleanPath,
        name = name,
        size = size,
        md5 = md5Checksum.trim().lowercase(Locale.ROOT),
        sha256 = "",
        modTimeMs = modifiedMs,
        etag = "",
        isDir = isFolder,
    )

    private fun guessMimeType(name: String): String {
        val lower = name.lowercase(Locale.ROOT)
        return when {
            lower.endsWith(".json") -> "application/json; charset=utf-8"
            lower.endsWith(".po") -> "text/plain; charset=utf-8"
            lower.endsWith(".txt") -> "text/plain; charset=utf-8"
            else -> "application/octet-stream"
        }
    }

    private suspend fun <T> mapErrors(block: suspend () -> T): T {
        return try {
            block()
        } catch (ce: CancellationException) {
            throw ce
        } catch (te: TransportException) {
            throw te
        } catch (err: DriveNeedsReconnectException) {
            throw TransportException.Unauthorized(err.message ?: "Google Drive: reconnect required", err)
        } catch (err: DriveNotConnectedException) {
            throw TransportException.Unauthorized(err.message ?: "Google Drive: not connected", err)
        } catch (err: DriveNotConfiguredException) {
            throw TransportException.Unauthorized(err.message ?: "Google Drive: not configured", err)
        } catch (err: DriveApiException) {
            throw mapDriveApiException(err)
        } catch (err: IOException) {
            throw TransportException.Offline(err.message ?: "Google Drive: network error", err)
        }
    }

    private fun mapDriveApiException(err: DriveApiException): TransportException {
        val codeLower = err.errorCode.lowercase(Locale.ROOT)
        val msgLower = err.message.lowercase(Locale.ROOT)
        return when {
            err.statusCode == 401 -> TransportException.Unauthorized(err.message, err)
            err.statusCode == 404 -> TransportException.NotFound(err.message, err)
            err.statusCode == 429 -> TransportException.RateLimited(
                retryAfterMs = err.retryAfterMs,
                message = err.message,
                cause = err,
            )
            err.statusCode == 507 ||
                codeLower.contains("storagequotaexceeded") ||
                msgLower.contains("storagequotaexceeded") -> TransportException.QuotaExceeded(err.message, err)
            err.statusCode == 409 || err.statusCode == 412 -> TransportException.Conflict(err.message, err)
            err.statusCode == 403 -> TransportException.Forbidden(err.message, err)
            err.statusCode >= 500 -> TransportException.Offline(err.message, err)
            else -> TransportException.Offline(err.message, err)
        }
    }

    companion object {
        const val PUBLIC_TRANSPORT_ID = "gdrive"
        const val LEGACY_TRANSPORT_ID = "gdrive_legacy"
    }
}

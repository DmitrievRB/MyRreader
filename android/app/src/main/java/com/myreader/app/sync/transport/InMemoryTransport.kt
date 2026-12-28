package com.myreader.app.sync.transport

import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.io.ByteArrayInputStream
import java.io.InputStream
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.atomic.AtomicLong

/**
 * Thread-safe in-memory [SyncTransport] implementation for contract and scenario tests.
 * Supports NFC path keys, case-insensitive lookup, MD5/SHA-256, ETags, conditional writes,
 * atomic overwrite, and quota reporting.
 */
class InMemoryTransport(
    override val id: String = "memory",
    override val displayName: String = "In-Memory",
    private val quotaTotalBytes: Long = 1024L * 1024L * 1024L,
    private val nowMs: () -> Long = System::currentTimeMillis,
) : SyncTransport {

    private data class Entry(
        val path: String,
        val name: String,
        val isDir: Boolean,
        val data: ByteArray = ByteArray(0),
        val md5: String = "",
        val sha256: String = "",
        val etag: String = "",
        val modTimeMs: Long = 0L,
    )

    private val mutex = Mutex()
    private val entries = LinkedHashMap<String, Entry>()
    private val etagSeq = AtomicLong(0L)

    @Volatile
    var beforeOpHook: ((op: String, path: String) -> Unit)? = null

    override val capabilities: TransportCapabilities = TransportCapabilities(
        contentMd5 = true,
        contentSha256 = true,
        quota = true,
        conditionalWrite = true,
        nativeMove = true,
    )

    override suspend fun ping(): TransportQuota {
        beforeOpHook?.invoke("ping", "")
        return mutex.withLock {
            val used = entries.values.filter { !it.isDir }.sumOf { it.data.size.toLong() }
            TransportQuota(usedBytes = used, totalBytes = quotaTotalBytes, known = true)
        }
    }

    override suspend fun ensureDir(relDir: String) {
        val clean = TransportPath.cleanRelDir(relDir)
        beforeOpHook?.invoke("ensureDir", clean)
        if (clean.isEmpty()) return
        mutex.withLock {
            ensureDirLocked(clean)
        }
    }

    override suspend fun list(relDir: String): List<RemoteFile> {
        val clean = TransportPath.cleanRelDir(relDir)
        beforeOpHook?.invoke("list", clean)
        return mutex.withLock {
            if (clean.isNotEmpty()) {
                val dirKey = TransportPath.pathKey(clean)
                val dirEntry = entries[dirKey]
                    ?: throw TransportException.NotFound("transport: directory not found: $clean")
                if (!dirEntry.isDir) {
                    throw TransportException.InvalidPath("transport: not a directory: $clean")
                }
            }
            val dirPrefixKey = if (clean.isEmpty()) "" else TransportPath.pathKey(clean) + "/"
            entries.values
                .filter { entry ->
                    val (parent, _) = TransportPath.splitDirBase(entry.path)
                    val parentKey = TransportPath.pathKey(parent)
                    if (clean.isEmpty()) {
                        parent.isEmpty()
                    } else {
                        parentKey == TransportPath.pathKey(clean) ||
                            (parentKey + "/" == dirPrefixKey && entry.path.isNotEmpty())
                    }
                }
                .map { it.toRemoteFile() }
                .sortedBy { TransportPath.pathKey(it.name) }
        }
    }

    override suspend fun stat(relPath: String): RemoteFile {
        val clean = TransportPath.cleanRelPath(relPath)
        beforeOpHook?.invoke("stat", clean)
        return mutex.withLock {
            val entry = entries[TransportPath.pathKey(clean)]
                ?: throw TransportException.NotFound("transport: not found: $clean")
            entry.toRemoteFile()
        }
    }

    override suspend fun <T> open(relPath: String, reader: suspend (InputStream, RemoteFile) -> T): T {
        val clean = TransportPath.cleanRelPath(relPath)
        beforeOpHook?.invoke("open", clean)
        val (snapshot, meta) = mutex.withLock {
            val entry = entries[TransportPath.pathKey(clean)]
                ?: throw TransportException.NotFound("transport: not found: $clean")
            if (entry.isDir) {
                throw TransportException.NotFound("transport: is a directory: $clean")
            }
            entry.data.copyOf() to entry.toRemoteFile()
        }
        return ByteArrayInputStream(snapshot).use { stream ->
            reader(stream, meta)
        }
    }

    override suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions,
        bodyProvider: () -> InputStream,
    ): RemoteFile {
        val clean = TransportPath.cleanRelPath(relPath)
        beforeOpHook?.invoke("put", clean)
        val bytes = bodyProvider().use { it.readBytes() }
        if (size >= 0L && bytes.size.toLong() != size) {
            throw TransportException.Conflict("transport: size mismatch for $clean (expected $size, got ${bytes.size})")
        }
        return mutex.withLock {
            val key = TransportPath.pathKey(clean)
            val existing = entries[key]
            if (existing != null && existing.isDir) {
                throw TransportException.Conflict("transport: destination is a directory: $clean")
            }
            if (options.ifMatchETag.isNotEmpty()) {
                if (existing == null || existing.etag != options.ifMatchETag) {
                    throw TransportException.Conflict("transport: etag mismatch for $clean")
                }
            }
            val (parent, base) = TransportPath.splitDirBase(clean)
            if (parent.isNotEmpty()) {
                ensureDirLocked(parent)
            }
            val entry = Entry(
                path = clean,
                name = base,
                isDir = false,
                data = bytes,
                md5 = digestHex("MD5", bytes),
                sha256 = digestHex("SHA-256", bytes),
                etag = "mem-${etagSeq.incrementAndGet()}",
                modTimeMs = nowMs(),
            )
            entries[key] = entry
            entry.toRemoteFile()
        }
    }

    override suspend fun move(srcPath: String, dstPath: String) {
        val srcClean = TransportPath.cleanRelPath(srcPath)
        val dstClean = TransportPath.cleanRelPath(dstPath)
        beforeOpHook?.invoke("move", "$srcClean->$dstClean")
        mutex.withLock {
            val srcKey = TransportPath.pathKey(srcClean)
            val src = entries[srcKey]
                ?: throw TransportException.NotFound("transport: source not found: $srcClean")
            if (src.isDir) {
                throw TransportException.InvalidPath("transport: moving directories not supported: $srcClean")
            }
            val dstKey = TransportPath.pathKey(dstClean)
            val dstExisting = entries[dstKey]
            if (dstExisting != null && dstExisting.isDir) {
                throw TransportException.Conflict("transport: destination is a directory: $dstClean")
            }
            val (dstParent, dstBase) = TransportPath.splitDirBase(dstClean)
            if (dstParent.isNotEmpty()) {
                ensureDirLocked(dstParent)
            }
            entries.remove(srcKey)
            entries[dstKey] = src.copy(
                path = dstClean,
                name = dstBase,
                etag = "mem-${etagSeq.incrementAndGet()}",
                modTimeMs = nowMs(),
            )
        }
    }

    override suspend fun delete(relPath: String) {
        val clean = TransportPath.cleanRelPath(relPath)
        beforeOpHook?.invoke("delete", clean)
        mutex.withLock {
            val key = TransportPath.pathKey(clean)
            val entry = entries[key] ?: return@withLock
            if (entry.isDir) {
                val prefix = "$key/"
                entries.keys.filter { it == key || it.startsWith(prefix) }.forEach { entries.remove(it) }
            } else {
                entries.remove(key)
            }
        }
    }

    private fun ensureDirLocked(cleanDir: String) {
        val segments = cleanDir.split('/')
        var cur = ""
        for (seg in segments) {
            cur = if (cur.isEmpty()) seg else "$cur/$seg"
            val key = TransportPath.pathKey(cur)
            val existing = entries[key]
            if (existing != null) {
                if (!existing.isDir) {
                    throw TransportException.Conflict("transport: path exists as file: $cur")
                }
                continue
            }
            entries[key] = Entry(
                path = cur,
                name = seg,
                isDir = true,
                modTimeMs = nowMs(),
            )
        }
    }

    private fun Entry.toRemoteFile(): RemoteFile = RemoteFile(
        path = path,
        name = name,
        size = if (isDir) 0L else data.size.toLong(),
        md5 = md5,
        sha256 = sha256,
        modTimeMs = modTimeMs,
        etag = etag,
        isDir = isDir,
    )

    private fun digestHex(algorithm: String, bytes: ByteArray): String {
        val digest = MessageDigest.getInstance(algorithm).digest(bytes)
        val sb = StringBuilder(digest.size * 2)
        for (b in digest) {
            sb.append(String.format(Locale.ROOT, "%02x", b))
        }
        return sb.toString()
    }
}

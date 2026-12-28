package com.myreader.app.sync.transport

import kotlinx.coroutines.CancellationException
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.InputStream

/**
 * Describes a file or directory inside a [SyncTransport] root.
 */
data class RemoteFile(
    val path: String,
    val name: String,
    val size: Long = 0L,
    val md5: String = "",
    val sha256: String = "",
    val modTimeMs: Long = 0L,
    val etag: String = "",
    val isDir: Boolean = false,
)

/**
 * Describes storage usage and total capacity reported by [SyncTransport.ping].
 */
data class TransportQuota(
    val usedBytes: Long = 0L,
    val totalBytes: Long = 0L,
    val known: Boolean = false,
)

/**
 * Optional feature flags supported by a [SyncTransport] implementation.
 */
data class TransportCapabilities(
    val contentMd5: Boolean = false,
    val contentSha256: Boolean = false,
    val quota: Boolean = false,
    val conditionalWrite: Boolean = false,
    val nativeMove: Boolean = false,
)

/**
 * Optional preconditions for [SyncTransport.put].
 */
data class PutOptions(
    val ifMatchETag: String = "",
)

/**
 * Typed error hierarchy shared across all Android synchronization transports.
 */
sealed class TransportException(
    override val message: String,
    override val cause: Throwable? = null,
) : Exception(message, cause) {
    class NotFound(message: String = "transport: not found", cause: Throwable? = null) :
        TransportException(message, cause)

    class Unauthorized(message: String = "transport: unauthorized", cause: Throwable? = null) :
        TransportException(message, cause)

    class Forbidden(message: String = "transport: forbidden", cause: Throwable? = null) :
        TransportException(message, cause)

    class RateLimited(
        val retryAfterMs: Long? = null,
        message: String = "transport: rate limited",
        cause: Throwable? = null,
    ) : TransportException(message, cause)

    class QuotaExceeded(message: String = "transport: quota exceeded", cause: Throwable? = null) :
        TransportException(message, cause)

    class Offline(message: String = "transport: offline", cause: Throwable? = null) :
        TransportException(message, cause)

    class Conflict(message: String = "transport: conflict", cause: Throwable? = null) :
        TransportException(message, cause)

    class InvalidPath(message: String = "transport: invalid path", cause: Throwable? = null) :
        TransportException(message, cause)
}

/**
 * Persistent mapping from transport-relative path to provider-specific object identifier
 * (e.g. Google Drive fileId backed by Room `remote_state`).
 */
interface ProviderIdStore {
    suspend fun getProviderId(transportId: String, relPath: String): String?
    suspend fun setProviderId(transportId: String, relPath: String, providerId: String)
    suspend fun deleteProviderId(transportId: String, relPath: String)
}

/**
 * Streaming storage transport contract mirrored from Go `internal/sync/transport`.
 * Uses standard `java.io.InputStream` and `bodyProvider` for zero-dependency safe retries.
 */
interface SyncTransport {
    val id: String
    val displayName: String
    val capabilities: TransportCapabilities

    suspend fun ping(): TransportQuota
    suspend fun ensureDir(relDir: String)
    suspend fun list(relDir: String): List<RemoteFile>
    suspend fun stat(relPath: String): RemoteFile
    suspend fun <T> open(relPath: String, reader: suspend (InputStream, RemoteFile) -> T): T
    suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions = PutOptions(),
        bodyProvider: () -> InputStream,
    ): RemoteFile

    suspend fun move(srcPath: String, dstPath: String)
    suspend fun delete(relPath: String)
}

/**
 * Streams [relPath] into a [ByteArray] enforcing a hard [maxBytes] limit.
 */
suspend fun SyncTransport.readAllBytes(relPath: String, maxBytes: Long): Pair<ByteArray, RemoteFile> {
    require(maxBytes >= 0L) { "transport: invalid maxBytes $maxBytes" }
    return open(relPath) { input, meta ->
        val out = ByteArrayOutputStream()
        val buf = ByteArray(16 * 1024)
        var total = 0L
        while (true) {
            val read = input.read(buf)
            if (read < 0) break
            total += read
            if (total > maxBytes) {
                throw IllegalStateException("transport: $relPath exceeds maxBytes ($maxBytes)")
            }
            out.write(buf, 0, read)
        }
        out.toByteArray() to meta
    }
}

/**
 * Uploads an in-memory [ByteArray] safely via a fresh `ByteArrayInputStream` on each attempt.
 */
suspend fun SyncTransport.putBytes(
    relPath: String,
    data: ByteArray,
    options: PutOptions = PutOptions(),
): RemoteFile = put(
    relPath = relPath,
    size = data.size.toLong(),
    options = options,
    bodyProvider = { data.inputStream() },
)

/**
 * Streams a local [File] safely via a fresh `FileInputStream` on each attempt.
 */
suspend fun SyncTransport.putFile(
    relPath: String,
    localFile: File,
    options: PutOptions = PutOptions(),
): RemoteFile = put(
    relPath = relPath,
    size = localFile.length(),
    options = options,
    bodyProvider = { localFile.inputStream() },
)

/**
 * Checks whether [relPath] exists via [SyncTransport.stat], returning `false` on [TransportException.NotFound].
 */
suspend fun SyncTransport.exists(relPath: String): Boolean {
    return try {
        stat(relPath)
        true
    } catch (ce: CancellationException) {
        throw ce
    } catch (_: TransportException.NotFound) {
        false
    }
}

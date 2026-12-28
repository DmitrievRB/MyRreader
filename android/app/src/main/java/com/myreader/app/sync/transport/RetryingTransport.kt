package com.myreader.app.sync.transport

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import java.io.IOException
import java.io.InputStream
import java.security.SecureRandom

/**
 * Retry configuration for [RetryingTransport].
 */
data class RetryPolicy(
    val maxAttempts: Int = 3,
    val baseDelayMs: Long = 250L,
    val maxDelayMs: Long = 5_000L,
    val jitterMs: Long = 150L,
    val sleeper: suspend (Long) -> Unit = { delay(it) },
)

/**
 * Decorates a [SyncTransport] with exponential backoff + jitter for transient failures.
 * On [put], the caller's [bodyProvider] is invoked freshly on every attempt so retries
 * never consume an exhausted [InputStream] or buffer whole books in memory.
 */
class RetryingTransport(
    private val inner: SyncTransport,
    private val policy: RetryPolicy = RetryPolicy(),
) : SyncTransport {
    private val random = SecureRandom()
    private val effectiveMaxAttempts = policy.maxAttempts.coerceAtLeast(1)
    private val effectiveBaseDelayMs = policy.baseDelayMs.coerceAtLeast(1L)
    private val effectiveMaxDelayMs = policy.maxDelayMs.coerceAtLeast(effectiveBaseDelayMs)

    override val id: String get() = inner.id
    override val displayName: String get() = inner.displayName
    override val capabilities: TransportCapabilities get() = inner.capabilities

    override suspend fun ping(): TransportQuota = execute { inner.ping() }

    override suspend fun ensureDir(relDir: String) = execute { inner.ensureDir(relDir) }

    override suspend fun list(relDir: String): List<RemoteFile> = execute { inner.list(relDir) }

    override suspend fun stat(relPath: String): RemoteFile = execute { inner.stat(relPath) }

    override suspend fun <T> open(relPath: String, reader: suspend (InputStream, RemoteFile) -> T): T =
        execute { inner.open(relPath, reader) }

    override suspend fun put(
        relPath: String,
        size: Long,
        options: PutOptions,
        bodyProvider: () -> InputStream,
    ): RemoteFile = execute {
        inner.put(
            relPath = relPath,
            size = size,
            options = options,
            bodyProvider = bodyProvider,
        )
    }

    override suspend fun move(srcPath: String, dstPath: String) = execute {
        inner.move(srcPath, dstPath)
    }

    override suspend fun delete(relPath: String) = execute { inner.delete(relPath) }

    private suspend fun <T> execute(block: suspend () -> T): T {
        var lastError: Throwable? = null
        for (attempt in 1..effectiveMaxAttempts) {
            try {
                return block()
            } catch (ce: CancellationException) {
                throw ce
            } catch (err: Throwable) {
                lastError = err
                if (attempt == effectiveMaxAttempts || !isRetryable(err)) {
                    throw err
                }
                policy.sleeper(computeBackoffMs(attempt, err))
            }
        }
        throw lastError ?: TransportException.Offline("transport: retry attempts exhausted")
    }

    private fun isRetryable(err: Throwable): Boolean = when (err) {
        is TransportException.RateLimited -> true
        is TransportException.Offline -> true
        is TransportException.NotFound,
        is TransportException.Unauthorized,
        is TransportException.Forbidden,
        is TransportException.QuotaExceeded,
        is TransportException.Conflict,
        is TransportException.InvalidPath -> false
        is IOException -> true
        else -> false
    }

    private fun computeBackoffMs(attempt: Int, err: Throwable): Long {
        if (err is TransportException.RateLimited && err.retryAfterMs != null && err.retryAfterMs > 0L) {
            return err.retryAfterMs.coerceAtMost(effectiveMaxDelayMs)
        }
        val shift = (attempt - 1).coerceIn(0, 10)
        val exp = (effectiveBaseDelayMs shl shift).coerceAtMost(effectiveMaxDelayMs)
        val jitter = if (policy.jitterMs > 0L) {
            (random.nextDouble() * policy.jitterMs).toLong()
        } else {
            0L
        }
        return (exp + jitter).coerceAtMost(effectiveMaxDelayMs)
    }
}

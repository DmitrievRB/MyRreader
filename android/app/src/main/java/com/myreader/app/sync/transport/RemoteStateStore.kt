package com.myreader.app.sync.transport

import com.myreader.app.data.db.RemoteStateDao
import com.myreader.app.data.db.RemoteStateEntity
import java.util.Locale

/**
 * Room-backed implementation of [ProviderIdStore] and metadata cache over `remote_state`.
 */
class RemoteStateStore(
    private val dao: RemoteStateDao?,
) : ProviderIdStore {

    override suspend fun getProviderId(transportId: String, relPath: String): String? {
        val d = dao ?: return null
        val clean = cleanOrRaw(relPath)
        return d.get(transportId, clean)?.providerId?.takeIf { it.isNotBlank() }
    }

    override suspend fun setProviderId(transportId: String, relPath: String, providerId: String) {
        val d = dao ?: return
        val clean = cleanOrRaw(relPath)
        if (clean.isEmpty()) return
        val existing = d.get(transportId, clean)
        val nowSec = System.currentTimeMillis() / 1000L
        d.upsert(
            (existing ?: RemoteStateEntity(transportId = transportId, path = clean)).copy(
                providerId = providerId.trim(),
                syncedAt = nowSec,
            )
        )
    }

    override suspend fun deleteProviderId(transportId: String, relPath: String) {
        val d = dao ?: return
        val clean = cleanOrRaw(relPath)
        if (clean.isEmpty()) return
        d.delete(transportId, clean)
    }

    suspend fun get(transportId: String, relPath: String): RemoteStateEntity? {
        val d = dao ?: return null
        return d.get(transportId, cleanOrRaw(relPath))
    }

    suspend fun getByProviderId(transportId: String, providerId: String): RemoteStateEntity? {
        val d = dao ?: return null
        val cleanPid = providerId.trim()
        if (cleanPid.isEmpty()) return null
        return d.getByProviderId(transportId, cleanPid)
    }

    suspend fun upsertRemoteFile(transportId: String, file: RemoteFile, providerIdOverride: String? = null) {
        val d = dao ?: return
        val clean = cleanOrRaw(file.path)
        if (clean.isEmpty()) return
        val existing = d.get(transportId, clean)
        val pid = providerIdOverride?.trim()
            ?.takeIf { it.isNotEmpty() }
            ?: existing?.providerId.orEmpty()
        d.upsert(
            RemoteStateEntity(
                transportId = transportId,
                path = clean,
                etag = file.etag,
                md5 = file.md5.trim().lowercase(Locale.ROOT),
                sha256 = file.sha256.trim().lowercase(Locale.ROOT),
                size = file.size,
                modTime = file.modTimeMs / 1000L,
                providerId = pid,
                syncedAt = System.currentTimeMillis() / 1000L,
            )
        )
    }

    private fun cleanOrRaw(relPath: String): String =
        runCatching { TransportPath.cleanRelPath(relPath) }.getOrElse { relPath.trim().trimStart('/') }
}

package com.myreader.app.lookup

import com.myreader.app.data.db.WordLookupCacheDao
import com.myreader.app.data.db.WordLookupCacheEntity
import com.myreader.app.data.model.WordLookupResult
import com.myreader.app.data.model.WordLookupType

/** Persistence contract for normalized word lookup results. */
interface WordLookupCacheStore {
    suspend fun get(queryNorm: String): WordLookupResult?
    suspend fun save(queryNorm: String, result: WordLookupResult)
}

class RoomWordLookupCacheStore(
    private val dao: WordLookupCacheDao,
) : WordLookupCacheStore {

    override suspend fun get(queryNorm: String): WordLookupResult? {
        val row = dao.getByQueryNorm(queryNorm) ?: return null
        return WordLookupResult(
            query = row.queryNorm,
            title = row.title,
            description = row.description,
            extract = row.extract,
            type = row.pageType.ifBlank { WordLookupType.STANDARD },
            url = row.url,
            source = row.source.ifBlank { WikiLookupClient.SOURCE_RU_WIKIPEDIA },
            cachedAt = row.cachedAt,
            fromCache = true,
        )
    }

    override suspend fun save(queryNorm: String, result: WordLookupResult) {
        dao.upsert(
            WordLookupCacheEntity(
                queryNorm = queryNorm,
                title = result.title,
                description = result.description,
                extract = result.extract,
                pageType = result.type.ifBlank { WordLookupType.STANDARD },
                url = result.url,
                source = result.source.ifBlank { WikiLookupClient.SOURCE_RU_WIKIPEDIA },
                cachedAt = result.cachedAt,
            )
        )
    }
}

package com.myreader.app.data.model

import kotlinx.serialization.Serializable

object WordLookupType {
    const val STANDARD = "standard"
    const val DISAMBIGUATION = "disambiguation"
    const val NOT_FOUND = "not_found"
}

@Serializable
data class WordLookupResult(
    val query: String,
    val title: String = "",
    val description: String = "",
    val extract: String = "",
    val type: String = WordLookupType.STANDARD,
    val url: String = "",
    val source: String = "ru.wikipedia.org",
    val cachedAt: String = "",
    val fromCache: Boolean = false,
)

sealed class WordLookupException(
    message: String,
    cause: Throwable? = null,
) : Exception(message, cause) {
    class EmptyQuery : WordLookupException("Выделенный фрагмент пуст")
    class QueryTooLong(val maxCodePoints: Int = 120) :
        WordLookupException("Запрос длиннее $maxCodePoints символов")
    class NetworkFailure(message: String, cause: Throwable? = null) :
        WordLookupException(message, cause)
}

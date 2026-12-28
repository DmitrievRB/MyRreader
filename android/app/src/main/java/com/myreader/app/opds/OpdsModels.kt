package com.myreader.app.opds

import kotlinx.serialization.Serializable

@Serializable
data class OpdsCatalogConfig(
    val id: String,
    val name: String,
    val url: String,
    val username: String = "",
    val password: String = "",
)

data class OpdsLink(
    val href: String,
    val rel: String,
    val type: String,
    val title: String = "",
)

data class OpdsEntry(
    val id: String,
    val title: String,
    val author: String = "",
    val summary: String = "",
    val navigationHref: String? = null,
    val acquisitionHref: String? = null,
    val acquisitionMime: String = "",
    val coverHref: String? = null,
)

data class OpdsFeed(
    val title: String,
    val searchHref: String? = null,
    val nextHref: String? = null,
    val entries: List<OpdsEntry>,
)

object DefaultOpdsCatalogs {
    val presets: List<OpdsCatalogConfig> = listOf(
        OpdsCatalogConfig(
            id = "flibusta",
            name = "Флибуста",
            url = "https://flibusta.is/opds",
        ),
        OpdsCatalogConfig(
            id = "librusec",
            name = "Либрусек",
            url = "http://lib.rus.ec/opds",
        ),
    )
}

package com.myreader.app.library

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import java.io.File
import java.nio.charset.StandardCharsets
import java.util.Locale

data class CatalogBookMeta(
    val fileName: String,
    val tags: List<String>,
    val descriptionRu: String,
    val catalogTitle: String = "",
    val originalTitle: String = "",
)

@Serializable
internal data class CatalogFileDto(
    @SerialName("Books") val books: List<CatalogBookDto> = emptyList(),
)

@Serializable
internal data class CatalogBookDto(
    @SerialName("FilePath") val filePath: String = "",
    @SerialName("FileName") val fileName: String = "",
    @SerialName("CatalogTitle") val catalogTitle: String = "",
    @SerialName("OriginalTitle") val originalTitle: String = "",
    @SerialName("CatalogGenres") val catalogGenres: List<String> = emptyList(),
    @SerialName("TagsRu") val tagsRu: List<String> = emptyList(),
    @SerialName("SettingToneRu") val settingToneRu: List<String> = emptyList(),
    @SerialName("DescriptionRu") val descriptionRu: String = "",
)

object CatalogMetadataHelper {

    const val CATALOG_FILENAME = "library_catalog.json"

    private val catalogJson = Json {
        ignoreUnknownKeys = true
        isLenient = true
        coerceInputValues = true
    }

    private val fb2GenreRuMap = mapOf(
        "boyar_anime" to "бояръ-аниме",
        "boyar-anime" to "бояръ-аниме",
        "popadancy" to "попаданцы",
        "popadanc" to "попаданцы",
        "network_literature" to "сетевая литература",
        "sf" to "научная фантастика",
        "sf_etc" to "фантастика",
        "sf_fantasy" to "фэнтези",
        "sf_heroic" to "героическая фантастика",
        "sf_action" to "боевая фантастика",
        "sf_space" to "космическая фантастика",
        "sf_litrpg" to "ЛитРПГ",
        "litrpg" to "ЛитРПГ",
        "realrpg" to "РеалРПГ",
        "sf_realrpg" to "РеалРПГ",
        "sf_cyberpunk" to "киберпанк",
        "sf_postapocalyptic" to "постапокалипсис",
        "sf_social" to "социальная фантастика",
        "sf_history" to "альтернативная история",
        "sf_mystic" to "мистика",
        "sf_horror" to "ужасы",
        "sf_humor" to "юмористическая фантастика",
        "sf_detective" to "фантастический детектив",
        "sf_epic" to "эпическая фантастика",
        "sf_fantasy_city" to "городское фэнтези",
        "fairy_tale" to "сказка",
        "detective" to "детектив",
        "det_action" to "боевик",
        "det_classic" to "классический детектив",
        "det_crime" to "криминальный детектив",
        "det_espionage" to "шпионский детектив",
        "det_hard" to "крутой детектив",
        "det_history" to "исторический детектив",
        "det_irony" to "иронический детектив",
        "det_maniac" to "маньяки",
        "det_police" to "полицейский детектив",
        "det_political" to "политический детектив",
        "thriller" to "триллер",
        "adventure" to "приключения",
        "adv_animal" to "о животных",
        "adv_geo" to "путешествия и география",
        "adv_history" to "исторические приключения",
        "adv_indian" to "вестерн",
        "adv_maritime" to "морские приключения",
        "adv_western" to "вестерн",
        "love" to "любовный роман",
        "love_contemporary" to "современный любовный роман",
        "love_detective" to "остросюжетный любовный роман",
        "love_erotica" to "эротика",
        "love_history" to "исторический любовный роман",
        "love_sf" to "любовная фантастика",
        "love_short" to "короткий любовный роман",
        "prose" to "проза",
        "prose_classic" to "классическая проза",
        "prose_contemporary" to "современная проза",
        "prose_counter" to "контркультура",
        "prose_history" to "историческая проза",
        "prose_military" to "военная проза",
        "prose_rus_classic" to "русская классика",
        "prose_su_classics" to "советская классика",
        "humor" to "юмор",
        "humor_anecdote" to "анекдоты",
        "humor_fantasy" to "юмористическое фэнтези",
        "humor_prose" to "юмористическая проза",
        "humor_verse" to "юмористические стихи",
        "poetry" to "поэзия",
        "dramaturgy" to "драматургия",
        "antique" to "античная литература",
        "antique_ant" to "античная литература",
        "antique_east" to "древневосточная литература",
        "antique_european" to "европейская старинная литература",
        "antique_myths" to "мифы и легенды",
        "antique_russian" to "древнерусская литература",
        "child_adv" to "детские приключения",
        "child_det" to "детские остросюжетные",
        "child_education" to "детская образовательная литература",
        "child_prose" to "детская проза",
        "child_sf" to "детская фантастика",
        "child_tale" to "сказки",
        "child_verse" to "детские стихи",
        "children" to "детская литература",
        "sci_biology" to "биология",
        "sci_chem" to "химия",
        "sci_culture" to "культурология",
        "sci_history" to "история",
        "sci_juris" to "юриспруденция",
        "sci_linguistic" to "языкознание",
        "sci_math" to "математика",
        "sci_medicine" to "медицина",
        "sci_philosophy" to "философия",
        "sci_phys" to "физика",
        "sci_politics" to "политика",
        "sci_psychology" to "психология",
        "sci_religion" to "религиоведение",
        "sci_tech" to "технические науки",
        "science" to "научная литература",
        "comp_db" to "базы данных",
        "comp_hard" to "компьютерное железо",
        "comp_osnet" to "ОС и сети",
        "comp_programming" to "программирование",
        "comp_soft" to "программы",
        "comp_www" to "интернет",
        "computers" to "околокомпьютерная литература",
        "ref_dict" to "словари",
        "ref_encyc" to "энциклопедии",
        "ref_guide" to "руководства",
        "ref_ref" to "справочники",
        "reference" to "справочная литература",
        "nonf_biography" to "биографии и мемуары",
        "nonf_criticism" to "критика",
        "nonf_publicism" to "публицистика",
        "nonfiction" to "документальная литература",
        "religion" to "религия",
        "religion_esoterics" to "эзотерика",
        "religion_rel" to "религия",
        "religion_self" to "самосовершенствование",
        "home" to "домоводство",
        "home_cooking" to "кулинария",
        "home_crafts" to "хобби и ремёсла",
        "home_diy" to "сделай сам",
        "home_entertain" to "развлечения",
        "home_garden" to "сад и огород",
        "home_health" to "здоровье",
        "home_pets" to "домашние животные",
        "home_sex" to "эротика и секс",
        "home_sport" to "спорт",
    )

    fun translateGenreRu(raw: String): String {
        val gt = raw.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" ")
        if (gt.isEmpty()) return ""
        val normKey = gt.lowercase(Locale.ROOT).replace('-', '_')
        fb2GenreRuMap[normKey]?.let { return it }
        fb2GenreRuMap[gt.lowercase(Locale.ROOT)]?.let { return it }
        return gt
    }

    fun buildTagsFromFb2Genres(genres: List<String>): List<String> {
        if (genres.isEmpty()) return emptyList()
        val seen = HashSet<String>()
        return buildList {
            for (g in genres) {
                val label = translateGenreRu(g).trim()
                if (label.isNotEmpty() && seen.add(label.lowercase(Locale.ROOT))) {
                    add(label)
                }
            }
        }
    }

    fun serializeTagsJson(tags: List<String>): String {
        val cleaned = tags.map { it.trim() }.filter { it.isNotEmpty() }
        if (cleaned.isEmpty()) return "[]"
        return catalogJson.encodeToString(cleaned)
    }

    fun loadLocalCatalog(booksDir: File): Map<String, CatalogBookMeta> {
        val file = File(booksDir, CATALOG_FILENAME)
        if (!file.exists() || !file.isFile) return emptyMap()
        return runCatching { parseCatalogJson(file.readBytes()) }.getOrDefault(emptyMap())
    }

    fun parseCatalogJson(rawBytes: ByteArray): Map<String, CatalogBookMeta> {
        if (rawBytes.isEmpty()) return emptyMap()
        val offset = if (
            rawBytes.size >= 3 &&
            rawBytes[0] == 0xEF.toByte() &&
            rawBytes[1] == 0xBB.toByte() &&
            rawBytes[2] == 0xBF.toByte()
        ) 3 else 0
        val text = String(rawBytes, offset, rawBytes.size - offset, StandardCharsets.UTF_8).trim()
        if (text.isEmpty()) return emptyMap()

        val root = catalogJson.decodeFromString<CatalogFileDto>(text)
        if (root.books.isEmpty()) return emptyMap()
        val result = LinkedHashMap<String, CatalogBookMeta>(root.books.size)

        for (item in root.books) {
            val fileName = item.fileName.trim().ifEmpty {
                item.filePath.trim().substringAfterLast('\\').substringAfterLast('/')
            }
            if (fileName.isEmpty()) continue

            val seen = HashSet<String>()
            val mergedTags = ArrayList<String>()

            fun addTag(raw: String, translate: Boolean) {
                val cleaned = (if (translate) translateGenreRu(raw) else raw).trim()
                if (cleaned.isEmpty()) return
                if (seen.add(cleaned.lowercase(Locale.ROOT))) {
                    mergedTags.add(cleaned)
                }
            }

            item.catalogGenres.forEach { addTag(it, translate = true) }
            item.tagsRu.forEach { addTag(it, translate = false) }
            item.settingToneRu.forEach { addTag(it, translate = false) }

            result[fileName.lowercase(Locale.ROOT)] = CatalogBookMeta(
                fileName = fileName,
                tags = mergedTags,
                descriptionRu = item.descriptionRu.trim(),
                catalogTitle = item.catalogTitle.trim(),
                originalTitle = item.originalTitle.trim(),
            )
        }
        return result
    }

    private val importStampRegex = Regex("_17\\d{11}(?=\\.(?:fb2(?:\\.zip)?|epub)$)", RegexOption.IGNORE_CASE)

    fun findMetaForBook(
        catalog: Map<String, CatalogBookMeta>,
        filename: String,
        title: String,
    ): CatalogBookMeta? {
        if (catalog.isEmpty()) return null
        val cleanName = filename.trim().lowercase(Locale.ROOT)
        if (cleanName.isNotEmpty()) {
            catalog[cleanName]?.let { return it }
            val stripped = importStampRegex.replace(cleanName, "")
            if (stripped != cleanName) {
                catalog[stripped]?.let { return it }
            }
        }
        val cleanTitle = title.trim().lowercase(Locale.ROOT)
        if (cleanTitle.isNotEmpty()) {
            val titleMatches = catalog.values.filter { meta ->
                (meta.catalogTitle.isNotEmpty() && meta.catalogTitle.lowercase(Locale.ROOT) == cleanTitle) ||
                    (meta.originalTitle.isNotEmpty() && meta.originalTitle.lowercase(Locale.ROOT) == cleanTitle)
            }
            if (titleMatches.size == 1) {
                return titleMatches.first()
            }
        }
        return null
    }
}

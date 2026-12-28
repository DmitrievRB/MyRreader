package com.myreader.app.library

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.nio.charset.StandardCharsets

class CatalogMetadataHelperTest {

    @Test
    fun translateGenreRuCoversStandardAndRussianAliases() {
        assertEquals("фэнтези", CatalogMetadataHelper.translateGenreRu("sf_fantasy"))
        assertEquals("попаданцы", CatalogMetadataHelper.translateGenreRu("popadancy"))
        assertEquals("бояръ-аниме", CatalogMetadataHelper.translateGenreRu("boyar-anime"))
        assertEquals("неизвестный_жанр", CatalogMetadataHelper.translateGenreRu("  неизвестный_жанр  "))
    }

    @Test
    fun parseCatalogJsonHandlesBomAndMergesDeduplicatedTags() {
        val json = """
            {
              "Books": [
                {
                  "FileName": "Hero.fb2.zip",
                  "CatalogGenres": ["sf_fantasy", "popadancy", "фэнтези"],
                  "TagsRu": ["магическая академия", "Попаданцы"],
                  "SettingToneRu": ["бодрый темп"],
                  "DescriptionRu": "  Краткое описание  "
                },
                {
                  "FilePath": "D:\\Books\\FallbackName.fb2",
                  "CatalogGenres": ["det_action"],
                  "TagsRu": [],
                  "SettingToneRu": []
                }
              ]
            }
        """.trimIndent()
        val bom = byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte())
        val parsed = CatalogMetadataHelper.parseCatalogJson(bom + json.toByteArray(StandardCharsets.UTF_8))

        assertEquals(2, parsed.size)
        val hero = parsed["hero.fb2.zip"]
        requireNotNull(hero)
        assertEquals(
            listOf("фэнтези", "попаданцы", "магическая академия", "бодрый темп"),
            hero.tags,
        )
        assertEquals("Краткое описание", hero.descriptionRu)

        val fallback = parsed["fallbackname.fb2"]
        requireNotNull(fallback)
        assertEquals(listOf("боевик"), fallback.tags)
        assertTrue(fallback.descriptionRu.isEmpty())
    }

    @Test
    fun findMetaForBookHandlesTimestampSuffixAndTitleFallback() {
        val json = """
            {
              "Books": [
                {
                  "FileName": "Путь Строителя 2.fb2.zip",
                  "CatalogTitle": "Путь Строителя 2",
                  "OriginalTitle": "Путь Строителя. Книга 2",
                  "CatalogGenres": ["sf_litrpg"],
                  "TagsRu": ["стройка"]
                }
              ]
            }
        """.trimIndent().toByteArray(StandardCharsets.UTF_8)
        val catalog = CatalogMetadataHelper.parseCatalogJson(json)

        val byStamp = CatalogMetadataHelper.findMetaForBook(
            catalog,
            "Путь Строителя 2_1797142485539.fb2.zip",
            "Другое название",
        )
        requireNotNull(byStamp)
        assertEquals(listOf("ЛитРПГ", "стройка"), byStamp.tags)

        val byTitle = CatalogMetadataHelper.findMetaForBook(
            catalog,
            "renamed_book.fb2.zip",
            "Путь Строителя 2",
        )
        requireNotNull(byTitle)
        assertEquals(listOf("ЛитРПГ", "стройка"), byTitle.tags)
    }
}

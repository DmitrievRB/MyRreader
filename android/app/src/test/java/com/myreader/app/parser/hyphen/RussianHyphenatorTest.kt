package com.myreader.app.parser.hyphen

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RussianHyphenatorTest {

    @Test
    fun hyphenatesStandardRussianWordsCorrectly() {
        assertEquals("мо-ло-ко", RussianHyphenator.hyphenateWord("молоко", "-"))
        assertEquals("про-грам-ма", RussianHyphenator.hyphenateWord("грамма".let { "про$it" }, "-"))
        assertEquals("кар-та", RussianHyphenator.hyphenateWord("карта", "-"))
        assertEquals("на-у-ка", RussianHyphenator.hyphenateWord("наука", "-"))
        assertEquals("пе-ре-строй-ка", RussianHyphenator.hyphenateWord("перестройка", "-"))
    }

    @Test
    fun preservesShortWordsAndSoftOrHardSignRules() {
        assertEquals("кни-га", RussianHyphenator.hyphenateWord("книга", "-"))
        assertEquals("дом", RussianHyphenator.hyphenateWord("дом", "-"))
        assertEquals("мир", RussianHyphenator.hyphenateWord("мир", "-"))
        val pod = RussianHyphenator.hyphenateWord("подъезд", "-")
        assertFalse("Must not break before ъ", pod.contains("-ъ"))
    }

    @Test
    fun hyphenateTextStripsExistingSoftHyphensAndPreservesPunctuation() {
        val input = "Ста\u00ADрин\u00ADная кни\u00ADга, 2026 & English!"
        val result = RussianHyphenator.hyphenateText(input, "-")
        assertFalse(result.contains(RussianHyphenator.SOFT_HYPHEN))
        assertTrue(result.contains("2026 & English!"))
        assertTrue(result.contains("-"))
    }
}

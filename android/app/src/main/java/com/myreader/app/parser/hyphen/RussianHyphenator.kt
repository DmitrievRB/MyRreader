package com.myreader.app.parser.hyphen

/**
 * Knuth-Liang hyphenation engine for Russian Cyrillic text,
 * ported 1:1 from desktop `internal/hyphen`.
 */
object RussianHyphenator {

    const val SOFT_HYPHEN: Char = '\u00AD'
    const val SOFT_HYPHEN_ENTITY: String = "&shy;"

    private const val DEFAULT_LEFT_MIN = 2
    private const val DEFAULT_RIGHT_MIN = 2
    private const val TRIE_ALPHA_SIZE = 33 // 0 = '.', 1..32 = 'а'..'я'

    private class TrieNode {
        val children = arrayOfNulls<TrieNode>(TRIE_ALPHA_SIZE)
        var weights: IntArray? = null
    }

    private val root: TrieNode by lazy {
        TrieNode().also { r ->
            for (pat in buildRussianPatterns()) {
                addPattern(r, pat)
            }
        }
    }

    private fun charToIndex(c: Char): Int {
        if (c == '.') return 0
        val norm = if (c == 'ё') 'е' else c
        if (norm in 'а'..'я') {
            return (norm - 'а') + 1
        }
        return -1
    }

    private fun addPattern(rootNode: TrieNode, pat: String) {
        val chars = StringBuilder()
        val weights = mutableListOf<Int>()
        var expectDigit = true

        for (r in pat) {
            if (r in '0'..'9') {
                val w = r - '0'
                if (expectDigit) {
                    weights.add(w)
                    expectDigit = false
                } else if (weights.isNotEmpty()) {
                    weights[weights.lastIndex] = w
                }
                continue
            }
            if (expectDigit) {
                weights.add(0)
            }
            chars.append(r)
            expectDigit = true
        }
        if (expectDigit) {
            weights.add(0)
        }
        if (chars.isEmpty()) return

        var cur = rootNode
        for (i in 0 until chars.length) {
            val idx = charToIndex(chars[i])
            if (idx < 0) return
            var next = cur.children[idx]
            if (next == null) {
                next = TrieNode()
                cur.children[idx] = next
            }
            cur = next
        }
        cur.weights = weights.toIntArray()
    }

    fun breakPositions(word: String): IntArray {
        val n = word.length
        if (n < DEFAULT_LEFT_MIN + DEFAULT_RIGHT_MIN) {
            return IntArray(0)
        }

        val wrapped = IntArray(n + 2)
        val points = IntArray(n + 1)

        wrapped[0] = 0 // '.'
        for (i in 0 until n) {
            val idx = charToIndex(word[i].lowercaseChar())
            if (idx <= 0) {
                return IntArray(0)
            }
            wrapped[i + 1] = idx
        }
        wrapped[n + 1] = 0 // '.'

        val wLen = wrapped.size
        val rootRef = root
        for (i in 0 until wLen) {
            var cur: TrieNode? = rootRef
            for (j in i until wLen) {
                cur = cur?.children?.get(wrapped[j]) ?: break
                val weights = cur.weights
                if (weights != null) {
                    for (k in weights.indices) {
                        val posInWord = i + k - 1
                        if (posInWord in 1 until n && weights[k] > points[posInWord]) {
                            points[posInWord] = weights[k]
                        }
                    }
                }
            }
        }

        val maxPos = n - DEFAULT_RIGHT_MIN
        val breaks = mutableListOf<Int>()
        var lastBreak = 0
        for (pos in DEFAULT_LEFT_MIN..maxPos) {
            if (points[pos] % 2 == 1) {
                if (hasRussianVowel(word, lastBreak, pos) && hasRussianVowel(word, pos, n)) {
                    breaks.add(pos)
                    lastBreak = pos
                }
            }
        }
        return breaks.toIntArray()
    }

    fun hyphenateWord(word: String, marker: String = SOFT_HYPHEN.toString()): String {
        val breaks = breakPositions(word)
        if (breaks.isEmpty()) return word

        val sb = StringBuilder(word.length + breaks.size * marker.length)
        var prev = 0
        for (b in breaks) {
            sb.append(word, prev, b)
            sb.append(marker)
            prev = b
        }
        sb.append(word, prev, word.length)
        return sb.toString()
    }

    fun hyphenateText(text: String, marker: String = SOFT_HYPHEN.toString()): String {
        if (text.isEmpty()) return text
        val clean = if (text.indexOf(SOFT_HYPHEN) >= 0) {
            text.replace(SOFT_HYPHEN.toString(), "")
        } else {
            text
        }

        var sb: StringBuilder? = null
        var copiedUntil = 0
        var wordStart = -1

        for (i in clean.indices) {
            if (isRussianLetter(clean[i])) {
                if (wordStart == -1) {
                    wordStart = i
                }
            } else if (wordStart != -1) {
                val origWord = clean.substring(wordStart, i)
                val hyphWord = hyphenateWord(origWord, marker)
                if (hyphWord != origWord) {
                    val out = sb ?: StringBuilder(clean.length + clean.length / 8).also { sb = it }
                    out.append(clean, copiedUntil, wordStart)
                    out.append(hyphWord)
                    copiedUntil = i
                }
                wordStart = -1
            }
        }

        if (wordStart != -1) {
            val origWord = clean.substring(wordStart)
            val hyphWord = hyphenateWord(origWord, marker)
            if (hyphWord != origWord) {
                val out = sb ?: StringBuilder(clean.length + clean.length / 8).also { sb = it }
                out.append(clean, copiedUntil, wordStart)
                out.append(hyphWord)
                copiedUntil = clean.length
            }
        }

        val result = sb ?: return clean
        if (copiedUntil < clean.length) {
            result.append(clean, copiedUntil, clean.length)
        }
        return result.toString()
    }

    fun hyphenateSoft(text: String): String = hyphenateText(text, SOFT_HYPHEN.toString())

    private fun isRussianLetter(c: Char): Boolean {
        return (c in 'а'..'я') || (c in 'А'..'Я') || c == 'ё' || c == 'Ё'
    }

    private fun hasRussianVowel(s: String, start: Int, end: Int): Boolean {
        for (i in start until end) {
            when (s[i].lowercaseChar()) {
                'а', 'е', 'ё', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я' -> return true
            }
        }
        return false
    }

    private fun buildRussianPatterns(): List<String> {
        val ruVowels = charArrayOf('а', 'е', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я')
        val ruConsonants = charArrayOf(
            'б', 'в', 'г', 'д', 'ж', 'з', 'к', 'л', 'м', 'н',
            'п', 'р', 'с', 'т', 'ф', 'х', 'ц', 'ч', 'ш', 'щ',
        )
        val ruSonorants = setOf('р', 'л', 'м', 'н')
        val ruLiquidNext = setOf('р', 'л', 'в')

        val pats = ArrayList<String>(2600)

        // 1. Never break before ь, ъ, й, or before a consonant bound to ь/ъ.
        pats.add("6ь5")
        pats.add("6ъ5")
        pats.add("6й5")
        for (c in ruConsonants) {
            pats.add("4${c}6ь5")
            pats.add("4${c}6ъ5")
        }

        // 2. Break between two adjacent vowels.
        for (v1 in ruVowels) {
            for (v2 in ruVowels) {
                pats.add("${v1}1${v2}")
            }
        }

        // 3. Open syllable rule before single consonant followed by vowel.
        for (v in ruVowels) {
            for (c in ruConsonants) {
                pats.add("${v}3${c}2")
            }
        }

        // 4. Consonant clusters after a vowel.
        for (v in ruVowels) {
            for (c1 in ruConsonants) {
                for (c2 in ruConsonants) {
                    if (c1 == c2) continue
                    if (c1 in ruSonorants) {
                        pats.add("${v}4${c1}5${c2}")
                    } else {
                        pats.add("${v}4${c1}3${c2}")
                    }
                }
            }
        }

        // 5. Doubled consonants always split between the pair.
        for (c in ruConsonants) {
            pats.add("4${c}5${c}")
        }

        // 6. Multi-consonant suffix/root clusters.
        pats.addAll(
            listOf(
                "4с5тв", "4н5ст", "4в5ст", "4р5ст", "4л5ст",
                "4р5дц", "4л5нц", "4н5тс", "4д5ст", "4т5ст",
                "4ч5к", "4ш5к", "4т5к", "4н5к", "4р5к", "4л5к", "4м5к",
                "4с5к", "4н5н", "4ч5н", "4ш5н",
            )
        )

        // 7. Common Russian prefixes before consonant clusters.
        val consonantPrefixes = listOf(
            ".под", ".над", ".пред", ".раз", ".рас", ".без", ".бес",
            ".воз", ".вос", ".из", ".ис", ".об", ".от",
            ".сверх", ".контр", ".транс", ".меж", ".супер", ".гипер", ".анти", ".пост",
        )
        for (pref in consonantPrefixes) {
            for (c in ruConsonants) {
                pats.add("${pref}5${c}")
            }
        }

        val vowelPrefixes = listOf(".при", ".про", ".пре", ".пере")
        for (pref in vowelPrefixes) {
            for (c1 in ruConsonants) {
                if (c1 in ruSonorants) continue
                for (c2 in ruConsonants) {
                    if (c2 in ruLiquidNext || (c1 == 'с' && (c2 == 'т' || c2 == 'к' || c2 == 'п' || c2 == 'м' || c2 == 'н' || c2 == 'л'))) {
                        pats.add("${pref}5${c1}${c2}")
                    }
                }
            }
        }

        return pats
    }
}

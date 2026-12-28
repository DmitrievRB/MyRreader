package com.myreader.app.parser

import java.io.BufferedReader
import java.io.ByteArrayInputStream
import java.io.FilterReader
import java.io.InputStream
import java.io.InputStreamReader
import java.io.Reader
import java.io.SequenceInputStream
import java.nio.charset.Charset
import java.nio.charset.StandardCharsets

/**
 * Streaming charset detector and XML sanitizer for FB2 files.
 * Handles UTF-16 LE/BE (with/without BOM), UTF-8 BOM, mismatched XML headers,
 * Windows-1251/KOI8-R/KOI8-U/CP866/ISO-8859-5/MacCyrillic, illegal control chars,
 * and common HTML entities.
 */
object Fb2EncodingDetector {

    private const val SAMPLE_SIZE = 64 * 1024
    private val XML_DECL_ENCODING_REGEX =
        Regex("""(?is)(<\?xml\b[^>]*?\bencoding\s*=\s*["'])([^"']+)(["'][^>]*\?>)""")

    fun openXmlReader(input: InputStream): Reader {
        val sample = readUpTo(input, SAMPLE_SIZE)
        val (charset, bomOffset) = detectCharsetAndBomOffset(sample)

        val remainingSample = if (bomOffset < sample.size) {
            ByteArrayInputStream(sample, bomOffset, sample.size - bomOffset)
        } else {
            ByteArrayInputStream(ByteArray(0))
        }
        val combinedStream = SequenceInputStream(remainingSample, input)
        val decodedReader = BufferedReader(InputStreamReader(combinedStream, charset), 32 * 1024)
        return XmlSanitizingReader(decodedReader)
    }

    internal fun detectCharsetAndBomOffset(sample: ByteArray): Pair<Charset, Int> {
        if (sample.isEmpty()) return StandardCharsets.UTF_8 to 0

        // 1. UTF-16 BOM or heuristic
        if (sample.size >= 2 && sample[0] == 0xFF.toByte() && sample[1] == 0xFE.toByte()) {
            return StandardCharsets.UTF_16LE to 2
        }
        if (sample.size >= 2 && sample[0] == 0xFE.toByte() && sample[1] == 0xFF.toByte()) {
            return StandardCharsets.UTF_16BE to 2
        }
        if (looksLikeUtf16LE(sample)) {
            return StandardCharsets.UTF_16LE to 0
        }
        if (looksLikeUtf16BE(sample)) {
            return StandardCharsets.UTF_16BE to 0
        }

        // 2. UTF-8 BOM
        val bomOffset = if (
            sample.size >= 3 &&
            sample[0] == 0xEF.toByte() &&
            sample[1] == 0xBB.toByte() &&
            sample[2] == 0xBF.toByte()
        ) {
            3
        } else {
            0
        }

        val declared = extractDeclaredEncoding(sample, bomOffset).lowercase().trim()
        val validUtf8 = isValidUtf8Sample(sample, bomOffset)

        val charset = if (validUtf8) {
            if (declared.isNotEmpty() && declared != "utf-8" && declared != "utf8" && hasUtf8Cyrillic(sample, bomOffset)) {
                StandardCharsets.UTF_8
            } else if (declared.isEmpty() || declared == "utf-8" || declared == "utf8") {
                StandardCharsets.UTF_8
            } else {
                resolveCharset(declared)
            }
        } else {
            if (declared.isEmpty() || declared == "utf-8" || declared == "utf8") {
                guessSingleByteCyrillicCharset(sample, bomOffset)
            } else {
                resolveCharset(declared)
            }
        }

        return charset to bomOffset
    }

    private fun readUpTo(input: InputStream, maxBytes: Int): ByteArray {
        val buf = ByteArray(maxBytes)
        var total = 0
        while (total < maxBytes) {
            val n = input.read(buf, total, maxBytes - total)
            if (n <= 0) break
            total += n
        }
        return if (total == maxBytes) buf else buf.copyOf(total)
    }

    private fun looksLikeUtf16LE(data: ByteArray): Boolean {
        if (data.size < 10) return false
        return (data[0] == '<'.code.toByte() && data[1] == 0.toByte() && data[2] == '?'.code.toByte() && data[3] == 0.toByte()) ||
            (data[0] == '<'.code.toByte() && data[1] == 0.toByte() && data[2] == 'F'.code.toByte() && data[3] == 0.toByte())
    }

    private fun looksLikeUtf16BE(data: ByteArray): Boolean {
        if (data.size < 10) return false
        return (data[0] == 0.toByte() && data[1] == '<'.code.toByte() && data[2] == 0.toByte() && data[3] == '?'.code.toByte()) ||
            (data[0] == 0.toByte() && data[1] == '<'.code.toByte() && data[2] == 0.toByte() && data[3] == 'F'.code.toByte())
    }

    private fun extractDeclaredEncoding(data: ByteArray, offset: Int): String {
        if (offset >= data.size) return ""
        val headLen = minOf(data.size - offset, 512)
        val head = String(data, offset, headLen, StandardCharsets.ISO_8859_1)
        val match = XML_DECL_ENCODING_REGEX.find(head) ?: return ""
        return match.groupValues.getOrNull(2).orEmpty()
    }

    internal fun isValidUtf8Sample(data: ByteArray, offset: Int): Boolean {
        var i = offset
        val limit = data.size
        while (i < limit) {
            val b0 = data[i].toInt() and 0xFF
            when {
                b0 < 0x80 -> i++
                b0 in 0xC2..0xDF -> {
                    if (i + 1 >= limit) return true // truncated at sample boundary
                    val b1 = data[i + 1].toInt() and 0xFF
                    if (b1 !in 0x80..0xBF) return false
                    i += 2
                }
                b0 in 0xE0..0xEF -> {
                    if (i + 2 >= limit) return true // truncated at sample boundary
                    val b1 = data[i + 1].toInt() and 0xFF
                    val b2 = data[i + 2].toInt() and 0xFF
                    if (b1 !in 0x80..0xBF || b2 !in 0x80..0xBF) return false
                    if (b0 == 0xE0 && b1 < 0xA0) return false
                    if (b0 == 0xED && b1 > 0x9F) return false
                    i += 3
                }
                b0 in 0xF0..0xF4 -> {
                    if (i + 3 >= limit) return true // truncated at sample boundary
                    val b1 = data[i + 1].toInt() and 0xFF
                    val b2 = data[i + 2].toInt() and 0xFF
                    val b3 = data[i + 3].toInt() and 0xFF
                    if (b1 !in 0x80..0xBF || b2 !in 0x80..0xBF || b3 !in 0x80..0xBF) return false
                    if (b0 == 0xF0 && b1 < 0x90) return false
                    if (b0 == 0xF4 && b1 > 0x8F) return false
                    i += 4
                }
                else -> return false
            }
        }
        return true
    }

    private fun hasUtf8Cyrillic(data: ByteArray, offset: Int): Boolean {
        val limit = minOf(data.size, offset + 64 * 1024)
        var i = offset
        while (i + 1 < limit) {
            val b0 = data[i].toInt() and 0xFF
            val b1 = data[i + 1].toInt() and 0xFF
            if ((b0 == 0xD0 && b1 in 0x81..0xBF) || (b0 == 0xD1 && b1 in 0x80..0x91)) {
                return true
            }
            i++
        }
        return false
    }

    private fun guessSingleByteCyrillicCharset(data: ByteArray, offset: Int): Charset {
        val limit = minOf(data.size, offset + 32 * 1024)
        var cp1251Lower = 0
        var koi8Lower = 0
        for (i in offset until limit) {
            val b = data[i].toInt() and 0xFF
            if (b >= 0xE0) {
                cp1251Lower++
            } else if (b in 0xC0..0xDF) {
                koi8Lower++
            }
        }
        return if (koi8Lower > cp1251Lower * 2 && koi8Lower >= 16) {
            resolveCharset("koi8-r")
        } else {
            resolveCharset("windows-1251")
        }
    }

    fun resolveCharset(name: String): Charset {
        val norm = name.lowercase().trim()
        val canonical = when (norm) {
            "", "utf-8", "utf8" -> return StandardCharsets.UTF_8
            "windows-1251", "cp1251", "win-1251", "cp-1251", "x-cp1251", "ansi-1251", "ms-cyrillic" -> "windows-1251"
            "koi8-r", "koi8r", "cskoi8r" -> "KOI8-R"
            "koi8-u", "koi8u" -> "KOI8-U"
            "cp866", "ibm866", "866", "dos-866", "csibm866" -> "IBM866"
            "iso-8859-5", "iso_8859-5", "iso8859-5", "cyrillic", "csisolatincyrillic" -> "ISO-8859-5"
            "x-mac-cyrillic", "mac-cyrillic", "maccyrillic" -> "x-MacCyrillic"
            "windows-1252", "cp1252", "win-1252" -> "windows-1252"
            "iso-8859-1", "iso_8859-1", "latin1" -> "ISO-8859-1"
            "us-ascii", "ascii" -> "US-ASCII"
            else -> norm
        }
        return runCatching { Charset.forName(canonical) }.getOrElse {
            Charset.forName("windows-1251")
        }
    }
}

/**
 * Streaming [Reader] wrapper that:
 * 1) Rewrites `<?xml ... encoding="..." ?>` in the prolog to `utf-8`.
 * 2) Strips illegal XML 1.0 control characters (< 0x20 except \t, \n, \r).
 * 3) Translates common HTML entities (&nbsp;, &mdash;, etc.) to numeric XML entities
 *    and escapes stray bare `&` characters so XmlPullParser won't choke.
 */
class XmlSanitizingReader(input: Reader) : FilterReader(input) {

    private val pending = StringBuilder()
    private var pendingPos = 0
    private var prologProcessed = false
    private var eofReached = false

    override fun read(): Int {
        val one = CharArray(1)
        val n = read(one, 0, 1)
        return if (n == -1) -1 else one[0].code
    }

    override fun read(cbuf: CharArray, off: Int, len: Int): Int {
        if (len == 0) return 0
        if (pendingPos >= pending.length) {
            if (eofReached) return -1
            if (!fillNextChunk()) return -1
        }
        val available = pending.length - pendingPos
        val toCopy = minOf(len, available)
        pending.getChars(pendingPos, pendingPos + toCopy, cbuf, off)
        pendingPos += toCopy
        if (pendingPos >= pending.length) {
            pending.setLength(0)
            pendingPos = 0
        }
        return toCopy
    }

    private fun fillNextChunk(): Boolean {
        pending.setLength(0)
        pendingPos = 0

        if (!prologProcessed) {
            prologProcessed = true
            val headBuf = CharArray(1024)
            var headLen = 0
            while (headLen < headBuf.size) {
                val n = `in`.read(headBuf, headLen, headBuf.size - headLen)
                if (n <= 0) {
                    if (n < 0) eofReached = true
                    break
                }
                headLen += n
            }
            if (headLen == 0) return false
            val headRaw = String(headBuf, 0, headLen)
            val normalizedHead = XML_DECL_ENCODING_REGEX.replace(headRaw) { m ->
                "${m.groupValues[1]}utf-8${m.groupValues[3]}"
            }
            sanitizeAppend(normalizedHead, isFinal = eofReached)
            return pending.isNotEmpty() || !eofReached && fillNextChunk()
        }

        val buf = CharArray(16 * 1024)
        val n = `in`.read(buf, 0, buf.size)
        if (n < 0) {
            eofReached = true
            return false
        }
        sanitizeAppend(String(buf, 0, n), isFinal = false)
        return if (pending.isNotEmpty()) true else fillNextChunk()
    }

    private fun sanitizeAppend(chunk: String, isFinal: Boolean) {
        var i = 0
        val n = chunk.length
        while (i < n) {
            val ch = chunk[i]
            if (ch < ' ' && ch != '\t' && ch != '\n' && ch != '\r') {
                i++
                continue
            }
            if (ch == '&') {
                val semi = chunk.indexOf(';', i + 1)
                if (semi in (i + 2)..(i + 12)) {
                    val entityName = chunk.substring(i + 1, semi)
                    val replacement = translateEntity(entityName)
                    if (replacement != null) {
                        pending.append(replacement)
                        i = semi + 1
                        continue
                    }
                }
                if (semi == -1 && !isFinal && n - i <= 12) {
                    // Could be split across chunk boundary, read up to ';' directly.
                    val rest = readEntityTail(chunk.substring(i))
                    pending.append(rest)
                    return
                }
                pending.append("&amp;")
                i++
                continue
            }
            pending.append(ch)
            i++
        }
    }

    private fun readEntityTail(prefix: String): String {
        val sb = StringBuilder(prefix)
        while (sb.length < 14) {
            val next = `in`.read()
            if (next < 0) {
                eofReached = true
                break
            }
            val c = next.toChar()
            if (c < ' ' && c != '\t' && c != '\n' && c != '\r') continue
            sb.append(c)
            if (c == ';') break
            if (c == '<' || c == '&' || c.isWhitespace()) break
        }
        val text = sb.toString()
        val semi = text.indexOf(';')
        if (semi in 2..12) {
            val entityName = text.substring(1, semi)
            val replacement = translateEntity(entityName)
            if (replacement != null) {
                return replacement + text.substring(semi + 1)
            }
        }
        return "&amp;" + text.substring(1)
    }

    private fun translateEntity(name: String): String? {
        if (name in XML_BUILTIN_ENTITIES) return "&$name;"
        if (name.startsWith("#x", ignoreCase = true)) {
            val hex = name.substring(2)
            if (hex.isNotEmpty() && hex.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }) {
                return "&$name;"
            }
            return null
        }
        if (name.startsWith("#")) {
            val dec = name.substring(1)
            if (dec.isNotEmpty() && dec.all { it in '0'..'9' }) {
                return "&$name;"
            }
            return null
        }
        return HTML_ENTITY_TO_NUMERIC[name]
    }

    companion object {
        private val XML_DECL_ENCODING_REGEX =
            Regex("""(?is)(<\?xml\b[^>]*?\bencoding\s*=\s*["'])([^"']+)(["'][^>]*\?>)""")

        private val XML_BUILTIN_ENTITIES = setOf("amp", "lt", "gt", "quot", "apos")

        private val HTML_ENTITY_TO_NUMERIC = mapOf(
            "nbsp" to "&#160;",
            "mdash" to "&#8212;",
            "ndash" to "&#8211;",
            "laquo" to "&#171;",
            "raquo" to "&#187;",
            "hellip" to "&#8230;",
            "copy" to "&#169;",
            "reg" to "&#174;",
            "trade" to "&#8482;",
            "shy" to "&#173;",
            "deg" to "&#176;",
            "times" to "&#215;",
            "minus" to "&#8722;",
            "bull" to "&#8226;",
            "sect" to "&#167;",
            "prime" to "&#8242;",
            "Prime" to "&#8243;",
            "rsquo" to "&#8217;",
            "lsquo" to "&#8216;",
            "rdquo" to "&#8221;",
            "ldquo" to "&#8220;",
            "bdquo" to "&#8222;",
        )
    }
}

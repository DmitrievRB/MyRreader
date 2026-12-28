package com.myreader.app.parser

import java.nio.charset.Charset
import java.nio.charset.StandardCharsets

internal sealed interface EpubHtmlNode

internal class EpubHtmlElement(
    val tag: String,
    val attrs: MutableList<Pair<String, String>> = mutableListOf(),
    val children: MutableList<EpubHtmlNode> = mutableListOf(),
) : EpubHtmlNode {
    fun attr(name: String): String {
        val target = name.lowercase()
        return attrs.firstOrNull { it.first == target }?.second.orEmpty()
    }

    fun setAttr(name: String, value: String) {
        val target = name.lowercase()
        val idx = attrs.indexOfFirst { it.first == target }
        if (idx >= 0) {
            attrs[idx] = target to value
        } else {
            attrs.add(target to value)
        }
    }
}

internal class EpubHtmlText(var text: String) : EpubHtmlNode

/**
 * Lightweight tolerant XHTML/HTML5 DOM parser and serializer for EPUB chapters and EPUB3 NAV documents.
 * Handles XML prologs, comments, CDATA, self-closing raw-text tags (such as `<title/>`), void HTML tags,
 * unclosed `<p>`/`<li>` elements, and named/numeric HTML entities.
 */
internal object EpubHtml {

    private val VOID_TAGS = setOf(
        "area", "base", "br", "col", "embed", "hr", "img",
        "input", "link", "meta", "param", "source", "track", "wbr",
    )

    private val RAW_TEXT_TAGS = setOf(
        "script", "style", "title", "textarea", "noscript",
    )

    private val IMPLICIT_P_CLOSERS = setOf(
        "p", "div", "section", "article", "main", "aside", "header", "footer", "nav",
        "h1", "h2", "h3", "h4", "h5", "h6",
        "blockquote", "pre", "ul", "ol", "dl", "table", "hr", "figure", "figcaption",
    )

    private val NAMED_ENTITIES = mapOf(
        "amp" to "&",
        "lt" to "<",
        "gt" to ">",
        "quot" to "\"",
        "apos" to "'",
        "nbsp" to "\u00A0",
        "shy" to "\u00AD",
        "mdash" to "\u2014",
        "ndash" to "\u2013",
        "minus" to "\u2212",
        "laquo" to "\u00AB",
        "raquo" to "\u00BB",
        "lsaquo" to "\u2039",
        "rsaquo" to "\u203A",
        "lsquo" to "\u2018",
        "rsquo" to "\u2019",
        "sbquo" to "\u201A",
        "ldquo" to "\u201C",
        "rdquo" to "\u201D",
        "bdquo" to "\u201E",
        "hellip" to "\u2026",
        "bull" to "\u2022",
        "middot" to "\u00B7",
        "copy" to "\u00A9",
        "reg" to "\u00AE",
        "trade" to "\u2122",
        "sect" to "\u00A7",
        "para" to "\u00B6",
        "deg" to "\u00B0",
        "plusmn" to "\u00B1",
        "times" to "\u00D7",
        "divide" to "\u00F7",
        "euro" to "\u20AC",
        "pound" to "\u00A3",
        "yen" to "\u00A5",
        "cent" to "\u00A2",
        "prime" to "\u2032",
        "Prime" to "\u2033",
        "larr" to "\u2190",
        "uarr" to "\u2191",
        "rarr" to "\u2192",
        "darr" to "\u2193",
        "harr" to "\u2194",
        "ensp" to "\u2002",
        "emsp" to "\u2003",
        "thinsp" to "\u2009",
        "zwnj" to "\u200C",
        "zwj" to "\u200D",
        "numero" to "\u2116",
        "frac12" to "\u00BD",
        "frac14" to "\u00BC",
        "frac34" to "\u00BE",
    )

    private val CHARSET_REGEX = Regex("""(?:encoding|charset)\s*=\s*["']?\s*([A-Za-z0-9_.\-]+)""", RegexOption.IGNORE_CASE)

    fun decodeBytes(raw: ByteArray): String {
        if (raw.isEmpty()) return ""
        if (raw.size >= 3 && raw[0] == 0xEF.toByte() && raw[1] == 0xBB.toByte() && raw[2] == 0xBF.toByte()) {
            return String(raw, 3, raw.size - 3, StandardCharsets.UTF_8)
        }
        if (raw.size >= 2 && raw[0] == 0xFF.toByte() && raw[1] == 0xFE.toByte()) {
            return String(raw, 2, raw.size - 2, StandardCharsets.UTF_16LE)
        }
        if (raw.size >= 2 && raw[0] == 0xFE.toByte() && raw[1] == 0xFF.toByte()) {
            return String(raw, 2, raw.size - 2, StandardCharsets.UTF_16BE)
        }
        val probeLen = minOf(raw.size, 1024)
        val probe = String(raw, 0, probeLen, StandardCharsets.ISO_8859_1)
        val declared = CHARSET_REGEX.find(probe)?.groupValues?.getOrNull(1)?.trim()
        val charset = if (!declared.isNullOrEmpty()) {
            runCatching { Charset.forName(declared) }.getOrDefault(StandardCharsets.UTF_8)
        } else {
            StandardCharsets.UTF_8
        }
        return String(raw, charset)
    }

    fun parse(raw: ByteArray): EpubHtmlElement {
        return parse(decodeBytes(raw))
    }

    fun parse(html: String): EpubHtmlElement {
        val root = EpubHtmlElement("#document")
        val stack = ArrayList<EpubHtmlElement>(16)
        stack.add(root)

        val len = html.length
        var i = 0

        fun current(): EpubHtmlElement = stack.last()

        fun appendText(rawText: String) {
            if (rawText.isEmpty()) return
            val decoded = decodeEntities(rawText)
            if (decoded.isEmpty()) return
            val children = current().children
            val prev = children.lastOrNull()
            if (prev is EpubHtmlText) {
                prev.text += decoded
            } else {
                children.add(EpubHtmlText(decoded))
            }
        }

        fun closeTag(name: String) {
            for (idx in stack.lastIndex downTo 1) {
                if (stack[idx].tag == name) {
                    while (stack.lastIndex >= idx) {
                        stack.removeAt(stack.lastIndex)
                    }
                    return
                }
            }
        }

        while (i < len) {
            val lt = html.indexOf('<', i)
            if (lt < 0) {
                appendText(html.substring(i))
                break
            }
            if (lt > i) {
                appendText(html.substring(i, lt))
            }

            if (lt + 1 >= len) {
                appendText("<")
                break
            }

            // Comment <!-- ... -->
            if (html.startsWith("<!--", lt)) {
                val end = html.indexOf("-->", lt + 4)
                i = if (end >= 0) end + 3 else len
                continue
            }

            // CDATA <![CDATA[ ... ]]>
            if (html.startsWith("<![CDATA[", lt, ignoreCase = true)) {
                val end = html.indexOf("]]>", lt + 9)
                if (end >= 0) {
                    val content = html.substring(lt + 9, end)
                    if (content.isNotEmpty()) {
                        val children = current().children
                        val prev = children.lastOrNull()
                        if (prev is EpubHtmlText) {
                            prev.text += content
                        } else {
                            children.add(EpubHtmlText(content))
                        }
                    }
                    i = end + 3
                } else {
                    i = len
                }
                continue
            }

            // Processing instruction <? ... ?>
            if (html[lt + 1] == '?') {
                val end = html.indexOf("?>", lt + 2)
                i = if (end >= 0) end + 2 else len
                continue
            }

            // Declaration <!DOCTYPE ...> etc.
            if (html[lt + 1] == '!') {
                i = skipDeclaration(html, lt + 2)
                continue
            }

            // Closing tag </tag>
            if (html[lt + 1] == '/') {
                val gt = findTagClose(html, lt + 2)
                if (gt < 0) {
                    appendText(html.substring(lt))
                    break
                }
                val rawName = html.substring(lt + 2, gt).trim()
                val tagName = normalizeTagName(rawName)
                if (tagName.isNotEmpty()) {
                    closeTag(tagName)
                }
                i = gt + 1
                continue
            }

            // Start tag must begin with ASCII letter
            val firstChar = html[lt + 1]
            if (!firstChar.isLetter()) {
                appendText("<")
                i = lt + 1
                continue
            }

            val gt = findTagClose(html, lt + 1)
            if (gt < 0) {
                appendText(html.substring(lt))
                break
            }

            val (tagName, attrs, selfClosing) = parseStartTag(html, lt + 1, gt)
            i = gt + 1
            if (tagName.isEmpty()) continue

            if (tagName in IMPLICIT_P_CLOSERS && current().tag == "p") {
                closeTag("p")
            } else if (tagName == "li" && current().tag == "li") {
                closeTag("li")
            }

            val elem = EpubHtmlElement(tagName, attrs)
            current().children.add(elem)

            val isVoid = tagName in VOID_TAGS
            if (!selfClosing && !isVoid) {
                if (tagName in RAW_TEXT_TAGS) {
                    val closeIdx = findClosingRawTag(html, i, tagName)
                    if (closeIdx != null) {
                        val rawContent = html.substring(i, closeIdx.first)
                        if (rawContent.isNotEmpty()) {
                            elem.children.add(EpubHtmlText(rawContent))
                        }
                        i = closeIdx.second
                    } else {
                        val rest = html.substring(i)
                        if (rest.isNotEmpty()) {
                            elem.children.add(EpubHtmlText(rest))
                        }
                        i = len
                    }
                } else {
                    stack.add(elem)
                }
            }
        }

        return root
    }

    fun findElement(node: EpubHtmlNode, tag: String): EpubHtmlElement? {
        if (node is EpubHtmlElement) {
            if (node.tag == tag) return node
            for (c in node.children) {
                findElement(c, tag)?.let { return it }
            }
        }
        return null
    }

    fun findAllElements(node: EpubHtmlNode, tag: String, out: MutableList<EpubHtmlElement> = mutableListOf()): List<EpubHtmlElement> {
        if (node is EpubHtmlElement) {
            if (node.tag == tag) out.add(node)
            for (c in node.children) {
                findAllElements(c, tag, out)
            }
        }
        return out
    }

    fun plainText(node: EpubHtmlNode): String {
        val sb = StringBuilder()
        appendPlainText(node, sb)
        return sb.toString()
    }

    private fun appendPlainText(node: EpubHtmlNode, sb: StringBuilder) {
        when (node) {
            is EpubHtmlText -> {
                for (ch in node.text) {
                    if (ch != '\u00AD') sb.append(ch)
                }
            }
            is EpubHtmlElement -> {
                for (c in node.children) {
                    appendPlainText(c, sb)
                }
            }
        }
    }

    fun renderHtml(node: EpubHtmlNode, sb: StringBuilder = StringBuilder()): String {
        when (node) {
            is EpubHtmlText -> appendEscapedWithSoftHyphens(node.text, sb)
            is EpubHtmlElement -> {
                if (node.tag == "#document") {
                    for (c in node.children) renderHtml(c, sb)
                    return sb.toString()
                }
                sb.append('<').append(node.tag)
                for ((k, v) in node.attrs) {
                    sb.append(' ').append(k).append("=\"")
                    appendEscapedAttr(v, sb)
                    sb.append('"')
                }
                if (node.tag in VOID_TAGS && node.children.isEmpty()) {
                    sb.append("/>")
                } else {
                    sb.append('>')
                    for (c in node.children) {
                        renderHtml(c, sb)
                    }
                    sb.append("</").append(node.tag).append('>')
                }
            }
        }
        return sb.toString()
    }

    fun decodeEntities(input: String): String {
        if (input.indexOf('&') < 0) return input
        val sb = StringBuilder(input.length)
        var i = 0
        val len = input.length
        while (i < len) {
            val amp = input.indexOf('&', i)
            if (amp < 0) {
                sb.append(input, i, len)
                break
            }
            sb.append(input, i, amp)
            val semi = input.indexOf(';', amp + 1)
            if (semi < 0 || semi - amp > 16) {
                sb.append('&')
                i = amp + 1
                continue
            }
            val body = input.substring(amp + 1, semi)
            val decoded = resolveEntity(body)
            if (decoded != null) {
                sb.append(decoded)
                i = semi + 1
            } else {
                sb.append('&')
                i = amp + 1
            }
        }
        return sb.toString()
    }

    private fun resolveEntity(body: String): String? {
        if (body.isEmpty()) return null
        if (body[0] == '#') {
            if (body.length < 2) return null
            val cp = if (body[1] == 'x' || body[1] == 'X') {
                body.substring(2).toIntOrNull(16)
            } else {
                body.substring(1).toIntOrNull(10)
            } ?: return null
            if (cp <= 0 || cp > 0x10FFFF) return null
            return String(Character.toChars(cp))
        }
        return NAMED_ENTITIES[body] ?: NAMED_ENTITIES[body.lowercase()]
    }

    private fun skipDeclaration(html: String, start: Int): Int {
        var i = start
        var bracketDepth = 0
        var quote = '\u0000'
        val len = html.length
        while (i < len) {
            val ch = html[i]
            if (quote != '\u0000') {
                if (ch == quote) quote = '\u0000'
            } else {
                when (ch) {
                    '"', '\'' -> quote = ch
                    '[' -> bracketDepth++
                    ']' -> if (bracketDepth > 0) bracketDepth--
                    '>' -> if (bracketDepth == 0) return i + 1
                }
            }
            i++
        }
        return len
    }

    private fun findTagClose(html: String, start: Int): Int {
        var i = start
        var quote = '\u0000'
        val len = html.length
        while (i < len) {
            val ch = html[i]
            if (quote != '\u0000') {
                if (ch == quote) quote = '\u0000'
            } else {
                when (ch) {
                    '"', '\'' -> quote = ch
                    '>' -> return i
                }
            }
            i++
        }
        return -1
    }

    private fun findClosingRawTag(html: String, start: Int, tagName: String): Pair<Int, Int>? {
        val len = html.length
        var idx = start
        while (idx < len) {
            val open = html.indexOf("</", idx)
            if (open < 0) return null
            val nameStart = open + 2
            var p = nameStart
            while (p < len && (html[p].isLetterOrDigit() || html[p] == ':' || html[p] == '-' || html[p] == '_')) {
                p++
            }
            val candidate = html.substring(nameStart, p)
            if (normalizeTagName(candidate) == tagName) {
                while (p < len && html[p].isWhitespace()) p++
                if (p < len && html[p] == '>') {
                    return open to (p + 1)
                }
            }
            idx = open + 2
        }
        return null
    }

    private fun parseStartTag(html: String, start: Int, gt: Int): Triple<String, MutableList<Pair<String, String>>, Boolean> {
        var end = gt
        var selfClosing = false
        var back = gt - 1
        while (back >= start && html[back].isWhitespace()) back--
        if (back >= start && html[back] == '/') {
            selfClosing = true
            end = back
        }

        var i = start
        while (i < end && html[i].isWhitespace()) i++
        val nameStart = i
        while (i < end && !html[i].isWhitespace() && html[i] != '/') i++
        val tagName = normalizeTagName(html.substring(nameStart, i))
        val attrs = mutableListOf<Pair<String, String>>()

        while (i < end) {
            while (i < end && (html[i].isWhitespace() || html[i] == '/')) i++
            if (i >= end) break
            val attrStart = i
            while (i < end && !html[i].isWhitespace() && html[i] != '=' && html[i] != '/') i++
            val attrName = html.substring(attrStart, i).lowercase()
            while (i < end && html[i].isWhitespace()) i++

            var attrVal = ""
            if (i < end && html[i] == '=') {
                i++
                while (i < end && html[i].isWhitespace()) i++
                if (i < end) {
                    val q = html[i]
                    if (q == '"' || q == '\'') {
                        i++
                        val valStart = i
                        val closeQ = html.indexOf(q, i)
                        if (closeQ in valStart until end) {
                            attrVal = decodeEntities(html.substring(valStart, closeQ))
                            i = closeQ + 1
                        } else {
                            attrVal = decodeEntities(html.substring(valStart, end))
                            i = end
                        }
                    } else {
                        val valStart = i
                        while (i < end && !html[i].isWhitespace()) i++
                        attrVal = decodeEntities(html.substring(valStart, i))
                    }
                }
            }
            if (attrName.isNotEmpty()) {
                attrs.add(attrName to attrVal)
            }
        }
        return Triple(tagName, attrs, selfClosing)
    }

    private fun normalizeTagName(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        val token = trimmed.split(Regex("\\s+"), limit = 2)[0]
        val colon = token.indexOf(':')
        val local = if (colon >= 0 && colon < token.lastIndex) token.substring(colon + 1) else token
        return local.lowercase()
    }

    private fun appendEscapedWithSoftHyphens(text: String, sb: StringBuilder) {
        for (ch in text) {
            when (ch) {
                '\u00AD' -> sb.append("&shy;")
                '&' -> sb.append("&amp;")
                '<' -> sb.append("&lt;")
                '>' -> sb.append("&gt;")
                '"' -> sb.append("&quot;")
                '\'' -> sb.append("&#39;")
                else -> sb.append(ch)
            }
        }
    }

    private fun appendEscapedAttr(value: String, sb: StringBuilder) {
        for (ch in value) {
            when (ch) {
                '&' -> sb.append("&amp;")
                '<' -> sb.append("&lt;")
                '>' -> sb.append("&gt;")
                '"' -> sb.append("&quot;")
                '\'' -> sb.append("&#39;")
                else -> sb.append(ch)
            }
        }
    }
}

package com.elyon.core.clip

import java.io.ByteArrayOutputStream

/**
 * Assainissement du HTML par liste blanche, portage octet pour octet de
 * elyon-desktop/internal/clipboard/sanitize.go : la sortie est reconstruite
 * (jamais simplement filtree), idempotente, avec les memes balises, attributs
 * et limites. Applique a la reception (le PC assainit aussi a l'emission).
 */
object HtmlSanitizer {
    const val MAX_HTML_BYTES = 1 shl 20
    private const val MAX_OPEN_TAGS = 64
    private const val MAX_TAG_LEN = 4096
    private const val MAX_ATTRS = 32
    private const val MAX_HREF_LEN = 2048

    private val allowedTags = setOf(
        "p", "br", "div", "span", "b", "strong", "i", "em", "u", "s", "strike",
        "sub", "sup", "ul", "ol", "li", "blockquote", "pre", "code",
        "h1", "h2", "h3", "h4", "h5", "h6", "hr", "a",
        "table", "thead", "tbody", "tfoot", "tr", "th", "td", "caption",
    )
    private val voidTags = setOf("br", "hr")
    private val dropWithContent = setOf(
        "script", "style", "iframe", "frame", "frameset", "object", "embed",
        "applet", "noscript", "template", "svg", "math", "title", "head",
        "textarea", "select", "xmp", "noembed", "noframes", "audio", "video", "canvas",
    )
    private val rawTextTags = setOf("script", "style", "textarea", "title", "xmp", "noembed", "noframes", "iframe")

    class TooLargeException : IllegalArgumentException("clipboard: HTML trop volumineux")

    fun sanitize(html: String): String = String(sanitize(html.toByteArray(Charsets.UTF_8)), Charsets.UTF_8)

    fun sanitize(input: ByteArray): ByteArray {
        if (input.size > MAX_HTML_BYTES) throw TooLargeException()
        // Equivalent de strings.ToValidUTF8(s, "�").
        val s = toValidUtf8(input)
        val lower = asciiLower(s)
        val n = s.size
        val idx = NextIndex(s)
        val out = ByteArrayOutputStream(n)
        val stack = ArrayList<String>()
        var i = 0
        while (i < n) {
            if (s[i] != '<'.code.toByte()) {
                var end = indexOf(s, '<'.code.toByte(), i)
                if (end < 0) end = n
                writeText(out, s, i, end)
                i = end
                continue
            }
            when {
                startsWith(s, i, "<!--") -> {
                    val k = indexOf(s, "-->", i + 4)
                    i = if (k < 0) n else k + 3
                }
                i + 1 < n && (s[i + 1] == '!'.code.toByte() || s[i + 1] == '?'.code.toByte()) -> {
                    val k = idx.gt(i, n)
                    i = if (k < 0) n else k + 1
                }
                i + 2 < n && s[i + 1] == '/'.code.toByte() && isAlpha(s[i + 2]) -> {
                    val t = parseTag(s, lower, i + 2, idx)
                    if (t == null) {
                        write(out, "&lt;")
                        i++
                    } else {
                        i = t.next
                        if (t.name in allowedTags && t.name !in voidTags) {
                            for (k in stack.indices.reversed()) {
                                if (stack[k] == t.name) {
                                    while (stack.size > k) write(out, "</" + stack.removeAt(stack.size - 1) + ">")
                                    break
                                }
                            }
                        }
                    }
                }
                i + 1 < n && isAlpha(s[i + 1]) -> {
                    val t = parseTag(s, lower, i + 1, idx)
                    if (t == null) {
                        write(out, "&lt;")
                        i++
                    } else {
                        i = t.next
                        when {
                            t.name in dropWithContent -> i = skipElement(lower, t.name, i)
                            t.name in allowedTags && (t.name in voidTags || stack.size < MAX_OPEN_TAGS) -> {
                                writeStartTag(out, t.name, t.attrs)
                                if (t.name !in voidTags) stack.add(t.name)
                            }
                        }
                    }
                }
                else -> {
                    write(out, "&lt;")
                    i++
                }
            }
        }
        while (stack.isNotEmpty()) write(out, "</" + stack.removeAt(stack.size - 1) + ">")
        return out.toByteArray()
    }

    /**
     * Prochaine position de « > », « ' » et « " » a partir de chaque indice :
     * remplace les recherches bornees du Go (IndexByte) par une lecture en
     * temps constant, pour rester lineaire sur les entrees hostiles.
     */
    private class NextIndex(s: ByteArray) {
        private val nextGt = IntArray(s.size + 1)
        private val nextSq = IntArray(s.size + 1)
        private val nextDq = IntArray(s.size + 1)

        init {
            var g = -1
            var sq = -1
            var dq = -1
            nextGt[s.size] = -1; nextSq[s.size] = -1; nextDq[s.size] = -1
            for (i in s.size - 1 downTo 0) {
                when (s[i]) {
                    '>'.code.toByte() -> g = i
                    0x27.toByte() -> sq = i // apostrophe
                    '"'.code.toByte() -> dq = i
                }
                nextGt[i] = g; nextSq[i] = sq; nextDq[i] = dq
            }
        }

        private fun bounded(v: Int, to: Int) = if (v in 0 until to) v else -1
        fun gt(from: Int, to: Int) = if (from >= nextGt.size) -1 else bounded(nextGt[from], to)
        fun sq(from: Int, to: Int) = if (from >= nextSq.size) -1 else bounded(nextSq[from], to)
        fun dq(from: Int, to: Int) = if (from >= nextDq.size) -1 else bounded(nextDq[from], to)
    }

    private class Tag(val name: String, val attrs: List<Pair<String, String>>, val next: Int)

    private fun parseTag(s: ByteArray, lower: ByteArray, start: Int, idx: NextIndex): Tag? {
        val n = s.size
        val limit = minOf(start + MAX_TAG_LEN, n)
        if (idx.gt(start, limit) < 0) return null
        var j = start
        while (j < limit && !isSpace(s[j]) && s[j] != '/'.code.toByte() && s[j] != '>'.code.toByte()) j++
        val name = str(lower, start, j)
        val attrs = ArrayList<Pair<String, String>>()
        while (true) {
            while (j < limit && (isSpace(s[j]) || s[j] == '/'.code.toByte())) j++
            if (j >= limit) return null
            if (s[j] == '>'.code.toByte()) return Tag(name, attrs, j + 1)
            val aStart = j
            j++
            while (j < limit && !isSpace(s[j]) && s[j] != '='.code.toByte() && s[j] != '/'.code.toByte() && s[j] != '>'.code.toByte()) j++
            val an = str(lower, aStart, j)
            while (j < limit && isSpace(s[j])) j++
            var v = ""
            if (j < limit && s[j] == '='.code.toByte()) {
                j++
                while (j < limit && isSpace(s[j])) j++
                if (j >= limit) return null
                if (s[j] == '"'.code.toByte() || s[j] == '\''.code.toByte()) {
                    val k = if (s[j] == '"'.code.toByte()) idx.dq(j + 1, limit) else idx.sq(j + 1, limit)
                    if (k < 0) return null
                    v = str(s, j + 1, k)
                    j = k + 1
                } else {
                    val vs = j
                    while (j < limit && !isSpace(s[j]) && s[j] != '>'.code.toByte()) j++
                    v = str(s, vs, j)
                }
            }
            if (attrs.size < MAX_ATTRS) attrs.add(an to v)
        }
    }

    private fun skipElement(lower: ByteArray, name: String, from: Int): Int {
        val raw = name in rawTextTags
        val closeP = "</$name"
        val openP = "<$name"
        val n = lower.size
        var depth = 1
        var i = from
        while (i < n) {
            val k = indexOf(lower, '<'.code.toByte(), i)
            if (k < 0) return n
            i = k
            if (startsWith(lower, i, closeP) && isDelim(lower, i + closeP.length)) {
                val g = indexOf(lower, '>'.code.toByte(), i)
                if (g < 0) return n
                i = g + 1
                depth--
                if (depth == 0 || raw) return i
                continue
            }
            if (!raw && startsWith(lower, i, openP) && isDelim(lower, i + openP.length)) depth++
            i++
        }
        return n
    }

    private fun writeStartTag(out: ByteArrayOutputStream, name: String, attrs: List<Pair<String, String>>) {
        write(out, "<$name")
        when (name) {
            "a" -> for ((k, v) in attrs) {
                if (k == "href") {
                    safeHref(v)?.let { write(out, " href=\"$it\" rel=\"noopener noreferrer\"") }
                    break
                }
            }
            "td", "th" -> {
                var seenCol = false
                var seenRow = false
                for ((k, v) in attrs) {
                    if (k == "colspan" && !seenCol && isSmallNumber(v)) {
                        write(out, " colspan=\"$v\"")
                        seenCol = true
                    } else if (k == "rowspan" && !seenRow && isSmallNumber(v)) {
                        write(out, " rowspan=\"$v\"")
                        seenRow = true
                    }
                }
            }
        }
        write(out, ">")
    }

    private fun safeHref(raw: String): String? {
        val v = raw.trim { it == ' ' || it == '\t' || it == '\n' || it == '\r' || it == '\u000c' || it == '\u000b' || it == '\u0085' || it == ' ' }
        if (v.isEmpty() || v.toByteArray(Charsets.UTF_8).size > MAX_HREF_LEN) return null
        val lv = v.lowercase()
        if (!lv.startsWith("http://") && !lv.startsWith("https://") && !lv.startsWith("mailto:")) return null
        for (c in v) if (!isHrefChar(c)) return null
        return v
    }

    private fun writeText(out: ByteArrayOutputStream, s: ByteArray, from: Int, to: Int) {
        for (i in from until to) {
            val c = s[i].toInt() and 0xff
            when {
                c == '>'.code -> write(out, "&gt;")
                c < 0x20 && c != '\t'.code && c != '\n'.code && c != '\r'.code -> {}
                c == 0x7f -> {}
                else -> out.write(c)
            }
        }
    }

    // ---- utilitaires sur octets ------------------------------------------

    private fun write(out: ByteArrayOutputStream, s: String) {
        val b = s.toByteArray(Charsets.UTF_8)
        out.write(b, 0, b.size)
    }

    private fun str(b: ByteArray, from: Int, to: Int) = String(b, from, to - from, Charsets.UTF_8)

    private fun indexOf(b: ByteArray, c: Byte, from: Int, to: Int = b.size): Int {
        for (i in from until to) if (b[i] == c) return i
        return -1
    }

    private fun indexOf(b: ByteArray, p: String, from: Int): Int {
        val pb = p.toByteArray()
        var i = from
        while (i + pb.size <= b.size) {
            if (startsWith(b, i, p)) return i
            i++
        }
        return -1
    }

    private fun startsWith(b: ByteArray, at: Int, p: String): Boolean {
        if (at + p.length > b.size) return false
        for (k in p.indices) if (b[at + k] != p[k].code.toByte()) return false
        return true
    }

    private fun asciiLower(b: ByteArray) = ByteArray(b.size) {
        val c = b[it]
        if (c >= 'A'.code.toByte() && c <= 'Z'.code.toByte()) (c + 32).toByte() else c
    }

    private fun isAlpha(c: Byte) = (c >= 'a'.code.toByte() && c <= 'z'.code.toByte()) || (c >= 'A'.code.toByte() && c <= 'Z'.code.toByte())
    private fun isSpace(c: Byte) = c == ' '.code.toByte() || c == '\t'.code.toByte() || c == '\n'.code.toByte() || c == '\r'.code.toByte() || c == 0x0c.toByte()
    private fun isDelim(b: ByteArray, i: Int) = i >= b.size || isSpace(b[i]) || b[i] == '/'.code.toByte() || b[i] == '>'.code.toByte()
    private fun isSmallNumber(v: String) = v.isNotEmpty() && v.length <= 4 && v.all { it in '0'..'9' }
    private fun isHrefChar(c: Char) = c in 'a'..'z' || c in 'A'..'Z' || c in '0'..'9' || "-._~:/?#[]@!\$&'()*+,;=%".indexOf(c) >= 0

    /** Remplace chaque suite d'octets UTF-8 invalides par U+FFFD (comme strings.ToValidUTF8). */
    fun toValidUtf8(b: ByteArray): ByteArray {
        val out = ByteArrayOutputStream(b.size)
        val repl = byteArrayOf(0xEF.toByte(), 0xBF.toByte(), 0xBD.toByte())
        var i = 0
        var inBad = false
        while (i < b.size) {
            val len = utf8SeqLen(b, i)
            if (len > 0) {
                out.write(b, i, len)
                i += len
                inBad = false
            } else {
                if (!inBad) out.write(repl, 0, 3)
                inBad = true
                i++
            }
        }
        return out.toByteArray()
    }

    /** Longueur d'une sequence UTF-8 valide a la position i, ou 0. */
    fun utf8SeqLen(b: ByteArray, i: Int): Int {
        val c0 = b[i].toInt() and 0xff
        if (c0 < 0x80) return 1
        fun cont(k: Int) = i + k < b.size && (b[i + k].toInt() and 0xC0) == 0x80
        fun at(k: Int) = b[i + k].toInt() and 0xff
        return when (c0) {
            in 0xC2..0xDF -> if (cont(1)) 2 else 0
            0xE0 -> if (cont(1) && at(1) >= 0xA0 && cont(2)) 3 else 0
            in 0xE1..0xEC, 0xEE, 0xEF -> if (cont(1) && cont(2)) 3 else 0
            0xED -> if (cont(1) && at(1) <= 0x9F && cont(2)) 3 else 0
            0xF0 -> if (cont(1) && at(1) >= 0x90 && cont(2) && cont(3)) 4 else 0
            in 0xF1..0xF3 -> if (cont(1) && cont(2) && cont(3)) 4 else 0
            0xF4 -> if (cont(1) && at(1) <= 0x8F && cont(2) && cont(3)) 4 else 0
            else -> 0
        }
    }

    fun isValidUtf8(b: ByteArray): Boolean {
        var i = 0
        while (i < b.size) {
            val len = utf8SeqLen(b, i)
            if (len == 0) return false
            i += len
        }
        return true
    }
}

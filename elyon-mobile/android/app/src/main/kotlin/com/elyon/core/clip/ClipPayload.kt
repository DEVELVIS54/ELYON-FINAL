package com.elyon.core.clip

import com.elyon.core.crypto.Bytes
import com.elyon.core.protocol.FrameType

/**
 * Contenu des trames presse-papiers (docs/modules/app.md), identique a
 * clipboard.EncodePayload / DecodePayload (Go) :
 *   CLIP_TEXT      : texte UTF-8 non vide
 *   CLIP_RICH_TEXT : longueur du texte (u32) || texte || HTML assaini (non vide)
 */
object ClipPayload {
    const val MAX_TEXT_BYTES = 1 shl 20
    const val MAX_HTML_BYTES = 1 shl 20

    class BadPayloadException : IllegalArgumentException("clipboard: contenu de trame invalide")

    class Encoded(val frameType: Int, val payload: ByteArray)

    class Decoded(val text: String, val html: String?)

    fun encode(text: ByteArray, html: ByteArray?): Encoded {
        if (text.size > MAX_TEXT_BYTES || (html?.size ?: 0) > MAX_HTML_BYTES || !HtmlSanitizer.isValidUtf8(text)) {
            throw BadPayloadException()
        }
        if (html == null || html.isEmpty()) {
            if (text.isEmpty()) throw BadPayloadException()
            return Encoded(FrameType.CLIP_TEXT, text.copyOf())
        }
        val p = ByteArray(4 + text.size + html.size)
        Bytes.putInt(p, 0, text.size)
        System.arraycopy(text, 0, p, 4, text.size)
        System.arraycopy(html, 0, p, 4 + text.size, html.size)
        return Encoded(FrameType.CLIP_RICH_TEXT, p)
    }

    fun encode(text: String, html: String?): Encoded =
        encode(text.toByteArray(Charsets.UTF_8), html?.toByteArray(Charsets.UTF_8))

    /** Decode et, pour le texte enrichi, reassainit le HTML (cahier des charges 3.2). */
    fun decode(frameType: Int, p: ByteArray): Decoded {
        if (frameType == FrameType.CLIP_TEXT) {
            if (p.isEmpty() || p.size > MAX_TEXT_BYTES || !HtmlSanitizer.isValidUtf8(p)) throw BadPayloadException()
            return Decoded(String(p, Charsets.UTF_8), null)
        }
        if (frameType != FrameType.CLIP_RICH_TEXT || p.size < 4) throw BadPayloadException()
        val n = Bytes.getInt(p, 0).toLong() and 0xffffffffL
        if (n > MAX_TEXT_BYTES || n > p.size - 4) throw BadPayloadException()
        val text = p.copyOfRange(4, 4 + n.toInt())
        val html = p.copyOfRange(4 + n.toInt(), p.size)
        if (html.isEmpty() || html.size > MAX_HTML_BYTES || !HtmlSanitizer.isValidUtf8(text)) throw BadPayloadException()
        val safe = HtmlSanitizer.sanitize(html)
        return Decoded(String(text, Charsets.UTF_8), String(safe, Charsets.UTF_8).ifEmpty { null })
    }

    /**
     * Texte normalise pour l'empreinte anti-echo (cahier des charges 3.1) :
     * coupe au premier octet nul, UTF-8 valide.
     */
    fun normalize(text: String): String {
        val cut = text.indexOf('\u0000')
        return if (cut >= 0) text.substring(0, cut) else text
    }
}

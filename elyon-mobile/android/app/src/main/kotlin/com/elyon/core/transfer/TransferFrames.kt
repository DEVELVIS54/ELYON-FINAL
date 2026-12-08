package com.elyon.core.transfer

import com.elyon.core.clip.HtmlSanitizer
import com.elyon.core.crypto.Bytes

/** Trames de fichier (docs/modules/transfer.md), identiques a transfer/frames.go. */
object TransferFrames {
    const val ID_SIZE = 16
    const val MAX_NAME_BYTES = 255
    const val MAX_FILE_SIZE = 16L shl 30
    const val BLOCK_SIZE = 256 shl 10
    const val MAX_BLOCK_SIZE = 1 shl 20

    object Reason {
        const val REFUSED = 0x01
        const val CANCELLED = 0x02
        const val BUSY = 0x03
        const val TOO_LARGE = 0x04
        const val IO = 0x05
        const val CORRUPT = 0x06
        const val TIMEOUT = 0x07

        fun text(r: Int) = when (r) {
            REFUSED -> "refusé par le destinataire"
            CANCELLED -> "annulé"
            BUSY -> "trop de transferts en cours"
            TOO_LARGE -> "fichier trop grand"
            IO -> "erreur de lecture ou d'écriture"
            CORRUPT -> "fichier altéré pendant le transfert"
            TIMEOUT -> "délai dépassé"
            else -> "raison inconnue"
        }
    }

    class BadFrameException : IllegalArgumentException("transfer: trame de fichier invalide")

    class Offer(val id: ByteArray, val size: Long, val name: String)
    class Block(val id: ByteArray, val offset: Long, val data: ByteArray)
    class End(val id: ByteArray, val sha256: ByteArray)
    class Cancel(val id: ByteArray, val reason: Int)

    fun encodeOffer(o: Offer): ByteArray {
        val name = o.name.toByteArray(Charsets.UTF_8)
        if (o.id.size != ID_SIZE || o.size < 0 || o.size > MAX_FILE_SIZE || name.isEmpty() || name.size > MAX_NAME_BYTES) {
            throw BadFrameException()
        }
        val p = ByteArray(ID_SIZE + 10 + name.size)
        System.arraycopy(o.id, 0, p, 0, ID_SIZE)
        Bytes.putLong(p, ID_SIZE, o.size)
        Bytes.putShort(p, ID_SIZE + 8, name.size)
        System.arraycopy(name, 0, p, ID_SIZE + 10, name.size)
        return p
    }

    fun parseOffer(p: ByteArray): Offer {
        if (p.size < ID_SIZE + 10) throw BadFrameException()
        val size = Bytes.getLong(p, ID_SIZE)
        val n = Bytes.getShort(p, ID_SIZE + 8)
        val name = p.copyOfRange(ID_SIZE + 10, p.size)
        if (size < 0 || size > MAX_FILE_SIZE || n == 0 || n > MAX_NAME_BYTES || name.size != n || !HtmlSanitizer.isValidUtf8(name)) {
            throw BadFrameException()
        }
        return Offer(p.copyOfRange(0, ID_SIZE), size, String(name, Charsets.UTF_8))
    }

    fun encodeId(id: ByteArray): ByteArray {
        if (id.size != ID_SIZE) throw BadFrameException()
        return id.copyOf()
    }

    fun parseId(p: ByteArray): ByteArray {
        if (p.size != ID_SIZE) throw BadFrameException()
        return p.copyOf()
    }

    fun encodeBlock(id: ByteArray, offset: Long, data: ByteArray, len: Int = data.size): ByteArray {
        if (id.size != ID_SIZE || offset < 0 || len <= 0 || len > MAX_BLOCK_SIZE) throw BadFrameException()
        val p = ByteArray(ID_SIZE + 8 + len)
        System.arraycopy(id, 0, p, 0, ID_SIZE)
        Bytes.putLong(p, ID_SIZE, offset)
        System.arraycopy(data, 0, p, ID_SIZE + 8, len)
        return p
    }

    fun parseBlock(p: ByteArray): Block {
        if (p.size <= ID_SIZE + 8 || p.size > ID_SIZE + 8 + MAX_BLOCK_SIZE) throw BadFrameException()
        val off = Bytes.getLong(p, ID_SIZE)
        if (off < 0 || off > MAX_FILE_SIZE) throw BadFrameException()
        return Block(p.copyOfRange(0, ID_SIZE), off, p.copyOfRange(ID_SIZE + 8, p.size))
    }

    fun encodeEnd(id: ByteArray, sha256: ByteArray): ByteArray {
        if (id.size != ID_SIZE || sha256.size != 32) throw BadFrameException()
        return id + sha256
    }

    fun parseEnd(p: ByteArray): End {
        if (p.size != ID_SIZE + 32) throw BadFrameException()
        return End(p.copyOfRange(0, ID_SIZE), p.copyOfRange(ID_SIZE, p.size))
    }

    fun encodeCancel(id: ByteArray, reason: Int): ByteArray {
        if (id.size != ID_SIZE) throw BadFrameException()
        return id + byteArrayOf(reason.toByte())
    }

    fun parseCancel(p: ByteArray): Cancel {
        if (p.size != ID_SIZE + 1) throw BadFrameException()
        return Cancel(p.copyOfRange(0, ID_SIZE), p[ID_SIZE].toInt() and 0xff)
    }

    /**
     * Nom de fichier sans danger : nom de base seulement, caracteres interdits
     * et de controle remplaces, pas de point initial ni de point ou d'espace
     * final, 255 octets au plus.
     */
    fun safeName(raw: String): String {
        var name = raw.substring(maxOf(raw.lastIndexOf('/'), raw.lastIndexOf('\\')) + 1)
        val sb = StringBuilder()
        for (ch in name) {
            sb.append(if (ch.isISOControl() || ch == '�' || "<>:\"/\\|?*".indexOf(ch) >= 0) '_' else ch)
        }
        name = sb.toString().trim().trimEnd('.', ' ').trimStart('.')
        if (name.isEmpty()) name = "fichier"
        while (name.toByteArray(Charsets.UTF_8).size > MAX_NAME_BYTES) {
            name = name.substring(0, name.offsetByCodePoints(name.length, -1))
        }
        return name
    }

    fun formatSize(n: Long): String = when {
        n < 1024 -> "$n o"
        n < 1L shl 20 -> "%.1f Ko".format(n / 1024.0)
        n < 1L shl 30 -> "%.1f Mo".format(n / 1048576.0)
        else -> "%.2f Go".format(n / 1073741824.0)
    }
}

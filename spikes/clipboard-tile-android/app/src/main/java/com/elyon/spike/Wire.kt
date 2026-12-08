package com.elyon.spike

import java.io.DataInputStream
import java.io.IOException
import java.io.OutputStream

/**
 * Trames du banc de mesure (spikes/tcp-echo-go) : type (1 octet), longueur
 * (4 octets, grand-boutiste), donnees. Ce n'est pas le protocole Elyon : rien
 * n'est chiffre, c'est un outil de mesure du Sprint 0.
 */
object Wire {
    const val PING: Int = 0x01
    const val PONG: Int = 0x02
    const val CLIP: Int = 0x10
    const val REPORT: Int = 0x20
    const val HELLO: Int = 0x30

    private const val MAX_FRAME = 1 shl 20

    fun write(out: OutputStream, type: Int, data: ByteArray) {
        val buf = ByteArray(5 + data.size)
        buf[0] = type.toByte()
        buf[1] = (data.size ushr 24).toByte()
        buf[2] = (data.size ushr 16).toByte()
        buf[3] = (data.size ushr 8).toByte()
        buf[4] = data.size.toByte()
        System.arraycopy(data, 0, buf, 5, data.size)
        out.write(buf)
        out.flush()
    }

    class Frame(val type: Int, val data: ByteArray)

    fun read(input: DataInputStream): Frame {
        val type = input.readUnsignedByte()
        val len = input.readInt()
        if (len < 0 || len > MAX_FRAME) throw IOException("trame trop grande : $len")
        val data = ByteArray(len)
        input.readFully(data)
        return Frame(type, data)
    }
}

package com.elyon.core.protocol

import com.elyon.core.crypto.AesGcm
import com.elyon.core.crypto.Bytes
import com.elyon.core.crypto.Crypto
import com.elyon.core.crypto.NonceGenerator
import java.io.DataInputStream
import java.io.IOException
import java.io.OutputStream

/** Types de trames (docs/protocol.md). */
object FrameType {
    const val PAIR_ACK = 0x01
    const val CLIP_TEXT = 0x10
    const val CLIP_RICH_TEXT = 0x11
    const val FILE_OFFER = 0x20
    const val FILE_BLOCK = 0x21
    const val FILE_END = 0x22
    const val FILE_ACCEPT = 0x23
    const val FILE_CANCEL = 0x24
    const val PING = 0x30
    const val CLOSE = 0x3F

    fun valid(t: Int): Boolean = when (t) {
        PAIR_ACK, CLIP_TEXT, CLIP_RICH_TEXT, FILE_OFFER, FILE_BLOCK, FILE_END,
        FILE_ACCEPT, FILE_CANCEL, PING, CLOSE -> true
        else -> false
    }
}

class ProtocolException(msg: String) : IOException("protocol: $msg")

class Header(val type: Int, val seq: Long, val timestampMs: Long, val length: Int) {
    fun aad(): ByteArray {
        val b = ByteArray(Frame.HEADER_SIZE)
        b[0] = Frame.MAGIC0
        b[1] = Frame.MAGIC1
        b[2] = Frame.VERSION
        b[3] = type.toByte()
        Bytes.putLong(b, 4, seq)
        Bytes.putLong(b, 12, timestampMs)
        Bytes.putInt(b, 20, length)
        return b
    }
}

class Message(val type: Int, val seq: Long, val timestampMs: Long, val payload: ByteArray)

/** Format binaire des trames, identique a elyon-desktop/internal/protocol. */
object Frame {
    const val MAGIC0: Byte = 0x45
    const val MAGIC1: Byte = 0x4C
    const val VERSION: Byte = 1
    const val HEADER_SIZE = 24
    const val OVERHEAD = HEADER_SIZE + Crypto.NONCE_SIZE + Crypto.TAG_SIZE
    const val MAX_PAYLOAD = 2 shl 20
    const val MAX_CIPHERTEXT = MAX_PAYLOAD + Crypto.TAG_SIZE

    /** Controle de structure, avant toute allocation. */
    fun parseHeader(b: ByteArray): Header {
        if (b.size < HEADER_SIZE) throw ProtocolException("trame trop courte")
        if (b[0] != MAGIC0 || b[1] != MAGIC1) throw ProtocolException("magic invalide")
        if (b[2] != VERSION) throw ProtocolException("version non supportee")
        val type = b[3].toInt() and 0xff
        if (!FrameType.valid(type)) throw ProtocolException("type de trame inconnu")
        val length = Bytes.getInt(b, 20)
        if (length < Crypto.TAG_SIZE || length < 0) throw ProtocolException("longueur incoherente")
        if (length > MAX_CIPHERTEXT) throw ProtocolException("trame trop grande")
        return Header(type, Bytes.getLong(b, 4), Bytes.getLong(b, 12), length)
    }

    /** Lit une trame complete (en-tete, nonce, chiffre). */
    fun read(input: DataInputStream): ByteArray {
        val hb = ByteArray(HEADER_SIZE)
        input.readFully(hb)
        val h = parseHeader(hb)
        val frame = ByteArray(HEADER_SIZE + Crypto.NONCE_SIZE + h.length)
        System.arraycopy(hb, 0, frame, 0, HEADER_SIZE)
        input.readFully(frame, HEADER_SIZE, frame.size - HEADER_SIZE)
        return frame
    }

    /** Scelle une trame avec un nonce et un horodatage imposes (tests, Sender). */
    fun seal(aead: AesGcm, nonce: ByteArray, type: Int, seq: Long, timestampMs: Long, payload: ByteArray): ByteArray {
        if (!FrameType.valid(type)) throw ProtocolException("type de trame inconnu")
        if (payload.size > MAX_PAYLOAD) throw ProtocolException("trame trop grande")
        val aad = Header(type, seq, timestampMs, payload.size + Crypto.TAG_SIZE).aad()
        val ct = aead.seal(nonce, payload, aad)
        val frame = ByteArray(HEADER_SIZE + Crypto.NONCE_SIZE + ct.size)
        System.arraycopy(aad, 0, frame, 0, HEADER_SIZE)
        System.arraycopy(nonce, 0, frame, HEADER_SIZE, Crypto.NONCE_SIZE)
        System.arraycopy(ct, 0, frame, HEADER_SIZE + Crypto.NONCE_SIZE, ct.size)
        return frame
    }
}

/** Emetteur d'un sens : nonces monotones, envois serialises (ordre des seq = ordre d'ecriture). */
class Sender(key: ByteArray, private val clock: () -> Long = System::currentTimeMillis) {
    private val aead = AesGcm(key)
    private val nonces = NonceGenerator()

    @Synchronized
    fun seal(type: Int, payload: ByteArray): ByteArray {
        val n = nonces.next()
        return Frame.seal(aead, n.bytes, type, n.counter, clock(), payload)
    }

    @Synchronized
    fun send(out: OutputStream, type: Int, payload: ByteArray) {
        out.write(seal(type, payload))
        out.flush()
    }
}

/**
 * Anti-rejeu : applique seulement apres une authentification reussie ; l'etat
 * n'avance que si tous les controles passent.
 */
class ReplayGuard(private val windowMs: Long = 30_000, private val clock: () -> Long = System::currentTimeMillis) {
    private var started = false
    private var prefix = ByteArray(4)
    private var lastSeq = 0L

    @Synchronized
    fun check(prefix: ByteArray, seq: Long, timestampMs: Long) {
        val diff = Math.abs(clock() - timestampMs)
        if (diff > windowMs) throw ProtocolException("horodatage hors de la fenetre autorisee")
        if (started && !prefix.contentEquals(this.prefix)) throw ProtocolException("prefixe de session different")
        if (java.lang.Long.compareUnsigned(seq, lastSeq) <= 0) throw ProtocolException("trame rejouee ou hors ordre")
        started = true
        this.prefix = prefix.copyOf()
        lastSeq = seq
    }
}

/** Recepteur d'un sens : controles dans l'ordre de docs/protocol.md. */
class Receiver(key: ByteArray, windowMs: Long = 30_000, clock: () -> Long = System::currentTimeMillis) {
    private val aead = AesGcm(key)
    private val guard = ReplayGuard(windowMs, clock)

    @Synchronized
    fun open(frame: ByteArray): Message {
        if (frame.size < Frame.OVERHEAD) throw ProtocolException("trame trop courte")
        val h = Frame.parseHeader(frame)
        if (frame.size != Frame.HEADER_SIZE + Crypto.NONCE_SIZE + h.length) throw ProtocolException("longueur incoherente")
        val nonce = frame.copyOfRange(Frame.HEADER_SIZE, Frame.HEADER_SIZE + Crypto.NONCE_SIZE)
        val counter = Bytes.getLong(nonce, 4)
        if (counter != h.seq) throw ProtocolException("seq different du compteur du nonce")
        val payload = aead.open(nonce, frame.copyOfRange(Frame.HEADER_SIZE + Crypto.NONCE_SIZE, frame.size), h.aad())
        guard.check(nonce.copyOfRange(0, 4), h.seq, h.timestampMs)
        return Message(h.type, h.seq, h.timestampMs, payload)
    }

    fun receive(input: DataInputStream): Message = open(Frame.read(input))
}

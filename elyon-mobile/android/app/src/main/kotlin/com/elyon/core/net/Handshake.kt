package com.elyon.core.net

import com.elyon.core.crypto.Bytes
import java.io.DataInputStream
import java.io.IOException
import java.io.OutputStream
import java.security.MessageDigest

/** Erreurs de connexion ; [permanent] arrete la boucle de reconnexion. */
open class NetException(msg: String, val permanent: Boolean = false) : IOException("net: $msg")

class PeerMismatchException : NetException("le PC a cette adresse n'est pas le PC appaire")
class UnknownPeerException : NetException("le PC ne connait plus ce telephone (desappaire)", permanent = true)
class PairingClosedException : NetException("aucun appairage en cours sur le PC (QR code expire ?)", permanent = true)
class BadTokenException : NetException("jeton d'appairage refuse", permanent = true)
class PairingRefusedException : NetException("appairage refuse (QR code expire, annule ou verrouille)", permanent = true)
class BusyException : NetException("PC occupe")
class UnexpectedFrameException : NetException("trame inattendue")

/**
 * Poignee de main en clair (docs/modules/net.md) : HELLO de 36 octets
 * (magic « EH », version, code, UUID binaire, demi-sel), identique a
 * elyon-desktop/internal/net/handshake.go.
 */
object Handshake {
    const val HELLO_SIZE = 36
    const val HALF_SALT = 16
    const val MODE_PAIR = 0x01
    const val MODE_RESUME = 0x02
    const val STATUS_OK = 0x00
    const val STATUS_NO_PAIRING = 0x01
    const val STATUS_UNKNOWN_PEER = 0x02
    const val STATUS_BUSY = 0x03
    const val PAIR_OK = 0x00
    const val PAIR_BAD_TOKEN = 0x01
    const val PAIR_REFUSED = 0x02

    class Hello(val code: Int, val uuid: String, val salt: ByteArray)

    fun encodeHello(h: Hello): ByteArray {
        require(h.salt.size == HALF_SALT)
        val b = ByteArray(HELLO_SIZE)
        b[0] = 0x45
        b[1] = 0x48
        b[2] = 1
        b[3] = h.code.toByte()
        System.arraycopy(uuidToBytes(h.uuid), 0, b, 4, 16)
        System.arraycopy(h.salt, 0, b, 20, HALF_SALT)
        return b
    }

    fun parseHello(b: ByteArray): Hello {
        if (b.size != HELLO_SIZE || b[0] != 0x45.toByte() || b[1] != 0x48.toByte() || b[2] != 1.toByte()) {
            throw NetException("HELLO invalide")
        }
        return Hello(b[3].toInt() and 0xff, uuidFromBytes(b.copyOfRange(4, 20)), b.copyOfRange(20, 36))
    }

    fun writeHello(out: OutputStream, h: Hello) {
        out.write(encodeHello(h))
        out.flush()
    }

    fun readHello(input: DataInputStream): Hello {
        val b = ByteArray(HELLO_SIZE)
        input.readFully(b)
        return parseHello(b)
    }

    /** Sel de session = demi-sel du telephone || demi-sel du PC. */
    fun sessionSalt(phone: ByteArray, pc: ByteArray): ByteArray = phone + pc

    /** Contenu du PAIR_ACK du telephone : jeton (16) || UUID du telephone (16). */
    fun encodePairAck(token: ByteArray, phoneUuid: String): ByteArray {
        require(token.size == 16) { "jeton de 16 octets attendu" }
        return token + uuidToBytes(phoneUuid)
    }

    fun normalizeUuid(s: String): String = uuidFromBytes(uuidToBytes(s))

    fun uuidToBytes(s: String): ByteArray {
        if (s.length != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-') throw NetException("UUID invalide")
        val h = s.substring(0, 8) + s.substring(9, 13) + s.substring(14, 18) + s.substring(19, 23) + s.substring(24, 36)
        if (!h.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }) throw NetException("UUID invalide")
        return Bytes.unhex(h)
    }

    fun uuidFromBytes(b: ByteArray): String {
        val h = Bytes.hex(b)
        return "${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-${h.substring(16, 20)}-${h.substring(20, 32)}"
    }

    /** Identifiant mDNS du PC : 16 premiers hex de SHA-256("elyon-mdns-v1:" + UUID). */
    fun mdnsId(pcUuid: String): String {
        val d = MessageDigest.getInstance("SHA-256").digest(("elyon-mdns-v1:" + normalizeUuid(pcUuid)).toByteArray())
        return Bytes.hex(d).substring(0, 16)
    }

    /** UUID v4 aleatoire (identifiant du telephone, cree une seule fois). */
    fun newUuid(): String {
        val b = com.elyon.core.crypto.Crypto.randomBytes(16)
        b[6] = ((b[6].toInt() and 0x0f) or 0x40).toByte()
        b[8] = ((b[8].toInt() and 0x3f) or 0x80).toByte()
        return uuidFromBytes(b)
    }
}

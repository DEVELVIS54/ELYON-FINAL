package com.elyon.core.crypto

import java.security.GeneralSecurityException
import java.security.SecureRandom
import javax.crypto.Cipher
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

/** Primitives partagees avec elyon-desktop/internal/crypto (memes octets). */
object Crypto {
    const val KEY_SIZE = 32
    const val NONCE_SIZE = 12
    const val TAG_SIZE = 16
    const val SALT_SIZE = 16

    val random = SecureRandom()

    fun randomBytes(n: Int): ByteArray = ByteArray(n).also { random.nextBytes(it) }

    /** Ecrase un tableau par des zeros. */
    fun zeroize(b: ByteArray?) {
        b?.fill(0)
    }
}

/** Erreur d'authentification unique, sans detail exploitable. */
class AuthException : GeneralSecurityException("crypto: authentification echouee")

/**
 * AES-256-GCM (tag de 128 bits, nonce de 96 bits). Seal renvoie chiffre || tag.
 * Le Cipher n'est pas partage entre threads : un nouvel objet par appel.
 */
class AesGcm(key: ByteArray) {
    private val keySpec: SecretKeySpec

    init {
        require(key.size == Crypto.KEY_SIZE) { "crypto: cle de ${key.size} octets, 32 attendus" }
        keySpec = SecretKeySpec(key.copyOf(), "AES")
    }

    fun seal(nonce: ByteArray, plaintext: ByteArray, aad: ByteArray?): ByteArray {
        require(nonce.size == Crypto.NONCE_SIZE) { "crypto: nonce invalide" }
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.ENCRYPT_MODE, keySpec, GCMParameterSpec(Crypto.TAG_SIZE * 8, nonce))
        if (aad != null) c.updateAAD(aad)
        return c.doFinal(plaintext)
    }

    fun open(nonce: ByteArray, ciphertext: ByteArray, aad: ByteArray?): ByteArray {
        if (nonce.size != Crypto.NONCE_SIZE || ciphertext.size < Crypto.TAG_SIZE) throw AuthException()
        try {
            val c = Cipher.getInstance("AES/GCM/NoPadding")
            c.init(Cipher.DECRYPT_MODE, keySpec, GCMParameterSpec(Crypto.TAG_SIZE * 8, nonce))
            if (aad != null) c.updateAAD(aad)
            return c.doFinal(ciphertext)
        } catch (e: GeneralSecurityException) {
            throw AuthException()
        }
    }
}

/**
 * Nonce = 4 octets aleatoires de session || compteur 64 bits (a partir de 1).
 * Le compteur ne repart jamais de zero ; a l'epuisement, il faut une nouvelle
 * session.
 */
class NonceGenerator(prefix: ByteArray? = null) {
    val prefix: ByteArray = prefix?.copyOf() ?: Crypto.randomBytes(4)
    private var counter = 0L // non signe

    init {
        require(this.prefix.size == 4)
    }

    class Nonce(val bytes: ByteArray, val counter: Long)

    @Synchronized
    fun next(): Nonce {
        if (counter == -1L) throw IllegalStateException("crypto: compteur de nonce epuise")
        counter++
        val n = ByteArray(Crypto.NONCE_SIZE)
        System.arraycopy(prefix, 0, n, 0, 4)
        Bytes.putLong(n, 4, counter)
        return Nonce(n, counter)
    }
}

/** Entiers big-endian. */
object Bytes {
    fun putLong(b: ByteArray, off: Int, v: Long) {
        for (i in 0 until 8) b[off + i] = (v ushr (56 - 8 * i)).toByte()
    }

    fun getLong(b: ByteArray, off: Int): Long {
        var v = 0L
        for (i in 0 until 8) v = (v shl 8) or (b[off + i].toLong() and 0xff)
        return v
    }

    fun putInt(b: ByteArray, off: Int, v: Int) {
        for (i in 0 until 4) b[off + i] = (v ushr (24 - 8 * i)).toByte()
    }

    fun getInt(b: ByteArray, off: Int): Int {
        var v = 0
        for (i in 0 until 4) v = (v shl 8) or (b[off + i].toInt() and 0xff)
        return v
    }

    fun putShort(b: ByteArray, off: Int, v: Int) {
        b[off] = (v ushr 8).toByte()
        b[off + 1] = v.toByte()
    }

    fun getShort(b: ByteArray, off: Int): Int = ((b[off].toInt() and 0xff) shl 8) or (b[off + 1].toInt() and 0xff)

    fun hex(b: ByteArray): String = b.joinToString("") { "%02x".format(it) }

    fun unhex(s: String): ByteArray {
        require(s.length % 2 == 0)
        return ByteArray(s.length / 2) { s.substring(2 * it, 2 * it + 2).toInt(16).toByte() }
    }
}

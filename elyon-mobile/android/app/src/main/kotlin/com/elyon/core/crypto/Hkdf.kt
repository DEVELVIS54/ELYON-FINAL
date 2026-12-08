package com.elyon.core.crypto

import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/** HKDF-SHA256 (RFC 5869), identique a elyon-desktop/internal/crypto/hkdf.go. */
object Hkdf {
    fun derive(secret: ByteArray, salt: ByteArray?, info: ByteArray, length: Int): ByteArray {
        require(length in 1..255 * 32) { "hkdf: longueur invalide" }
        val mac = Mac.getInstance("HmacSHA256")
        val s = if (salt == null || salt.isEmpty()) ByteArray(32) else salt
        mac.init(SecretKeySpec(s, "HmacSHA256"))
        val prk = mac.doFinal(secret)
        mac.init(SecretKeySpec(prk, "HmacSHA256"))
        val out = ByteArray(length)
        var t = ByteArray(0)
        var pos = 0
        var i = 1
        while (pos < length) {
            mac.update(t)
            mac.update(info)
            mac.update(i.toByte())
            t = mac.doFinal()
            val n = minOf(t.size, length - pos)
            System.arraycopy(t, 0, out, pos, n)
            pos += n
            i++
        }
        Crypto.zeroize(prk)
        return out
    }
}

/** Cles d'une connexion, une par sens. */
class SessionKeys(val pcToAndroid: ByteArray, val androidToPc: ByteArray) {
    fun zeroize() {
        Crypto.zeroize(pcToAndroid)
        Crypto.zeroize(androidToPc)
    }

    companion object {
        /** Meme derivation que DeriveSessionKeys (Go) : infos « elyon v2 ... ». */
        fun derive(kMaster: ByteArray, salt: ByteArray): SessionKeys {
            require(kMaster.size == Crypto.KEY_SIZE) { "crypto: K_master de ${kMaster.size} octets" }
            require(salt.size >= Crypto.SALT_SIZE) { "crypto: sel trop court" }
            val a = Hkdf.derive(kMaster, salt, "elyon v2 pc->android".toByteArray(), Crypto.KEY_SIZE)
            val b = Hkdf.derive(kMaster, salt, "elyon v2 android->pc".toByteArray(), Crypto.KEY_SIZE)
            return SessionKeys(a, b)
        }
    }
}

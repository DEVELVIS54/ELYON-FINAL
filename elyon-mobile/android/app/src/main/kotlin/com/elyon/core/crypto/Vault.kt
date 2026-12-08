package com.elyon.core.crypto

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Coffre de secrets du telephone (cahier des charges 6 : Android Keystore).
 * Une cle AES-256 non exportable, generee dans Android Keystore, chiffre
 * chaque secret ; le nom du secret sert de donnees authentifiees (un secret
 * deplace sous un autre nom ne se dechiffre plus). Les valeurs chiffrees sont
 * rangees dans des preferences privees de l'application.
 */
class Vault(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences("elyon_vault", Context.MODE_PRIVATE)

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
        )
        return gen.generateKey()
    }

    @Synchronized
    fun put(name: String, secret: ByteArray) {
        val c = Cipher.getInstance("AES/GCM/NoPadding")
        c.init(Cipher.ENCRYPT_MODE, key())
        c.updateAAD(aad(name))
        val ct = c.doFinal(secret)
        val blob = c.iv + ct
        prefs.edit().putString(name, Base64.encodeToString(blob, Base64.NO_WRAP)).commit()
    }

    @Synchronized
    fun get(name: String): ByteArray? {
        val s = prefs.getString(name, null) ?: return null
        return try {
            val blob = Base64.decode(s, Base64.NO_WRAP)
            val c = Cipher.getInstance("AES/GCM/NoPadding")
            c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, blob, 0, 12))
            c.updateAAD(aad(name))
            c.doFinal(blob, 12, blob.size - 12)
        } catch (e: Exception) {
            null // secret illisible (cle perdue apres reinstallation, fichier altere)
        }
    }

    @Synchronized
    fun delete(name: String) {
        prefs.edit().remove(name).commit()
    }

    fun has(name: String) = prefs.contains(name)

    private fun aad(name: String) = "elyon-vault-v1:$name".toByteArray()

    companion object {
        private const val ALIAS = "elyon-vault-v1"
    }
}

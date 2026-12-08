package com.elyon.service

import android.content.ContentValues
import android.content.Context
import android.os.Environment
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import com.elyon.core.transfer.TransferManager
import java.io.IOException
import java.io.OutputStream

/**
 * Fichiers recus enregistres dans Telechargements/Elyon par MediaStore
 * (stockage partage d'Android 10+, sans permission). Le fichier reste en
 * attente (IS_PENDING) et invisible tant que l'empreinte n'est pas verifiee ;
 * il est supprime en cas d'echec. MediaStore ajoute « (1) » si le nom existe.
 */
class MediaStoreSink(context: Context) : TransferManager.FileSink {
    private val resolver = context.applicationContext.contentResolver

    override fun create(name: String, size: Long): TransferManager.Target {
        val ext = name.substringAfterLast('.', "").lowercase()
        val mime = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: "application/octet-stream"
        val values = ContentValues().apply {
            put(MediaStore.Downloads.DISPLAY_NAME, name)
            put(MediaStore.Downloads.MIME_TYPE, mime)
            put(MediaStore.Downloads.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/Elyon")
            put(MediaStore.Downloads.IS_PENDING, 1)
        }
        val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            ?: throw IOException("creation du fichier impossible")
        val stream = try {
            resolver.openOutputStream(uri, "w") ?: throw IOException("ouverture impossible")
        } catch (e: Exception) {
            resolver.delete(uri, null, null)
            throw e
        }
        return object : TransferManager.Target {
            override val out: OutputStream = stream.buffered(256 * 1024)

            override fun commit(): String {
                resolver.update(uri, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
                val shown = resolver.query(uri, arrayOf(MediaStore.Downloads.DISPLAY_NAME), null, null, null)?.use {
                    if (it.moveToFirst()) it.getString(0) else null
                } ?: name
                return "Téléchargements/Elyon/$shown"
            }

            override fun abort() {
                try { out.close() } catch (_: Exception) {}
                resolver.delete(uri, null, null)
            }
        }
    }
}

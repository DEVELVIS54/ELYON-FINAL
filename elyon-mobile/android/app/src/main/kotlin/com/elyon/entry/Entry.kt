package com.elyon.entry

import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.widget.Toast
import com.elyon.service.ElyonCore
import java.util.concurrent.Executors

private val background = Executors.newSingleThreadExecutor { Thread(it, "elyon-entry").apply { isDaemon = true } }

/** Contenu marque sensible (gestionnaire de mots de passe) : jamais lu ni transmis. */
internal fun isSensitive(desc: ClipDescription?): Boolean {
    val extras = desc?.extras ?: return false
    return if (Build.VERSION.SDK_INT >= 33) {
        extras.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE, false)
    } else {
        extras.getBoolean("android.content.extra.IS_SENSITIVE", false)
    }
}

/**
 * Tuile des Reglages rapides (declencheur principal, cahier des charges 3.7) :
 * un appui ouvre une activite transparente qui lit le presse-papiers.
 */
class ClipboardTileService : TileService() {
    override fun onStartListening() {
        val core = ElyonCore.get(this)
        qsTile?.let {
            it.state = if (core.status == "connected") Tile.STATE_ACTIVE else if (core.isPaired) Tile.STATE_INACTIVE else Tile.STATE_UNAVAILABLE
            if (Build.VERSION.SDK_INT >= 29) it.subtitle = if (core.status == "connected") "Envoyer au PC" else "PC non connecté"
            it.updateTile()
        }
    }

    override fun onClick() {
        val intent = Intent(this, ReadClipboardActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }
}

/**
 * Activite transparente : le presse-papiers n'est lisible que lorsque la
 * fenetre a le focus (Android 10+). Lecture, envoi, fermeture.
 */
class ReadClipboardActivity : Activity() {
    private var done = false

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus || done) return
        done = true
        val clip = getSystemService(ClipboardManager::class.java).primaryClip
        val msg = when {
            clip == null || clip.itemCount == 0 -> "Presse-papiers vide."
            isSensitive(clip.description) -> "Contenu sensible ignoré (gestionnaire de mots de passe)."
            else -> {
                val item = clip.getItemAt(0)
                val text = item.coerceToText(this)?.toString() ?: ""
                val html = item.htmlText
                ElyonCore.get(this).sendClip(text, html, "tuile") ?: "Envoyé au PC."
            }
        }
        Toast.makeText(applicationContext, msg, Toast.LENGTH_SHORT).show()
        finish()
    }
}

/** Menu Partager (texte, fichiers) et action sur texte selectionne. */
class ShareReceiverActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val core = ElyonCore.get(this)
        val i = intent
        val msg: String? = when (i.action) {
            Intent.ACTION_PROCESS_TEXT -> i.getCharSequenceExtra(Intent.EXTRA_PROCESS_TEXT)?.toString()
                ?.let { core.sendClip(it, null, "selection") ?: "Envoyé au PC." }
            Intent.ACTION_SEND -> {
                val stream = streamOf(i)
                if (stream != null) core.sendFile(stream) ?: "Envoi du fichier au PC…"
                else i.getStringExtra(Intent.EXTRA_TEXT)?.let { core.sendClip(it, i.getStringExtra(Intent.EXTRA_HTML_TEXT), "partage") ?: "Envoyé au PC." }
            }
            Intent.ACTION_SEND_MULTIPLE -> {
                val uris = streamsOf(i)
                val errors = uris.mapNotNull { core.sendFile(it) }
                errors.firstOrNull() ?: "Envoi de ${uris.size} fichier(s) au PC…"
            }
            else -> null
        }
        android.util.Log.i("Elyon", "partage : " + (msg ?: "rien a envoyer"))
        Toast.makeText(applicationContext, msg ?: "Rien à envoyer.", Toast.LENGTH_SHORT).show()
        finish()
    }

    @Suppress("DEPRECATION")
    private fun streamOf(i: Intent): Uri? =
        if (Build.VERSION.SDK_INT >= 33) i.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java) else i.getParcelableExtra(Intent.EXTRA_STREAM)

    @Suppress("DEPRECATION")
    private fun streamsOf(i: Intent): List<Uri> =
        (if (Build.VERSION.SDK_INT >= 33) i.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java) else i.getParcelableArrayListExtra(Intent.EXTRA_STREAM)) ?: emptyList()
}

/** Actions des notifications : copier la copie du PC, accepter ou refuser un fichier. */
class ActionReceiver : BroadcastReceiver() {
    companion object {
        const val ACTION_COPY = "com.elyon.COPY"
        const val ACTION_ACCEPT = "com.elyon.ACCEPT_FILE"
        const val ACTION_REFUSE = "com.elyon.REFUSE_FILE"
        const val EXTRA_ID = "id"
    }

    override fun onReceive(context: Context, intent: Intent) {
        val core = ElyonCore.get(context)
        when (intent.action) {
            ACTION_COPY -> if (core.applyPendingClip()) {
                Toast.makeText(context.applicationContext, "Copié dans le presse-papiers.", Toast.LENGTH_SHORT).show()
            }
            ACTION_ACCEPT -> intent.getStringExtra(EXTRA_ID)?.let { core.answerFile(it, true) }
            ACTION_REFUSE -> intent.getStringExtra(EXTRA_ID)?.let { core.answerFile(it, false) }
        }
    }
}

/** Redemarrage du telephone : la connexion reprend si un PC est appaire. */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) {
            background.execute { ElyonCore.get(context).start() }
        }
    }
}

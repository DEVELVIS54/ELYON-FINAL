package com.elyon.spike

import android.app.Activity
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.PersistableBundle
import android.os.SystemClock
import android.service.quicksettings.TileService

/** Moment du geste (tuile, partage), pour mesurer le delai jusqu'a l'envoi. */
internal const val EXTRA_T0 = "t0"

/**
 * Tuile des Reglages rapides (declencheur principal du cahier des charges,
 * section 3.7) : un appui ouvre une activite transparente qui lit le
 * presse-papiers. Android 14+ exige un PendingIntent.
 */
class ClipboardTileService : TileService() {
    override fun onClick() {
        val t0 = SystemClock.elapsedRealtime()
        SpikeService.log("tuile : appui")
        val intent = Intent(this, ReadClipboardActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            .putExtra(EXTRA_T0, t0)
        if (Build.VERSION.SDK_INT >= 34) {
            val pi = PendingIntent.getActivity(
                this, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
            )
            startActivityAndCollapse(pi)
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }
}

/**
 * Activite transparente : le presse-papiers n'est lisible que lorsque la
 * fenetre a le focus (Android 10+), donc la lecture a lieu dans
 * onWindowFocusChanged, puis l'activite se ferme.
 */
class ReadClipboardActivity : Activity() {
    private var done = false

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus || done) return
        done = true
        val t0 = intent.getLongExtra(EXTRA_T0, SystemClock.elapsedRealtime())
        val cm = getSystemService(ClipboardManager::class.java)
        val clip = cm.primaryClip
        val desc = clip?.description
        when {
            clip == null || clip.itemCount == 0 -> SpikeService.log("tuile : presse-papiers vide ou illisible")
            isSensitive(desc) -> SpikeService.log("tuile : contenu sensible (EXTRA_IS_SENSITIVE) ignore, non lu")
            else -> {
                val text = clip.getItemAt(0).coerceToText(this).toString()
                SpikeService.log("tuile : lu ${text.length} car. en ${SystemClock.elapsedRealtime() - t0} ms")
                deliver(this, text, "tuile", t0)
            }
        }
        finish()
    }
}

/** Menu Partager et action sur texte selectionne : le texte arrive dans l'intent. */
class ShareActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val t0 = SystemClock.elapsedRealtime()
        val text = when (intent.action) {
            Intent.ACTION_SEND -> intent.getStringExtra(Intent.EXTRA_TEXT)
            Intent.ACTION_PROCESS_TEXT -> intent.getCharSequenceExtra(Intent.EXTRA_PROCESS_TEXT)?.toString()
            else -> null
        }
        if (text.isNullOrEmpty()) {
            SpikeService.log("partage : aucun texte")
        } else {
            deliver(this, text, if (intent.action == Intent.ACTION_SEND) "partage" else "selection", t0)
        }
        finish()
    }
}

/** Appui sur la notification « Copie depuis PC » : ecrit le texte dans le presse-papiers. */
class CopyReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val text = SpikeService.pendingClip ?: return
        val cm = context.getSystemService(ClipboardManager::class.java)
        cm.setPrimaryClip(ClipData.newPlainText("Elyon", text))
        SpikeService.pendingClip = null
        SpikeService.log("notification : ${text.length} car. ecrits dans le presse-papiers Android (en arriere-plan)")
    }
}

internal fun isSensitive(desc: ClipDescription?): Boolean {
    val extras: PersistableBundle = desc?.extras ?: return false
    return if (Build.VERSION.SDK_INT >= 33) {
        extras.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE, false)
    } else {
        extras.getBoolean("android.content.extra.IS_SENSITIVE", false)
    }
}

internal fun deliver(context: Context, text: String, source: String, t0: Long) {
    val svc = SpikeService.instance
    if (svc == null) {
        SpikeService.log("$source : service arrete, copie non envoyee")
        return
    }
    svc.sendClip(text, source, t0)
}

/**
 * Essai uniquement : « adb shell am broadcast -a com.elyon.spike.TRYREAD
 * -n com.elyon.spike/.TryReadReceiver » demande au service de lire le
 * presse-papiers alors que l'application est en arriere-plan.
 */
class TryReadReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val svc = SpikeService.instance
        if (svc == null) SpikeService.log("lecture directe : service arrete") else svc.tryReadLater(0)
    }
}

package com.elyon.notification

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import com.elyon.MainActivity
import com.elyon.R
import com.elyon.entry.ActionReceiver

/**
 * Notifications locales d'Elyon. Contenu masque sur l'ecran verrouille quand
 * les notifications discretes sont actives (cahier des charges 3.8).
 */
class Notifier(context: Context) {
    private val ctx = context.applicationContext
    private val nm = ctx.getSystemService(NotificationManager::class.java)

    companion object {
        const val CH_SERVICE = "service"
        const val CH_CLIP = "clip"
        const val CH_FILES = "files"
        const val ID_SERVICE = 1
        const val ID_CLIP = 2
        private const val ID_FILE_BASE = 100
    }

    init {
        nm.createNotificationChannel(NotificationChannel(CH_SERVICE, "Connexion au PC", NotificationManager.IMPORTANCE_MIN).apply {
            description = "Indique qu'Elyon reste connecté à votre PC."
            setShowBadge(false)
        })
        nm.createNotificationChannel(NotificationChannel(CH_CLIP, "Copies du PC", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "« Copié depuis PC — Appuyer pour copier »"
            lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        })
        nm.createNotificationChannel(NotificationChannel(CH_FILES, "Fichiers", NotificationManager.IMPORTANCE_DEFAULT).apply {
            description = "Réception et envoi de fichiers."
            lockscreenVisibility = Notification.VISIBILITY_PRIVATE
        })
    }

    private fun openApp(): PendingIntent = PendingIntent.getActivity(
        ctx, 0, Intent(ctx, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    private fun action(code: Int, action: String, extra: String? = null): PendingIntent = PendingIntent.getBroadcast(
        ctx, code, Intent(ctx, ActionReceiver::class.java).setAction(action).putExtra(ActionReceiver.EXTRA_ID, extra),
        PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
    )

    fun service(text: String): Notification = Notification.Builder(ctx, CH_SERVICE)
        .setSmallIcon(R.drawable.ic_elyon)
        .setContentTitle("Elyon")
        .setContentText(text)
        .setContentIntent(openApp())
        .setOngoing(true)
        .setShowWhen(false)
        .setVisibility(Notification.VISIBILITY_PUBLIC)
        .build()

    fun updateService(text: String) = nm.notify(ID_SERVICE, service(text))

    /** Flux 4 : appui = copie dans le presse-papiers Android. */
    fun clipFromPc(preview: String, discreet: Boolean) {
        val title = "Copié depuis PC — Appuyer pour copier"
        val public = Notification.Builder(ctx, CH_CLIP)
            .setSmallIcon(R.drawable.ic_elyon)
            .setContentTitle(title)
            .setContentText("Contenu masqué sur l'écran verrouillé")
            .build()
        val n = Notification.Builder(ctx, CH_CLIP)
            .setSmallIcon(R.drawable.ic_elyon)
            .setContentTitle(title)
            .setContentText(preview.take(160))
            .setStyle(Notification.BigTextStyle().bigText(preview.take(600)))
            .setContentIntent(action(1, ActionReceiver.ACTION_COPY))
            .setAutoCancel(true)
            .setCategory(Notification.CATEGORY_MESSAGE)
            .setVisibility(if (discreet) Notification.VISIBILITY_PRIVATE else Notification.VISIBILITY_PUBLIC)
            .setPublicVersion(public)
            .build()
        nm.notify(ID_CLIP, n)
    }

    fun cancelClip() = nm.cancel(ID_CLIP)

    fun askFile(id: String, name: String, size: String) {
        val n = Notification.Builder(ctx, CH_FILES)
            .setSmallIcon(R.drawable.ic_elyon)
            .setContentTitle("Recevoir « $name » ($size) ?")
            .setContentText("Le PC veut envoyer ce fichier vers Téléchargements/Elyon.")
            .setContentIntent(openApp())
            .addAction(Notification.Action.Builder(null, "Accepter", action(id.hashCode() * 2, ActionReceiver.ACTION_ACCEPT, id)).build())
            .addAction(Notification.Action.Builder(null, "Refuser", action(id.hashCode() * 2 + 1, ActionReceiver.ACTION_REFUSE, id)).build())
            .setOngoing(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .build()
        nm.notify(fileId(id), n)
    }

    fun fileProgress(id: String, name: String, done: Long, total: Long, incoming: Boolean) {
        val pct = if (total > 0) (done * 100 / total).toInt() else 100
        val n = Notification.Builder(ctx, CH_FILES)
            .setSmallIcon(R.drawable.ic_elyon)
            .setContentTitle(if (incoming) "Réception de « $name »" else "Envoi de « $name »")
            .setContentText("$pct %")
            .setProgress(100, pct, false)
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .build()
        nm.notify(fileId(id), n)
    }

    fun fileDone(id: String, title: String, text: String) {
        val n = Notification.Builder(ctx, CH_FILES)
            .setSmallIcon(R.drawable.ic_elyon)
            .setContentTitle(title)
            .setContentText(text)
            .setContentIntent(openApp())
            .setAutoCancel(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .build()
        nm.notify(fileId(id), n)
    }

    private fun fileId(id: String) = ID_FILE_BASE + (id.hashCode() and 0xffff)
}

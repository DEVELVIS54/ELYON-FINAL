package com.elyon.service

import android.app.Service
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import com.elyon.notification.Notifier

/**
 * Service de premier plan (cahier des charges 3.7) : garde le processus et la
 * connexion au PC pendant que l'interface est fermee. Type « specialUse » :
 * « dataSync » est limite a 6 h par jour sur Android 15 (Sprint 0). Aucun
 * wakelock permanent, aucun minuteur actif en dehors du keepalive.
 */
class ElyonService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val core = ElyonCore.get(this)
        val n = core.notifier.service(if (core.status == "connected") "Connecté au PC" else "Connexion au PC…")
        if (Build.VERSION.SDK_INT >= 34) {
            startForeground(Notifier.ID_SERVICE, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(Notifier.ID_SERVICE, n)
        }
        if (!core.isPaired) {
            stopSelf()
            return START_NOT_STICKY
        }
        // Pas core.start() : il redemarrerait ce service (boucle).
        core.ensureConnection()
        return START_STICKY
    }
}

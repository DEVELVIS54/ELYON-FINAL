package com.elyon.service

import android.app.Service
import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Message
import android.os.Messenger
import android.os.ParcelFileDescriptor
import android.os.RemoteException
import android.util.Log
import com.elyon.ipc.CoreIpc
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors

/**
 * Service de liaison (non exporte) du processus principal : recoit les
 * actions de l'interface (processus « :ui ») et lui pousse l'etat du coeur a
 * chaque changement. Les actions bloquantes (appairage, reseau) tournent sur
 * un fil dedie, jamais sur le fil principal.
 */
class CoreBridgeService : Service() {
    private val main = Handler(Looper.getMainLooper())
    private val exec = Executors.newSingleThreadExecutor { Thread(it, "elyon-bridge").apply { isDaemon = true } }
    private val clients = CopyOnWriteArrayList<Messenger>()
    private lateinit var core: ElyonCore

    private var pushScheduled = false
    private val pushState = Runnable {
        pushScheduled = false
        if (clients.isEmpty()) return@Runnable
        val json = CoreIpc.encode(core.state())
        for (c in clients) sendState(c, json)
    }

    // Les changements rapproches (progression d'un transfert) sont regroupes :
    // au plus un envoi d'etat toutes les 50 ms.
    private val listener: () -> Unit = {
        main.post {
            if (!pushScheduled) {
                pushScheduled = true
                main.postDelayed(pushState, 50)
            }
        }
    }

    private val messenger = Messenger(Handler(Looper.getMainLooper()) { msg -> handle(msg); true })

    override fun onCreate() {
        super.onCreate()
        core = ElyonCore.get(this)
        core.addListener(listener)
    }

    override fun onBind(intent: Intent?): IBinder = messenger.binder

    override fun onDestroy() {
        core.removeListener(listener)
        main.removeCallbacks(pushState)
        clients.clear()
        exec.shutdown()
        super.onDestroy()
    }

    private fun handle(msg: Message) {
        val replyTo = msg.replyTo
        when (msg.what) {
            CoreIpc.MSG_SUBSCRIBE -> if (replyTo != null) {
                clients.addIfAbsent(replyTo)
                exec.execute { sendState(replyTo, CoreIpc.encode(core.state())) }
            }
            CoreIpc.MSG_UNSUBSCRIBE -> clients.remove(replyTo)
            CoreIpc.MSG_CALL -> {
                // Le message est recycle au retour : tout est extrait maintenant.
                val id = msg.arg1
                val data = msg.data
                val method = data.getString(CoreIpc.K_METHOD) ?: return
                val args = CoreIpc.decode(data.getString(CoreIpc.K_ARGS)) as? Map<*, *> ?: emptyMap<String, Any?>()
                val fd = fdOf(data)
                exec.execute {
                    val r = try {
                        call(method, args, fd)
                    } catch (e: IllegalArgumentException) {
                        e.message
                    } catch (e: Exception) {
                        Log.w("Elyon", "action $method : ${e.message}")
                        "Erreur : ${e.message}"
                    }
                    if (replyTo != null) {
                        val m = Message.obtain(null, CoreIpc.MSG_RESULT, id, 0)
                        m.data = Bundle().apply { putString(CoreIpc.K_RESULT, CoreIpc.encode(r)) }
                        try { replyTo.send(m) } catch (_: RemoteException) { clients.remove(replyTo) }
                    }
                }
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun fdOf(data: Bundle): ParcelFileDescriptor? =
        if (Build.VERSION.SDK_INT >= 33) data.getParcelable(CoreIpc.K_FD, ParcelFileDescriptor::class.java)
        else data.getParcelable(CoreIpc.K_FD)

    private fun call(method: String, a: Map<*, *>, fd: ParcelFileDescriptor?): Any? {
        fun s(k: String) = a[k] as? String ?: ""
        if (fd != null && method != "sendFile") fd.close()
        return when (method) {
            "start" -> { core.start(); null }
            "kick" -> { core.kick(); null }
            "state" -> core.state()
            "pair" -> core.pair(s("uri"))
            "sendClip" -> core.sendClip(s("text"), a["html"] as? String, "application")
            "useHistory" -> core.useHistory(s("id"))
            "deleteHistory" -> core.history.remove(s("id"))
            "clearHistory" -> { core.history.clear(); null }
            "answerFile" -> { core.answerFile(s("id"), a["accept"] == true); null }
            "unpair" -> { core.unpair(); null }
            "reconnect" -> { core.start(); core.kick(); null }
            "updateSettings" -> { core.updateSettings(a); null }
            "sendFile" -> {
                if (fd == null) return "Lecture du fichier impossible."
                core.sendFile(s("name").ifEmpty { "fichier" }, (a["size"] as? Number)?.toLong() ?: -1L, fd)
            }
            else -> "Action inconnue : $method"
        }
    }

    private fun sendState(c: Messenger, json: String) {
        val m = Message.obtain(null, CoreIpc.MSG_STATE)
        m.data = Bundle().apply { putString(CoreIpc.K_RESULT, json) }
        try {
            c.send(m)
        } catch (_: RemoteException) {
            clients.remove(c) // interface fermee ou processus tue
        }
    }
}

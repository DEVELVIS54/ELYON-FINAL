package com.elyon.ipc

import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.Message
import android.os.Messenger
import android.os.ParcelFileDescriptor
import android.os.RemoteException
import com.elyon.service.CoreBridgeService

/**
 * Cote interface (processus « :ui ») du protocole [CoreIpc] : lie le service
 * du coeur, met les actions en file tant que la liaison n'est pas etablie et
 * rappelle [onState] a chaque etat recu. Tout se passe sur le fil principal.
 */
class CoreClient(private val ctx: Context, private val onState: (Map<*, *>) -> Unit) {
    private class Pending(val msg: Message, val fd: ParcelFileDescriptor?)

    private val incoming = Messenger(Handler(Looper.getMainLooper()) { msg -> receive(msg); true })
    private val queue = ArrayList<Pending>()
    private val callbacks = HashMap<Int, (Any?) -> Unit>()
    private var nextId = 1
    private var service: Messenger? = null
    private var bound = false

    var lastState: Map<*, *>? = null
        private set

    private val conn = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, binder: IBinder?) {
            val s = Messenger(binder)
            service = s
            send(Message.obtain(null, CoreIpc.MSG_SUBSCRIBE), null)
            val waiting = ArrayList(queue)
            queue.clear()
            waiting.forEach { send(it.msg, it.fd) }
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            // Le processus du coeur s'est arrete : Android le relance et rappelle
            // onServiceConnected. Les actions en cours sont perdues.
            service = null
            val lost = HashMap(callbacks)
            callbacks.clear()
            lost.values.forEach { it("Service Elyon redémarré, réessayez.") }
        }
    }

    fun bind() {
        if (!bound) bound = ctx.bindService(Intent(ctx, CoreBridgeService::class.java), conn, Context.BIND_AUTO_CREATE)
    }

    fun unbind() {
        if (!bound) return
        service?.let { runCatching { it.send(Message.obtain(null, CoreIpc.MSG_UNSUBSCRIBE).apply { replyTo = incoming }) } }
        ctx.unbindService(conn)
        bound = false
        service = null
        queue.forEach { it.fd?.close() }
        queue.clear()
        callbacks.clear()
    }

    /**
     * Appelle une action du coeur. [fd] (fichier a envoyer) est ferme ici une
     * fois transmis : le service en recoit sa propre copie.
     */
    fun call(method: String, args: Map<String, Any?>? = null, fd: ParcelFileDescriptor? = null, cb: ((Any?) -> Unit)? = null) {
        val id = nextId++
        if (cb != null) callbacks[id] = cb
        val m = Message.obtain(null, CoreIpc.MSG_CALL, id, 0)
        m.data = Bundle().apply {
            putString(CoreIpc.K_METHOD, method)
            putString(CoreIpc.K_ARGS, CoreIpc.encode(args ?: emptyMap<String, Any?>()))
            if (fd != null) putParcelable(CoreIpc.K_FD, fd)
        }
        if (service == null) queue.add(Pending(m, fd)) else send(m, fd)
    }

    private fun send(m: Message, fd: ParcelFileDescriptor?) {
        m.replyTo = incoming
        val s = service
        if (s == null) {
            queue.add(Pending(m, fd))
            return
        }
        try {
            s.send(m)
        } catch (_: RemoteException) {
            callbacks.remove(m.arg1)?.invoke("Service Elyon indisponible.")
        } finally {
            fd?.close()
        }
    }

    private fun receive(msg: Message) {
        when (msg.what) {
            CoreIpc.MSG_RESULT -> callbacks.remove(msg.arg1)?.invoke(CoreIpc.decode(msg.data.getString(CoreIpc.K_RESULT)))
            CoreIpc.MSG_STATE -> (CoreIpc.decode(msg.data.getString(CoreIpc.K_RESULT)) as? Map<*, *>)?.let {
                lastState = it
                onState(it)
            }
        }
    }
}

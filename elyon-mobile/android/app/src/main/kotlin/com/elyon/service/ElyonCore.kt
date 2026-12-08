package com.elyon.service

import android.annotation.SuppressLint
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.Uri
import android.os.BatteryManager
import android.os.Handler
import android.os.Looper
import android.os.PowerManager
import android.provider.OpenableColumns
import android.util.Log
import com.elyon.core.clip.ClipPayload
import com.elyon.core.crypto.Vault
import com.elyon.core.history.History
import com.elyon.core.net.DialConfig
import com.elyon.core.net.Discovery
import com.elyon.core.net.Handshake
import com.elyon.core.net.NetException
import com.elyon.core.net.PeerConnection
import com.elyon.core.net.Reconnector
import com.elyon.core.pairing.PairingUri
import com.elyon.core.protocol.FrameType
import com.elyon.core.protocol.Message
import com.elyon.core.transfer.TransferFrames
import com.elyon.core.transfer.TransferManager
import com.elyon.notification.Notifier
import java.net.InetSocketAddress
import java.security.MessageDigest
import java.util.UUID
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors

/**
 * Coeur d'Elyon sur Android (un seul objet pour l'application) : appairage,
 * connexion persistante au PC, presse-papiers dans les deux sens, historique
 * en RAM, fichiers, modes d'energie. L'interface Flutter ne fait que lire
 * l'etat (state()) et appeler des actions : elle ne contient ni reseau ni
 * cryptographie (cahier des charges 8).
 */
@SuppressLint("StaticFieldLeak") // contexte d'application uniquement
class ElyonCore private constructor(context: Context) {
    companion object {
        private const val TAG = "Elyon"
        const val VERSION = "0.6.0"
        private const val ECHO_WINDOW_MS = 400L
        private const val PING_ACTIVE_MS = 15_000L
        private const val PING_SAVER_MS = 30_000L // reste sous les 45 s d'inactivite toleres par le PC

        @Volatile private var instance: ElyonCore? = null

        fun get(context: Context): ElyonCore =
            instance ?: synchronized(this) { instance ?: ElyonCore(context).also { instance = it } }
    }

    val app: Context = context.applicationContext
    val settings = Settings(app)
    val notifier = Notifier(app)
    private val vault = Vault(app)
    private val prefs = app.getSharedPreferences("elyon_peer", Context.MODE_PRIVATE)
    private val main = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor { Thread(it, "elyon-core").apply { isDaemon = true } }
    private val io = Executors.newCachedThreadPool { Thread(it, "elyon-io").apply { isDaemon = true } }
    private val listeners = CopyOnWriteArrayList<() -> Unit>()

    val history = History(ttlMs = settings.historyTtlMs, onChange = { changed() })
    private val transfers = TransferManager(MediaStoreSink(app), TransferEvents(), { t, p -> sendFrame(t, p) }, settings.autoAcceptMaxBytes)
    private val pendingAsks = HashMap<String, (Boolean) -> Unit>()
    private val activeTransfers = LinkedHashMap<String, Map<String, Any>>()

    /** Serialise la creation de la boucle de reconnexion (appairage, service, interface). */
    private val connLock = Any()
    @Volatile private var conn: PeerConnection? = null
    @Volatile private var reconnector: Reconnector? = null
    @Volatile var status: String = "idle" // idle, connecting, connected, waiting, pairing, error
        private set
    @Volatile var lastError: String? = null
        private set
    @Volatile private var pendingClip: Pair<String, String?>? = null
    @Volatile private var echoHash: String? = null
    @Volatile private var echoAt = 0L
    @Volatile var saverMode = false
        private set

    // ---- Identite et appairage -------------------------------------------

    val phoneUuid: String
        get() = prefs.getString("phone_uuid", null) ?: Handshake.newUuid().also { prefs.edit().putString("phone_uuid", it).apply() }

    val pcUuid: String? get() = prefs.getString("pc_uuid", null)
    val isPaired: Boolean get() = pcUuid != null && vault.has("kmaster/$pcUuid")
    private val lastAddress: InetSocketAddress?
        get() {
            val h = prefs.getString("pc_host", null) ?: return null
            return InetSocketAddress(h, prefs.getInt("pc_port", 41234))
        }

    /**
     * Appairage par l'URI du QR code. Bloquant : appele hors du fil principal.
     * Renvoie null en cas de succes, sinon un message pour l'utilisateur.
     */
    fun pair(uri: String): String? {
        val offer = try {
            PairingUri.parse(uri.trim())
        } catch (e: Exception) {
            return "QR code invalide : ce n'est pas un code d'appairage Elyon."
        }
        stopConnection()
        setStatus("pairing", null)
        try {
            val c = PeerConnection.dial(offer.ip, offer.port, DialConfig(phoneUuid, offer.deviceUuid, offer.key, offer.token), ConnListener())
            vault.put("kmaster/${offer.deviceUuid}", offer.key)
            pcUuid?.takeIf { it != offer.deviceUuid }?.let { vault.delete("kmaster/$it") }
            prefs.edit()
                .putString("pc_uuid", offer.deviceUuid)
                .putString("pc_host", offer.ip)
                .putInt("pc_port", offer.port)
                .apply()
            // La boucle de reconnexion prend la connexion d'appairage AVANT le
            // demarrage du service : sinon le service, ne voyant aucune boucle,
            // en creerait une seconde qui remplacerait cette connexion.
            synchronized(connLock) {
                startReconnector(c, InetSocketAddress(offer.ip, offer.port))
                onConnected(c)
            }
            startService()
            return null
        } catch (e: NetException) {
            setStatus(if (isPaired) "waiting" else "idle", e.message)
            if (isPaired) startReconnector(null, lastAddress)
            return when (e) {
                is com.elyon.core.net.PairingClosedException -> "Le QR code a expiré : générez-en un nouveau sur le PC."
                is com.elyon.core.net.BadTokenException -> "Jeton refusé par le PC. Générez un nouveau QR code."
                is com.elyon.core.net.PairingRefusedException -> "Appairage refusé (QR code expiré, annulé ou verrouillé)."
                is com.elyon.core.net.PeerMismatchException -> "Un autre PC répond à cette adresse."
                else -> "Appairage impossible : ${e.message}"
            }
        } catch (e: Exception) {
            setStatus("idle", e.message)
            return "PC injoignable (${offer.ip}:${offer.port}). Vérifiez que le téléphone et le PC sont sur le même réseau et que le pare-feu autorise Elyon."
        } finally {
            offer.zeroize()
        }
    }

    /** Oublie le PC : supprime la cle et coupe la connexion. */
    fun unpair() {
        stopConnection()
        pcUuid?.let { vault.delete("kmaster/$it") }
        prefs.edit().remove("pc_uuid").remove("pc_host").remove("pc_port").apply()
        history.clear()
        app.stopService(Intent(app, ElyonService::class.java))
        setStatus("idle", null)
    }

    // ---- Connexion -------------------------------------------------------

    /** Demarre le service et la reconnexion si un PC est appaire. */
    fun start() {
        if (!isPaired || status == "pairing") return
        startService()
        ensureConnection()
    }

    /** Lance la boucle de reconnexion si besoin (appele aussi par le service, sans le redemarrer). */
    fun ensureConnection() {
        if (!isPaired || status == "pairing") return
        synchronized(connLock) {
            if (reconnector == null) startReconnector(null, lastAddress) else reconnector?.kick()
        }
    }

    private fun startService() {
        try {
            app.startForegroundService(Intent(app, ElyonService::class.java))
        } catch (e: Exception) {
            Log.w(TAG, "service non demarre : ${e.message}")
        }
    }

    private fun startReconnector(current: PeerConnection?, address: InetSocketAddress?) {
        val pc = pcUuid ?: return
        reconnector?.stop()
        val r = Reconnector(
            dialer = { addr ->
                val key = vault.get("kmaster/$pc") ?: throw com.elyon.core.net.UnknownPeerException()
                try {
                    PeerConnection.dial(addr.hostString, addr.port, DialConfig(phoneUuid, pc, key), ConnListener())
                } finally {
                    key.fill(0)
                }
            },
            finder = Discovery(app),
            pcUuid = pc,
            initialAddress = address,
            events = object : Reconnector.Events {
                override fun onConnecting(address: InetSocketAddress) = setStatus("connecting", null)
                override fun onConnected(conn: PeerConnection, address: InetSocketAddress) {
                    prefs.edit().putString("pc_host", address.hostString).putInt("pc_port", address.port).apply()
                    onConnected(conn)
                }
                override fun onWaiting(delayMs: Long, lastError: Exception?) =
                    setStatus("waiting", lastError?.message?.removePrefix("net: "))
                override fun onPermanentFailure(e: NetException) {
                    setStatus("error", "Le PC ne reconnaît plus ce téléphone : appairez-le à nouveau.")
                    if (e is com.elyon.core.net.UnknownPeerException) {
                        pcUuid?.let { vault.delete("kmaster/$it") }
                        prefs.edit().remove("pc_uuid").apply()
                    }
                }
            },
        )
        reconnector = r
        if (current != null) {
            // Connexion issue de l'appairage : la boucle prend le relais a sa fermeture.
            r.adopt(current, address)
        }
        r.start()
    }

    private fun onConnected(c: PeerConnection) {
        conn = c
        c.pingIntervalMs = if (saverMode) PING_SAVER_MS else PING_ACTIVE_MS
        setStatus("connected", null)
    }

    private fun stopConnection() = synchronized(connLock) {
        reconnector?.stop()
        reconnector = null
        conn?.close()
        conn = null
        transfers.peerGone()
    }

    /** Changement de reseau, retour au premier plan : nouvel essai immediat. */
    fun kick() = reconnector?.kick()

    private inner class ConnListener : PeerConnection.Listener {
        override fun onMessage(conn: PeerConnection, m: Message) {
            when (m.type) {
                FrameType.CLIP_TEXT, FrameType.CLIP_RICH_TEXT -> onRemoteClip(m)
                else -> if (!transfers.handle(m.type, m.payload)) Log.i(TAG, "trame 0x%02x ignoree".format(m.type))
            }
        }

        override fun onClosed(conn: PeerConnection, cause: Exception?) {
            if (this@ElyonCore.conn === conn) {
                this@ElyonCore.conn = null
                transfers.peerGone()
                setStatus("waiting", cause?.message?.removePrefix("net: ")?.removePrefix("protocol: "))
            }
            reconnector?.connectionClosed(conn)
        }
    }

    private fun sendFrame(type: Int, payload: ByteArray) {
        val c = conn ?: throw java.io.IOException("PC non connecté")
        c.send(type, payload)
    }

    // ---- Presse-papiers --------------------------------------------------

    /** Flux 4 : copie recue du PC, proposee par notification. */
    private fun onRemoteClip(m: Message) {
        if (settings.direction == "phone-to-pc") return
        val d = try {
            ClipPayload.decode(m.type, m.payload)
        } catch (e: Exception) {
            Log.i(TAG, "copie du PC rejetee : ${e.message}")
            return
        }
        val html = if (settings.richText) d.html else null
        if (d.text.isEmpty() && html == null) return
        history.add(UUID.randomUUID().toString(), History.Origin.PC, d.text, html)
        pendingClip = d.text to html
        val preview = d.text.ifEmpty { "[Texte enrichi]" }
        notifier.clipFromPc(preview, settings.discreetNotifications)
        changed()
    }

    /** Appui sur la notification : ecrit la derniere copie du PC dans le presse-papiers. */
    fun applyPendingClip(): Boolean {
        val (text, html) = pendingClip ?: return false
        pendingClip = null
        writeClipboard(text, html)
        notifier.cancelClip()
        return true
    }

    /** Ecrit dans le presse-papiers Android et arme l'anti-echo (400 ms). */
    fun writeClipboard(text: String, html: String?) {
        val cm = app.getSystemService(ClipboardManager::class.java)
        val clip = if (html != null) ClipData.newHtmlText("Elyon", text, html) else ClipData.newPlainText("Elyon", text)
        echoHash = fingerprint(text, html)
        echoAt = System.currentTimeMillis()
        main.post { cm.setPrimaryClip(clip) }
    }

    /**
     * Flux 2 : copie du telephone envoyee au PC (tuile, partage, interface).
     * Renvoie null si elle est partie, sinon la raison.
     */
    fun sendClip(text: String, html: String?, source: String): String? {
        if (settings.direction == "pc-to-phone") return "Synchronisation vers le PC désactivée dans les réglages."
        val cleanText = ClipPayload.normalize(text)
        val cleanHtml = if (settings.richText) html?.let { com.elyon.core.clip.HtmlSanitizer.sanitize(it) }?.ifEmpty { null } else null
        if (cleanText.isEmpty() && cleanHtml == null) return "Presse-papiers vide."
        // Anti-echo : une copie identique a celle qu'Elyon vient d'ecrire n'est pas renvoyee.
        if (fingerprint(cleanText, cleanHtml) == echoHash && System.currentTimeMillis() - echoAt < ECHO_WINDOW_MS) return null
        echoHash = null
        val enc = try {
            ClipPayload.encode(cleanText, cleanHtml)
        } catch (e: Exception) {
            return "Contenu trop volumineux (1 Mio au plus)."
        }
        history.add(UUID.randomUUID().toString(), History.Origin.PHONE, cleanText, cleanHtml)
        val c = conn ?: return "PC non connecté : la copie est gardée dans l'historique."
        // Le reseau est interdit sur le fil principal (tuile, partage) : envoi en arriere-plan.
        worker.execute {
            try {
                c.send(enc.frameType, enc.payload)
                Log.i(TAG, "copie envoyee au PC via $source (${enc.payload.size} octets)")
            } catch (e: Exception) {
                Log.i(TAG, "envoi impossible : ${e.message}")
            }
        }
        return null
    }

    /** Remet un element de l'historique dans le presse-papiers et l'envoie au PC. */
    fun useHistory(id: String): String? {
        val item = history.list().firstOrNull { it.id == id } ?: return "Élément introuvable."
        val text = item.text()
        val html = item.html()
        writeClipboard(text, html)
        if (settings.direction != "pc-to-phone") {
            val enc = runCatching { ClipPayload.encode(text, html) }.getOrNull() ?: return null
            history.add(UUID.randomUUID().toString(), History.Origin.PHONE, text, html)
            conn?.let { c -> worker.execute { runCatching { c.send(enc.frameType, enc.payload) } } }
        }
        return null
    }

    private fun fingerprint(text: String, html: String?): String {
        val md = MessageDigest.getInstance("SHA-256")
        md.update(text.ifEmpty { html ?: "" }.toByteArray())
        return md.digest().joinToString("") { "%02x".format(it) }
    }

    // ---- Fichiers --------------------------------------------------------

    /** Envoie un fichier choisi ou partage (en arriere-plan). */
    fun sendFile(uri: Uri): String? {
        if (conn == null) return "PC non connecté."
        val cr = app.contentResolver
        var name: String? = null
        var size = -1L
        try {
            cr.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use {
                if (it.moveToFirst()) {
                    if (!it.isNull(0)) name = it.getString(0)
                    if (!it.isNull(1)) size = it.getLong(1)
                }
            }
        } catch (e: Exception) {
            Log.i(TAG, "metadonnees du fichier indisponibles : ${e.message}")
        }
        // L'autorisation de lecture d'un fichier partage est temporaire et liee a
        // l'activite qui l'a recu : le fichier est ouvert tout de suite, avant que
        // cette activite se ferme, puis lu en arriere-plan.
        val pfd = try {
            cr.openFileDescriptor(uri, "r") ?: return "Lecture du fichier impossible."
        } catch (e: Exception) {
            Log.i(TAG, "ouverture du fichier partage impossible : ${e.message}")
            return "Lecture du fichier impossible."
        }
        return sendFile(name ?: uri.lastPathSegment?.substringAfterLast('/') ?: "fichier", size, pfd)
    }

    /**
     * Envoie un fichier deja ouvert (descripteur recu de l'interface, qui tourne
     * dans un autre processus). Le descripteur est ferme ici dans tous les cas.
     */
    fun sendFile(fileName: String, knownSize: Long, pfd: android.os.ParcelFileDescriptor): String? {
        if (conn == null) {
            pfd.close()
            return "PC non connecté."
        }
        var size = knownSize
        if (size < 0) size = pfd.statSize // taille reelle si le fournisseur ne l'a pas donnee
        if (size < 0) {
            pfd.close()
            return "Taille du fichier inconnue."
        }
        val input = android.os.ParcelFileDescriptor.AutoCloseInputStream(pfd)
        Log.i(TAG, "envoi d'un fichier au PC (${TransferFrames.formatSize(size)})")
        io.execute {
            try {
                transfers.sendFile(fileName, size) { input }
            } finally {
                runCatching { input.close() }
            }
        }
        return null
    }

    fun answerFile(id: String, accept: Boolean) {
        val reply = synchronized(pendingAsks) { pendingAsks.remove(id) } ?: return
        io.execute { reply(accept) } // cree le fichier et repond au PC : hors du fil principal
        changed()
    }

    private inner class TransferEvents : TransferManager.Events {
        override fun askAccept(id: String, name: String, size: Long, reply: (Boolean) -> Unit) {
            synchronized(pendingAsks) { pendingAsks[id] = reply }
            track(id, name, 0, size, true, "ask")
            notifier.askFile(id, name, TransferFrames.formatSize(size))
        }

        override fun onProgress(id: String, name: String, done: Long, total: Long, incoming: Boolean) {
            track(id, name, done, total, incoming, "running")
            notifier.fileProgress(id, name, done, total, incoming)
        }

        override fun onReceived(id: String, name: String, location: String, size: Long) {
            Log.i(TAG, "fichier recu du PC (${TransferFrames.formatSize(size)})")
            track(id, name, size, size, true, "done")
            notifier.fileDone(id, "Fichier reçu", location)
        }

        override fun onSent(id: String, name: String, size: Long) {
            Log.i(TAG, "fichier envoye au PC (${TransferFrames.formatSize(size)})")
            track(id, name, size, size, false, "done")
            notifier.fileDone(id, "Fichier envoyé au PC", name)
        }

        override fun onFailed(id: String, name: String, reason: Int, incoming: Boolean) {
            Log.i(TAG, (if (incoming) "reception" else "envoi") + " interrompu : " + TransferFrames.Reason.text(reason))
            synchronized(pendingAsks) { pendingAsks.remove(id) }
            track(id, name, 0, 0, incoming, "failed:" + TransferFrames.Reason.text(reason))
            notifier.fileDone(id, if (incoming) "Réception interrompue" else "Envoi interrompu", "« $name » : ${TransferFrames.Reason.text(reason)}")
        }

        private fun track(id: String, name: String, done: Long, total: Long, incoming: Boolean, state: String) {
            synchronized(activeTransfers) {
                activeTransfers.remove(id)
                activeTransfers[id] = mapOf("id" to id, "name" to name, "done" to done, "total" to total, "incoming" to incoming, "state" to state)
                while (activeTransfers.size > 8) activeTransfers.remove(activeTransfers.keys.first())
            }
            changed()
        }
    }

    // ---- Modes d'energie (cahier des charges 3.7) -------------------------

    private val powerReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) = updatePowerMode()
    }

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            // Nouveau reseau (Wi-Fi, point d'acces) : derniere adresse puis mDNS.
            reconnector?.kick()
        }
    }

    init {
        app.registerReceiver(powerReceiver, IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_SCREEN_OFF)
            addAction(Intent.ACTION_POWER_CONNECTED)
            addAction(Intent.ACTION_POWER_DISCONNECTED)
        })
        app.getSystemService(ConnectivityManager::class.java)?.registerDefaultNetworkCallback(networkCallback)
        updatePowerMode()
    }

    /** Actif : ecran allume ou en charge ; Econome : ecran eteint sur batterie. */
    private fun updatePowerMode() {
        val pm = app.getSystemService(PowerManager::class.java)
        val bm = app.getSystemService(BatteryManager::class.java)
        val saver = !pm.isInteractive && !(bm?.isCharging ?: false)
        if (saver != saverMode) {
            saverMode = saver
            conn?.pingIntervalMs = if (saver) PING_SAVER_MS else PING_ACTIVE_MS
            changed()
        }
    }

    fun isIgnoringBatteryOptimizations(): Boolean =
        app.getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(app.packageName)

    // ---- Reglages --------------------------------------------------------

    fun updateSettings(m: Map<*, *>) {
        settings.update(m)
        history.ttlMs = settings.historyTtlMs
        transfers.autoAcceptMaxBytes = settings.autoAcceptMaxBytes
        changed()
    }

    // ---- Etat pour l'interface -------------------------------------------

    fun addListener(l: () -> Unit) = listeners.add(l)
    fun removeListener(l: () -> Unit) = listeners.remove(l)

    @Volatile private var lastServiceText: String? = null
    @Volatile private var lastLoggedStatus: String? = null

    private fun setStatus(s: String, err: String?) {
        status = s
        lastError = err
        val text = when (s) {
            "connected" -> "Connecté au PC" + (conn?.remote?.let { " ($it)" } ?: "")
            "connecting", "pairing" -> "Connexion au PC…"
            "waiting" -> "PC hors de portée — nouvel essai automatique"
            "error" -> "Appairage à refaire"
            else -> "Non connecté"
        }
        // Android jette les notifications d'une application qui en publie plus
        // de 5 par seconde : la notification du service n'est mise a jour que
        // si son texte change (sinon « Copie depuis PC » peut etre perdue).
        if (isPaired && text != lastServiceText) {
            lastServiceText = text
            runCatching { notifier.updateService(text) }
        }
        if (s != lastLoggedStatus) {
            lastLoggedStatus = s
            Log.i(TAG, "etat : $s" + (err?.let { " ($it)" } ?: ""))
        }
        changed()
    }

    private fun changed() {
        main.post { listeners.forEach { runCatching { it() } } }
    }

    /** Etat complet (types simples, transmis tel quel a Flutter). */
    fun state(): Map<String, Any?> {
        val items = history.list().map {
            mapOf(
                "id" to it.id,
                "origin" to if (it.origin == History.Origin.PC) "pc" else "phone",
                "kind" to if (it.html() != null) "rich" else "text",
                "preview" to it.text().take(280).ifEmpty { "[Texte enrichi]" },
                "size" to it.size,
                "time_ms" to it.addedAt,
                "expires_ms" to history.expiresAt(it),
            )
        }
        val transfersList = synchronized(activeTransfers) { activeTransfers.values.toList().reversed() }
        return mapOf(
            "version" to VERSION,
            "paired" to isPaired,
            "pc_uuid" to pcUuid,
            "phone_uuid" to phoneUuid,
            "status" to status,
            "error" to lastError,
            "address" to (conn?.remote ?: lastAddress?.let { "${it.hostString}:${it.port}" }),
            "saver" to saverMode,
            "battery_exempt" to isIgnoringBatteryOptimizations(),
            "history" to items,
            "history_max" to 10,
            "transfers" to transfersList,
            "settings" to settings.toMap(),
        )
    }
}

package com.elyon

import android.Manifest
import android.app.StatusBarManager
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.Process
import android.provider.OpenableColumns
import android.provider.Settings as AndroidSettings
import com.elyon.entry.ClipboardTileService
import com.elyon.entry.ScanActivity
import com.elyon.entry.isSensitive
import com.elyon.ipc.CoreClient
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.EventChannel
import io.flutter.plugin.common.MethodChannel

/**
 * Activite Flutter, dans son propre processus (« :ui »). Flutter n'affiche
 * que l'interface : chaque action part vers le coeur (processus principal)
 * par [CoreClient] ; l'etat revient par le canal « elyon/state ».
 *
 * Gestion memoire : le moteur Flutter (environ 50 Mo) ne vit que dans ce
 * processus. Une minute apres que l'interface a quitte l'ecran, le processus
 * se termine ; le service reste seul, sans Flutter. Android recree l'activite
 * a l'identique quand l'utilisateur revient.
 */
class MainActivity : FlutterActivity() {
    private val main = Handler(Looper.getMainLooper())
    private var pendingScan: MethodChannel.Result? = null
    private var pendingFiles: MethodChannel.Result? = null
    private var events: EventChannel.EventSink? = null
    private val client = CoreClient(this) { st -> events?.success(st) }

    companion object {
        private const val REQ_SCAN = 41
        private const val REQ_FILES = 42
        private const val REQ_NOTIF = 43
        /** Delai avant de liberer le processus de l'interface hors de l'ecran. */
        const val RELEASE_UI_MS = 60_000L
    }

    private val releaseUi = Runnable {
        if (pendingScan != null || pendingFiles != null) return@Runnable // scan ou choix de fichier en cours
        client.unbind()
        Process.killProcess(Process.myPid())
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        client.bind()
        client.call("start")
    }

    override fun onStart() {
        super.onStart()
        main.removeCallbacks(releaseUi)
    }

    override fun onResume() {
        super.onResume()
        client.call("kick") // retour au premier plan : reconnexion immediate si besoin
    }

    override fun onStop() {
        super.onStop()
        if (!isChangingConfigurations) main.postDelayed(releaseUi, RELEASE_UI_MS)
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        val messenger = flutterEngine.dartExecutor.binaryMessenger

        EventChannel(messenger, "elyon/state").setStreamHandler(object : EventChannel.StreamHandler {
            override fun onListen(arguments: Any?, sink: EventChannel.EventSink) {
                events = sink
                client.lastState?.let { sink.success(it) }
            }

            override fun onCancel(arguments: Any?) {
                events = null
            }
        })

        MethodChannel(messenger, "elyon/core").setMethodCallHandler { call, result ->
            fun core(method: String, args: Map<String, Any?>? = null) = client.call(method, args) { result.success(it) }
            when (call.method) {
                "state" -> core("state")
                "scan" -> {
                    pendingScan = result
                    @Suppress("DEPRECATION")
                    startActivityForResult(Intent(this, ScanActivity::class.java), REQ_SCAN)
                }
                "pairUri" -> core("pair", mapOf("uri" to (call.argument<String>("uri") ?: "")))
                "sendClipboard" -> {
                    // Lecture ici : seule l'activite au premier plan peut lire le presse-papiers.
                    val clip = getSystemService(ClipboardManager::class.java).primaryClip
                    when {
                        clip == null || clip.itemCount == 0 -> result.success("Presse-papiers vide.")
                        isSensitive(clip.description) -> result.success("Contenu sensible ignoré (gestionnaire de mots de passe).")
                        else -> {
                            val item = clip.getItemAt(0)
                            core("sendClip", mapOf("text" to (item.coerceToText(this)?.toString() ?: ""), "html" to item.htmlText))
                        }
                    }
                }
                "useHistory" -> core("useHistory", mapOf("id" to call.argument<String>("id")))
                "deleteHistory" -> core("deleteHistory", mapOf("id" to call.argument<String>("id")))
                "clearHistory" -> core("clearHistory")
                "pickFiles" -> {
                    pendingFiles = result
                    @Suppress("DEPRECATION")
                    startActivityForResult(
                        Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*")
                            .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), REQ_FILES,
                    )
                }
                "answerFile" -> core("answerFile", mapOf("id" to call.argument<String>("id"), "accept" to (call.argument<Boolean>("accept") == true)))
                "unpair" -> core("unpair")
                "reconnect" -> core("reconnect")
                "updateSettings" -> {
                    @Suppress("UNCHECKED_CAST")
                    core("updateSettings", (call.arguments as? Map<String, Any?>) ?: emptyMap())
                }
                "openBatterySettings" -> {
                    startActivity(Intent(AndroidSettings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))
                    result.success(null)
                }
                "openNotificationSettings" -> {
                    startActivity(Intent(AndroidSettings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(AndroidSettings.EXTRA_APP_PACKAGE, packageName))
                    result.success(null)
                }
                "requestNotifications" -> {
                    if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                        requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), REQ_NOTIF)
                    }
                    result.success(null)
                }
                "addTile" -> {
                    if (Build.VERSION.SDK_INT >= 33) {
                        getSystemService(StatusBarManager::class.java).requestAddTileService(
                            ComponentName(this, ClipboardTileService::class.java), "Elyon : envoyer",
                            Icon.createWithResource(this, R.drawable.ic_elyon), mainExecutor,
                        ) { code -> result.success(code == StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ADDED || code == StatusBarManager.TILE_ADD_REQUEST_RESULT_TILE_ALREADY_ADDED) }
                    } else {
                        result.success(false)
                    }
                }
                else -> result.notImplemented()
            }
        }
    }

    /**
     * Ouvre un fichier choisi et le confie au coeur. Le descripteur est ouvert
     * ici, ou l'autorisation de lecture a ete accordee.
     */
    private fun sendFile(uri: Uri, cb: (Any?) -> Unit) {
        var name: String? = null
        var size = -1L
        runCatching {
            contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use {
                if (it.moveToFirst()) {
                    if (!it.isNull(0)) name = it.getString(0)
                    if (!it.isNull(1)) size = it.getLong(1)
                }
            }
        }
        val pfd = runCatching { contentResolver.openFileDescriptor(uri, "r") }.getOrNull()
            ?: return cb("Lecture du fichier impossible.")
        val n = name ?: uri.lastPathSegment?.substringAfterLast('/') ?: "fichier"
        client.call("sendFile", mapOf("name" to n, "size" to size), pfd, cb)
    }

    @Deprecated("API des resultats d'activite de FlutterActivity")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        @Suppress("DEPRECATION")
        super.onActivityResult(requestCode, resultCode, data)
        when (requestCode) {
            REQ_SCAN -> {
                val r = pendingScan ?: return
                pendingScan = null
                val uri = data?.getStringExtra(ScanActivity.EXTRA_URI)
                if (resultCode != RESULT_OK || uri == null) {
                    r.success("annule")
                } else {
                    client.call("pair", mapOf("uri" to uri)) { r.success(it) }
                }
            }
            REQ_FILES -> {
                val r = pendingFiles ?: return
                pendingFiles = null
                if (resultCode != RESULT_OK || data == null) {
                    r.success("annule")
                    return
                }
                val uris = buildList {
                    data.data?.let { add(it) }
                    data.clipData?.let { cd -> for (i in 0 until cd.itemCount) add(cd.getItemAt(i).uri) }
                }.distinct()
                if (uris.isEmpty()) {
                    r.success("annule")
                    return
                }
                // Un resultat par fichier ; la premiere erreur est rendue.
                var left = uris.size
                var firstError: Any? = null
                for (u in uris) sendFile(u) { err ->
                    if (firstError == null) firstError = err
                    if (--left == 0) r.success(firstError)
                }
            }
        }
    }

    override fun onDestroy() {
        main.removeCallbacks(releaseUi)
        events = null
        client.unbind()
        super.onDestroy()
    }
}

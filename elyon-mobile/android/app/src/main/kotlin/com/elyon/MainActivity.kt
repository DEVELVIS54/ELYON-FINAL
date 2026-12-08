package com.elyon

import android.Manifest
import android.app.StatusBarManager
import android.content.ClipboardManager
import android.content.ComponentName
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings as AndroidSettings
import com.elyon.entry.ClipboardTileService
import com.elyon.entry.ScanActivity
import com.elyon.entry.isSensitive
import com.elyon.service.ElyonCore
import io.flutter.embedding.android.FlutterActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.EventChannel
import io.flutter.plugin.common.MethodChannel
import java.util.concurrent.Executors

/**
 * Activite Flutter et pont vers le coeur Kotlin. Flutter n'affiche que
 * l'interface : chaque action passe par le canal « elyon/core » ; l'etat est
 * pousse par le canal d'evenements « elyon/state » a chaque changement.
 */
class MainActivity : FlutterActivity() {
    private val bg = Executors.newSingleThreadExecutor { Thread(it, "elyon-bridge").apply { isDaemon = true } }
    private val main = Handler(Looper.getMainLooper())
    private var pendingScan: MethodChannel.Result? = null
    private var pendingFiles: MethodChannel.Result? = null
    private var stateListener: (() -> Unit)? = null

    companion object {
        private const val REQ_SCAN = 41
        private const val REQ_FILES = 42
        private const val REQ_NOTIF = 43
    }

    private val core get() = ElyonCore.get(this)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        bg.execute { core.start() }
    }

    override fun onResume() {
        super.onResume()
        core.kick() // retour au premier plan : reconnexion immediate si besoin
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        val messenger = flutterEngine.dartExecutor.binaryMessenger

        EventChannel(messenger, "elyon/state").setStreamHandler(object : EventChannel.StreamHandler {
            override fun onListen(arguments: Any?, events: EventChannel.EventSink) {
                val l = { events.success(core.state()) }
                stateListener = l
                core.addListener(l)
                l()
            }

            override fun onCancel(arguments: Any?) {
                stateListener?.let { core.removeListener(it) }
                stateListener = null
            }
        })

        MethodChannel(messenger, "elyon/core").setMethodCallHandler { call, result ->
            fun async(block: () -> Any?) = bg.execute {
                val r = try { block() } catch (e: Exception) { "Erreur : ${e.message}" }
                main.post { result.success(r) }
            }
            when (call.method) {
                "state" -> result.success(core.state())
                "scan" -> {
                    pendingScan = result
                    @Suppress("DEPRECATION")
                    startActivityForResult(Intent(this, ScanActivity::class.java), REQ_SCAN)
                }
                "pairUri" -> async { core.pair(call.argument<String>("uri") ?: "") }
                "sendClipboard" -> {
                    val clip = getSystemService(ClipboardManager::class.java).primaryClip
                    val msg = when {
                        clip == null || clip.itemCount == 0 -> "Presse-papiers vide."
                        isSensitive(clip.description) -> "Contenu sensible ignoré (gestionnaire de mots de passe)."
                        else -> {
                            val item = clip.getItemAt(0)
                            core.sendClip(item.coerceToText(this)?.toString() ?: "", item.htmlText, "application")
                        }
                    }
                    result.success(msg)
                }
                "useHistory" -> result.success(core.useHistory(call.argument<String>("id") ?: ""))
                "deleteHistory" -> result.success(core.history.remove(call.argument<String>("id") ?: ""))
                "clearHistory" -> { core.history.clear(); result.success(null) }
                "pickFiles" -> {
                    pendingFiles = result
                    @Suppress("DEPRECATION")
                    startActivityForResult(
                        Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*")
                            .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), REQ_FILES,
                    )
                }
                "answerFile" -> { core.answerFile(call.argument<String>("id") ?: "", call.argument<Boolean>("accept") == true); result.success(null) }
                "unpair" -> async { core.unpair(); null }
                "reconnect" -> { bg.execute { core.start(); core.kick() }; result.success(null) }
                "updateSettings" -> try {
                    core.updateSettings(call.arguments as Map<*, *>)
                    result.success(null)
                } catch (e: IllegalArgumentException) {
                    result.success(e.message)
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
                    bg.execute {
                        val err = core.pair(uri)
                        main.post { r.success(err) }
                    }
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
                r.success(uris.mapNotNull { core.sendFile(it) }.firstOrNull())
            }
        }
    }

    override fun onDestroy() {
        stateListener?.let { core.removeListener(it) }
        super.onDestroy()
    }
}

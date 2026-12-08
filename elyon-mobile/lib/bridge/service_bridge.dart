// Pont vers le coeur Kotlin (MainActivity) : l'interface Flutter ne contient
// ni reseau ni cryptographie (cahier des charges, section 8). Elle lit l'etat
// pousse par « elyon/state » et appelle les actions de « elyon/core ».

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

class HistoryItem {
  HistoryItem.fromMap(Map m)
      : id = m['id'] as String,
        fromPc = m['origin'] == 'pc',
        rich = m['kind'] == 'rich',
        preview = m['preview'] as String? ?? '',
        size = (m['size'] as num?)?.toInt() ?? 0,
        time = DateTime.fromMillisecondsSinceEpoch((m['time_ms'] as num?)?.toInt() ?? 0),
        expires = ((m['expires_ms'] as num?)?.toInt() ?? 0) > 0
            ? DateTime.fromMillisecondsSinceEpoch((m['expires_ms'] as num).toInt())
            : null;

  final String id;
  final bool fromPc;
  final bool rich;
  final String preview;
  final int size;
  final DateTime time;
  final DateTime? expires;
}

class Transfer {
  Transfer.fromMap(Map m)
      : id = m['id'] as String,
        name = m['name'] as String? ?? '',
        done = (m['done'] as num?)?.toInt() ?? 0,
        total = (m['total'] as num?)?.toInt() ?? 0,
        incoming = m['incoming'] == true,
        state = m['state'] as String? ?? '';

  final String id;
  final String name;
  final int done;
  final int total;
  final bool incoming;
  final String state; // ask, running, done, failed:<raison>

  bool get asking => state == 'ask';
  bool get running => state == 'running';
  bool get failed => state.startsWith('failed:');
  String get failure => failed ? state.substring(7) : '';
  double get progress => total > 0 ? done / total : 1;
}

class PhoneSettings {
  PhoneSettings.fromMap(Map m)
      : direction = m['direction'] as String? ?? 'both',
        richText = m['rich_text'] as bool? ?? true,
        historyTtl = m['history_ttl'] as String? ?? '1h',
        autoAcceptMaxBytes = (m['auto_accept_max_bytes'] as num?)?.toInt() ?? 10 << 20,
        discreet = m['discreet_notifications'] as bool? ?? true;

  final String direction;
  final bool richText;
  final String historyTtl;
  final int autoAcceptMaxBytes;
  final bool discreet;
}

class ElyonState {
  ElyonState.fromMap(Map m)
      : version = m['version'] as String? ?? '',
        paired = m['paired'] == true,
        pcUuid = m['pc_uuid'] as String?,
        phoneUuid = m['phone_uuid'] as String? ?? '',
        status = m['status'] as String? ?? 'idle',
        error = m['error'] as String?,
        address = m['address'] as String?,
        saver = m['saver'] == true,
        batteryExempt = m['battery_exempt'] == true,
        history = [for (final h in (m['history'] as List? ?? const [])) HistoryItem.fromMap(h as Map)],
        historyMax = (m['history_max'] as num?)?.toInt() ?? 10,
        transfers = [for (final t in (m['transfers'] as List? ?? const [])) Transfer.fromMap(t as Map)],
        settings = PhoneSettings.fromMap(m['settings'] as Map? ?? const {});

  static final empty = ElyonState.fromMap(const {});

  final String version;
  final bool paired;
  final String? pcUuid;
  final String phoneUuid;
  final String status; // idle, connecting, connected, waiting, pairing, error
  final String? error;
  final String? address;
  final bool saver;
  final bool batteryExempt;
  final List<HistoryItem> history;
  final int historyMax;
  final List<Transfer> transfers;
  final PhoneSettings settings;

  bool get connected => status == 'connected';
  String get pcShort => (pcUuid ?? '').length >= 8 ? pcUuid!.substring(0, 8) : (pcUuid ?? '—');
  String get host {
    final a = address ?? '';
    final i = a.lastIndexOf(':');
    return i > 0 ? a.substring(0, i) : a;
  }
}

/// Acces au coeur Kotlin. [ElyonBridge.fake] sert aux tests de widgets.
class ElyonBridge extends ChangeNotifier {
  ElyonBridge() : _fake = false {
    _sub = const EventChannel('elyon/state').receiveBroadcastStream().listen((e) {
      state = ElyonState.fromMap(e as Map);
      notifyListeners();
    });
  }

  ElyonBridge.fake(this.state) : _fake = true;

  static const _ch = MethodChannel('elyon/core');
  final bool _fake;
  StreamSubscription<dynamic>? _sub;
  ElyonState state = ElyonState.empty;

  /// Dernier message pour l'utilisateur (bandeau temporaire).
  final message = ValueNotifier<(String, bool)?>(null);
  Timer? _msgTimer;

  void show(String text, {bool error = false}) {
    message.value = (text, error);
    _msgTimer?.cancel();
    _msgTimer = Timer(const Duration(seconds: 4), () => message.value = null);
  }

  Future<T?> _call<T>(String method, [Object? args]) async {
    if (_fake) return null;
    try {
      return await _ch.invokeMethod<T>(method, args);
    } on PlatformException catch (e) {
      show('Erreur : ${e.message}', error: true);
      return null;
    }
  }

  /// Affiche le resultat d'une action : null = succes (message ok), texte = erreur.
  Future<void> _report(Future<String?> f, {String? ok}) async {
    final err = await f;
    if (err == null) {
      if (ok != null) show(ok);
    } else if (err != 'annule') {
      show(err, error: true);
    }
  }

  Future<void> scan() => _report(_call<String>('scan'), ok: 'Téléphone appairé avec le PC.');
  Future<void> pairUri(String uri) => _report(_call<String>('pairUri', {'uri': uri}), ok: 'Téléphone appairé avec le PC.');
  Future<void> sendClipboard() => _report(_call<String>('sendClipboard'), ok: 'Envoyé au PC.');
  Future<void> useHistory(String id) =>
      _report(_call<String>('useHistory', {'id': id}), ok: 'Copié dans le presse-papiers et envoyé au PC.');
  Future<void> deleteHistory(String id) => _call('deleteHistory', {'id': id});
  Future<void> clearHistory() async {
    await _call('clearHistory');
    show('Historique purgé : mémoire écrasée par des zéros.');
  }

  Future<void> pickFiles() => _report(_call<String>('pickFiles'), ok: 'Envoi au PC…');
  Future<void> answerFile(String id, bool accept) => _call('answerFile', {'id': id, 'accept': accept});
  Future<void> unpair() async {
    await _call('unpair');
    show('PC oublié : la clé a été supprimée du Keystore.');
  }

  Future<void> reconnect() => _call('reconnect');
  Future<void> updateSettings(Map<String, Object> values) =>
      _report(_call<String>('updateSettings', values), ok: 'Réglage enregistré.');
  Future<void> openBatterySettings() => _call('openBatterySettings');
  Future<void> openNotificationSettings() => _call('openNotificationSettings');
  Future<void> requestNotifications() => _call('requestNotifications');
  Future<void> addTile() async {
    final ok = await _call<bool>('addTile');
    if (ok == true) {
      show('Tuile « Elyon : envoyer » ajoutée aux Réglages rapides.');
    } else if (ok == false) {
      show('Ajoutez la tuile à la main : volet des Réglages rapides › crayon › « Elyon : envoyer ».');
    }
  }

  @override
  void dispose() {
    _sub?.cancel();
    _msgTimer?.cancel();
    super.dispose();
  }
}

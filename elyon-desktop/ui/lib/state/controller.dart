// Etat de la fenetre : copie de l'etat du service, tenue a jour par une
// requete d'attente (/v1/events). Aucun polling periodique : un seul minuteur
// est arme sur la prochaine expiration de l'historique.

import 'dart:async';

import 'package:flutter/foundation.dart';

import '../api/client.dart';
import '../api/models.dart';

enum Link { connecting, online, offline }

class ElyonController extends ChangeNotifier {
  ElyonController(this.api);

  final ElyonApi api;

  Link link = Link.connecting;
  ServiceState? state;
  List<HistoryItem> history = const [];
  PairingSession pairing = PairingSession.none;
  Settings? settings;

  /// Dernier message pour l'utilisateur (bandeau temporaire).
  String? toast;
  bool toastIsError = false;

  bool _disposed = false;
  int _version = 0;
  Timer? _expiryTimer;
  Timer? _toastTimer;

  void start() => unawaited(_loop());

  Future<void> _loop() async {
    var failures = 0;
    while (!_disposed) {
      try {
        if (link != Link.online) {
          await refresh();
        }
        final v = await api.waitEvents(_version);
        failures = 0;
        if (v != _version) {
          _version = v;
          await refresh();
        }
      } on ServiceUnavailable {
        failures++;
        if (link != Link.offline) {
          link = Link.offline;
          _notify();
        }
        // Le service redemarre ou s'arrete : nouvel essai, de plus en plus espace.
        await Future<void>.delayed(Duration(seconds: failures < 5 ? 1 : 5));
      } on ApiException catch (e) {
        _showToast(e.message, error: true);
        await Future<void>.delayed(const Duration(seconds: 2));
      }
    }
  }

  /// Relit tout l'etat du service.
  Future<void> refresh() async {
    final results = await Future.wait([
      api.state(),
      api.history(),
      api.pairing(),
      if (settings == null) api.settings(),
    ]);
    state = results[0] as ServiceState;
    history = results[1] as List<HistoryItem>;
    pairing = results[2] as PairingSession;
    if (results.length > 3) settings = results[3] as Settings;
    link = Link.online;
    _scheduleExpiry();
    _notify();
  }

  void _scheduleExpiry() {
    _expiryTimer?.cancel();
    DateTime? next;
    for (final it in history) {
      final e = it.expiresAt;
      if (e != null && (next == null || e.isBefore(next))) next = e;
    }
    if (next == null) return;
    final wait = next.difference(DateTime.now()) + const Duration(milliseconds: 300);
    _expiryTimer = Timer(wait.isNegative ? Duration.zero : wait, () async {
      try {
        history = await api.history();
        _scheduleExpiry();
        _notify();
      } catch (_) {}
    });
  }

  HistoryItem? get active => history.isEmpty ? null : history.first;

  Future<bool> _run(Future<void> Function() action, {String? ok}) async {
    try {
      await action();
      if (ok != null) _showToast(ok);
      return true;
    } on ApiException catch (e) {
      _showToast(e.message, error: true);
    } on ServiceUnavailable {
      _showToast('Service Elyon injoignable.', error: true);
    }
    return false;
  }

  Future<void> useItem(HistoryItem it) => _run(() => api.useItem(it.id),
      ok: 'Élément remis dans le presse-papiers (Ctrl+V).');

  Future<void> deleteItem(HistoryItem it) =>
      _run(() => api.deleteItem(it.id), ok: 'Élément effacé de la mémoire.');

  Future<void> clearHistory() =>
      _run(api.clearHistory, ok: 'Historique purgé : mémoire écrasée par des zéros.');

  Future<void> setPaused(bool p) => _run(() => api.setPaused(p),
      ok: p ? 'Synchronisation en pause.' : 'Synchronisation reprise.');

  Future<void> sendFile() =>
      _run(api.sendFile, ok: 'Choisissez le fichier à envoyer.');

  Future<void> startPairing() async {
    await _run(() async {
      pairing = await api.startPairing();
      _notify();
    });
  }

  Future<void> cancelPairing() => _run(api.cancelPairing);

  Future<void> unpair(Peer p) =>
      _run(() => api.unpair(p.id), ok: 'Téléphone ${p.shortId} oublié.');

  Future<void> unpairAll() => _run(api.unpairAll, ok: 'Tous les téléphones ont été oubliés.');

  Future<void> quitService() => _run(api.quit);

  /// Enregistre les parametres. Renvoie null en cas de succes, sinon la liste
  /// des problemes a afficher.
  Future<List<String>?> saveSettings(Settings s) async {
    try {
      final restart = await api.saveSettings(s);
      settings = s.copy();
      _showToast(restart
          ? 'Paramètres enregistrés. Redémarrez Elyon pour changer de port.'
          : 'Paramètres enregistrés et chiffrés (DPAPI).');
      _notify();
      return null;
    } on ApiException catch (e) {
      return e.problems.isNotEmpty ? e.problems : [e.message];
    } on ServiceUnavailable {
      return ['Service Elyon injoignable.'];
    }
  }

  void _showToast(String msg, {bool error = false}) {
    toast = msg;
    toastIsError = error;
    _toastTimer?.cancel();
    _toastTimer = Timer(const Duration(seconds: 4), () {
      toast = null;
      _notify();
    });
    _notify();
  }

  void dismissToast() {
    toast = null;
    _notify();
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    _expiryTimer?.cancel();
    _toastTimer?.cancel();
    api.close();
    super.dispose();
  }
}

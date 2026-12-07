// Client de l'API locale du service Elyon. Uniquement la boucle locale
// (127.0.0.1), sans proxy, avec le jeton recu au lancement de la fenetre.

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'models.dart';

/// Erreur renvoyee par le service ; [message] peut etre montre tel quel.
class ApiException implements Exception {
  ApiException(this.status, this.message, [this.problems = const []]);

  final int status;
  final String message;
  final List<String> problems;

  @override
  String toString() => message;
}

/// Le service ne repond pas (arrete ou injoignable).
class ServiceUnavailable implements Exception {
  @override
  String toString() => 'Service Elyon injoignable';
}

class ElyonApi {
  ElyonApi({required String address, required String token})
      : _base = Uri.parse('http://$address/v1'),
        _token = token {
    if (!RegExp(r'^127\.0\.0\.1:\d{1,5}$').hasMatch(address)) {
      throw ArgumentError('adresse de service invalide');
    }
    _http = HttpClient()
      ..findProxy = ((_) => 'DIRECT')
      ..connectionTimeout = const Duration(seconds: 3)
      ..idleTimeout = const Duration(seconds: 40)
      ..autoUncompress = false;
  }

  /// Lit l'adresse et le jeton transmis par elyon.exe.
  static ElyonApi? fromEnvironment() {
    final addr = Platform.environment['ELYON_UI_ADDR'];
    final token = Platform.environment['ELYON_UI_TOKEN'];
    if (addr == null || token == null || addr.isEmpty || token.isEmpty) {
      return null;
    }
    try {
      return ElyonApi(address: addr, token: token);
    } on ArgumentError {
      return null;
    }
  }

  final Uri _base;
  final String _token;
  late final HttpClient _http;

  void close() => _http.close(force: true);

  Future<dynamic> _send(String method, String path,
      {Object? body, Duration timeout = const Duration(seconds: 10)}) async {
    final uri = Uri.parse('$_base$path');
    try {
      final req = await _http.openUrl(method, uri).timeout(timeout);
      req.headers.set(HttpHeaders.authorizationHeader, 'Bearer $_token');
      req.followRedirects = false;
      if (body != null) {
        req.headers.contentType = ContentType.json;
        req.write(jsonEncode(body));
      }
      final resp = await req.close().timeout(timeout);
      final text = await resp.transform(utf8.decoder).join().timeout(timeout);
      if (resp.statusCode >= 200 && resp.statusCode < 300) {
        return text.isEmpty ? null : jsonDecode(text);
      }
      var msg = 'Erreur ${resp.statusCode}';
      var problems = <String>[];
      try {
        final j = jsonDecode(text) as Map<String, dynamic>;
        msg = j['error'] as String? ?? msg;
        problems = [for (final p in (j['problems'] as List? ?? const [])) p as String];
      } catch (_) {}
      throw ApiException(resp.statusCode, msg, problems);
    } on SocketException {
      throw ServiceUnavailable();
    } on HttpException {
      throw ServiceUnavailable();
    } on TimeoutException {
      throw ServiceUnavailable();
    }
  }

  Future<ServiceState> state() async =>
      ServiceState.fromJson(await _send('GET', '/state') as Map<String, dynamic>);

  Future<List<HistoryItem>> history() async => [
        for (final j in (await _send('GET', '/history') as List))
          HistoryItem.fromJson(j as Map<String, dynamic>)
      ];

  /// Attend un changement d'etat (au plus ~25 s cote service) et renvoie la
  /// nouvelle version.
  Future<int> waitEvents(int since) async {
    final j = await _send('GET', '/events?since=$since',
        timeout: const Duration(seconds: 40)) as Map<String, dynamic>;
    return (j['version'] as num).toInt();
  }

  Future<void> useItem(String id) =>
      _send('POST', '/history/${Uri.encodeComponent(id)}/use');

  Future<void> deleteItem(String id) =>
      _send('DELETE', '/history/${Uri.encodeComponent(id)}');

  Future<void> clearHistory() => _send('DELETE', '/history');

  Future<void> setPaused(bool paused) =>
      _send('POST', '/pause', body: {'paused': paused});

  Future<PairingSession> pairing() async =>
      PairingSession.fromJson(await _send('GET', '/pairing') as Map<String, dynamic>);

  Future<PairingSession> startPairing() async =>
      PairingSession.fromJson(await _send('POST', '/pairing') as Map<String, dynamic>);

  Future<void> cancelPairing() => _send('DELETE', '/pairing');

  Future<Settings> settings() async =>
      Settings.fromJson(await _send('GET', '/settings') as Map<String, dynamic>);

  /// Enregistre les parametres ; renvoie true si un redemarrage est necessaire.
  Future<bool> saveSettings(Settings s) async {
    final j = await _send('PUT', '/settings', body: s.toJson()) as Map<String, dynamic>;
    return j['restart_required'] as bool? ?? false;
  }

  Future<void> sendFile() => _send('POST', '/files/send');

  Future<void> unpair(String id) => _send('DELETE', '/peers/${Uri.encodeComponent(id)}');

  Future<void> unpairAll() => _send('DELETE', '/peers');

  Future<void> quit() => _send('POST', '/quit');
}

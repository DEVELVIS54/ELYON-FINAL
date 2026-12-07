// Modeles echanges avec le service Elyon (API locale, voir internal/ui).

class Peer {
  const Peer({required this.id, required this.connected, this.address = ''});

  final String id;
  final bool connected;
  final String address;

  String get shortId => id.length > 8 ? id.substring(0, 8) : id;

  factory Peer.fromJson(Map<String, dynamic> j) => Peer(
        id: j['id'] as String? ?? '',
        connected: j['connected'] as bool? ?? false,
        address: j['address'] as String? ?? '',
      );
}

class ServiceState {
  const ServiceState({
    required this.version,
    required this.deviceId,
    required this.port,
    required this.addresses,
    required this.paused,
    required this.pairing,
    required this.peers,
    required this.connected,
    required this.historyTtl,
    required this.historyMax,
    required this.receiveDir,
    required this.richText,
    required this.direction,
  });

  final String version;
  final String deviceId;
  final int port;
  final List<String> addresses;
  final bool paused;
  final bool pairing;
  final List<Peer> peers;
  final int connected;
  final String historyTtl;
  final int historyMax;
  final String receiveDir;
  final bool richText;
  final String direction;

  int get paired => peers.length;

  factory ServiceState.fromJson(Map<String, dynamic> j) => ServiceState(
        version: j['version'] as String? ?? '',
        deviceId: j['device_id'] as String? ?? '',
        port: (j['port'] as num?)?.toInt() ?? 0,
        addresses: [for (final a in (j['addresses'] as List? ?? const [])) a as String],
        paused: j['paused'] as bool? ?? false,
        pairing: j['pairing'] as bool? ?? false,
        peers: [
          for (final p in (j['peers'] as List? ?? const []))
            Peer.fromJson(p as Map<String, dynamic>)
        ],
        connected: (j['connected'] as num?)?.toInt() ?? 0,
        historyTtl: j['history_ttl'] as String? ?? '1h',
        historyMax: (j['history_max'] as num?)?.toInt() ?? 10,
        receiveDir: j['receive_dir'] as String? ?? '',
        richText: j['rich_text'] as bool? ?? true,
        direction: j['direction'] as String? ?? 'both',
      );
}

enum ItemOrigin { pc, phone }

enum ItemKind { text, rich, image }

class HistoryItem {
  const HistoryItem({
    required this.id,
    required this.kind,
    required this.origin,
    required this.sender,
    required this.size,
    required this.timestamp,
    required this.expiresAt,
    required this.preview,
    required this.truncated,
  });

  final String id;
  final ItemKind kind;
  final ItemOrigin origin;
  final String sender;
  final int size;
  final DateTime timestamp;
  final DateTime? expiresAt;
  final String preview;
  final bool truncated;

  factory HistoryItem.fromJson(Map<String, dynamic> j) {
    final exp = (j['expires_at_ms'] as num?)?.toInt() ?? 0;
    return HistoryItem(
      id: j['id'] as String? ?? '',
      kind: switch (j['kind']) {
        'rich' => ItemKind.rich,
        'image' => ItemKind.image,
        _ => ItemKind.text,
      },
      origin: j['origin'] == 'phone' ? ItemOrigin.phone : ItemOrigin.pc,
      sender: j['sender'] as String? ?? '',
      size: (j['size'] as num?)?.toInt() ?? 0,
      timestamp: DateTime.fromMillisecondsSinceEpoch(
          (j['timestamp_ms'] as num?)?.toInt() ?? 0),
      expiresAt: exp > 0 ? DateTime.fromMillisecondsSinceEpoch(exp) : null,
      preview: j['preview'] as String? ?? '',
      truncated: j['truncated'] as bool? ?? false,
    );
  }
}

class PairingSession {
  const PairingSession({
    required this.active,
    required this.size,
    required this.modules,
    required this.expiresAt,
  });

  static const none = PairingSession(active: false, size: 0, modules: '', expiresAt: null);

  final bool active;
  final int size;
  final String modules;
  final DateTime? expiresAt;

  bool black(int x, int y) => modules.codeUnitAt(y * size + x) == 0x31;

  bool get valid => active && size > 0 && modules.length == size * size;

  factory PairingSession.fromJson(Map<String, dynamic> j) {
    final exp = (j['expires_at_ms'] as num?)?.toInt() ?? 0;
    return PairingSession(
      active: j['active'] as bool? ?? false,
      size: (j['size'] as num?)?.toInt() ?? 0,
      modules: j['modules'] as String? ?? '',
      expiresAt: exp > 0 ? DateTime.fromMillisecondsSinceEpoch(exp) : null,
    );
  }
}

/// Parametres du PC (cahier des charges, section 7). Les noms JSON sont ceux
/// du service, qui refuse tout champ inconnu.
class Settings {
  Settings({
    required this.version,
    required this.direction,
    required this.richText,
    required this.autoAcceptMaxBytes,
    required this.receiveDir,
    required this.port,
    required this.autoReconnect,
    required this.filterPasswordManagers,
    required this.historyTtl,
    required this.startInTray,
    required this.discreetNotifications,
  });

  int version;
  String direction;
  bool richText;
  int autoAcceptMaxBytes;
  String receiveDir;
  int port;
  bool autoReconnect;
  bool filterPasswordManagers;
  String historyTtl;
  bool startInTray;
  bool discreetNotifications;

  Settings copy() => Settings.fromJson(toJson());

  factory Settings.fromJson(Map<String, dynamic> j) {
    final sync = j['sync'] as Map<String, dynamic>? ?? const {};
    final files = j['files'] as Map<String, dynamic>? ?? const {};
    final net = j['network'] as Map<String, dynamic>? ?? const {};
    final sec = j['security'] as Map<String, dynamic>? ?? const {};
    final sys = j['system'] as Map<String, dynamic>? ?? const {};
    return Settings(
      version: (j['version'] as num?)?.toInt() ?? 1,
      direction: sync['direction'] as String? ?? 'both',
      richText: sync['rich_text'] as bool? ?? true,
      autoAcceptMaxBytes: (files['auto_accept_max_bytes'] as num?)?.toInt() ?? 10 << 20,
      receiveDir: files['receive_dir'] as String? ?? '',
      port: (net['port'] as num?)?.toInt() ?? 41234,
      autoReconnect: net['auto_reconnect'] as bool? ?? true,
      filterPasswordManagers: sec['filter_password_managers'] as bool? ?? true,
      historyTtl: sec['history_ttl'] as String? ?? '1h',
      startInTray: sys['start_in_tray'] as bool? ?? true,
      discreetNotifications: sys['discreet_notifications'] as bool? ?? true,
    );
  }

  Map<String, dynamic> toJson() => {
        'version': version,
        'sync': {'direction': direction, 'rich_text': richText},
        'files': {'auto_accept_max_bytes': autoAcceptMaxBytes, 'receive_dir': receiveDir},
        'network': {'port': port, 'auto_reconnect': autoReconnect},
        'security': {
          'filter_password_managers': filterPasswordManagers,
          'history_ttl': historyTtl,
        },
        'system': {
          'start_in_tray': startInTray,
          'discreet_notifications': discreetNotifications,
        },
      };

  @override
  bool operator ==(Object other) =>
      other is Settings && _eq(other.toJson(), toJson());

  @override
  int get hashCode => toJson().toString().hashCode;

  static bool _eq(Map a, Map b) => a.toString() == b.toString();
}

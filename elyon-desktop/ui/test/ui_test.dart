import 'package:elyon_ui/api/client.dart';
import 'package:elyon_ui/api/models.dart';
import 'package:elyon_ui/main.dart';
import 'package:elyon_ui/state/controller.dart';
import 'package:elyon_ui/ui/shell.dart';
import 'package:elyon_ui/ui/theme.dart';
import 'package:elyon_ui/ui/widgets.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

ServiceState _state({int connected = 1, bool paused = false, List<Peer>? peers}) => ServiceState(
      version: '0.6.0',
      deviceId: '33333333-3333-4333-8333-333333333333',
      port: 41234,
      addresses: const ['192.168.1.42'],
      paused: paused,
      pairing: false,
      peers: peers ??
          const [
            Peer(id: '11111111-1111-4111-8111-111111111111', connected: true, address: '192.168.1.5:50000'),
            Peer(id: '22222222-2222-4222-8222-222222222222', connected: false),
          ],
      connected: connected,
      historyTtl: '1h',
      historyMax: 10,
      receiveDir: r'C:\Users\test\Downloads\Elyon',
      richText: true,
      direction: 'both',
    );

List<HistoryItem> _history(int n) => [
      for (var i = 0; i < n; i++)
        HistoryItem(
          id: 'id-$i',
          kind: i.isEven ? ItemKind.text : ItemKind.rich,
          origin: i % 3 == 0 ? ItemOrigin.phone : ItemOrigin.pc,
          sender: '11111111-1111-4111-8111-111111111111',
          size: 100 * (i + 1),
          timestamp: DateTime(2026, 12, 7, 21, 50, i),
          expiresAt: DateTime.now().add(const Duration(minutes: 30)),
          preview: 'Élément $i — ${'texte long ' * 20}',
          truncated: i == 0,
        ),
    ];

ElyonController _controller({ServiceState? state, List<HistoryItem>? history, PairingSession? pairing}) {
  // Controleur rempli a la main : aucune requete reseau dans ces tests.
  final c = ElyonController(ElyonApi(address: '127.0.0.1:9', token: 't'));
  c.link = Link.online;
  c.state = state ?? _state();
  c.history = history ?? _history(10);
  c.pairing = pairing ?? PairingSession.none;
  c.settings = Settings.fromJson(const {
    'version': 1,
    'sync': {'direction': 'both', 'rich_text': true},
    'files': {'auto_accept_max_bytes': 10485760, 'receive_dir': ''},
    'network': {'port': 41234, 'auto_reconnect': true},
    'security': {'filter_password_managers': true, 'history_ttl': '1h'},
    'system': {'start_in_tray': true, 'discreet_notifications': true},
  });
  return c;
}

Future<void> _pump(WidgetTester t, ElyonController c, Size size) async {
  t.view.physicalSize = size;
  t.view.devicePixelRatio = 1;
  addTearDown(t.view.reset);
  await t.pumpWidget(MaterialApp(theme: buildTheme(), home: Shell(c: c)));
  await t.pump();
}

void main() {
  for (final size in const [Size(1180, 800), Size(920, 640), Size(1600, 1000)]) {
    testWidgets('les trois onglets s\'affichent sans debordement (${size.width.toInt()}x${size.height.toInt()})',
        (t) async {
      final c = _controller();
      await _pump(t, c, size);
      expect(find.text('ELYON'), findsOneWidget);
      expect(find.textContaining('HISTORIQUE RAM VOLATILE (10/10'), findsOneWidget);

      await t.tap(find.byKey(const ValueKey('tab-pairing')));
      await t.pumpAndSettle();
      expect(find.text('Générer un QR code (60 s)'), findsOneWidget);

      await t.tap(find.byKey(const ValueKey('tab-settings')));
      await t.pumpAndSettle();
      expect(find.text('Port TCP'), findsWidgets);
      expect(find.text('Paramètres à jour · chiffrés par DPAPI.'), findsOneWidget);
    });
  }

  testWidgets('etats vides et pause', (t) async {
    final c = _controller(state: _state(connected: 0, paused: true, peers: const []), history: const []);
    await _pump(t, c, const Size(1180, 800));
    expect(find.text('Synchronisation en pause'), findsOneWidget);
    expect(find.text('Reprendre'), findsOneWidget);
    expect(find.textContaining('Mémoire vide'), findsOneWidget);
    expect(find.textContaining('Aucun téléphone appairé'), findsOneWidget);
    // Envoi de fichier impossible sans telephone connecte.
    final btn = t.widget<FilledButton>(find.ancestor(
        of: find.text('Envoyer un fichier'), matching: find.byWidgetPredicate((w) => w is FilledButton)));
    expect(btn.onPressed, isNull);
  });

  testWidgets('QR code affiche pendant la session', (t) async {
    const n = 21;
    final modules = List.generate(n * n, (i) => (i % 3 == 0) ? '1' : '0').join();
    final c = _controller(
      pairing: PairingSession(
        active: true,
        size: n,
        modules: modules,
        expiresAt: DateTime.now().add(const Duration(seconds: 45)),
      ),
    );
    await _pump(t, c, const Size(1180, 800));
    await t.tap(find.byKey(const ValueKey('tab-pairing')));
    await t.pump();
    expect(find.textContaining('TTL : '), findsOneWidget);
    expect(find.text('Annuler l\'appairage'), findsOneWidget);
    expect(find.textContaining('ne le photographiez pas'), findsOneWidget);
    // Arreter le decompte avant la fin du test.
    c.pairing = PairingSession.none;
    await t.tap(find.byKey(const ValueKey('tab-overview')));
    await t.pump();
  });

  testWidgets('modifier un parametre active Enregistrer', (t) async {
    final c = _controller();
    await _pump(t, c, const Size(1180, 800));
    await t.tap(find.byKey(const ValueKey('tab-settings')));
    await t.pumpAndSettle();
    FilledButton save() => t.widget<FilledButton>(find.ancestor(
        of: find.text('Enregistrer'), matching: find.byWidgetPredicate((w) => w is FilledButton)));
    expect(save().onPressed, isNull);
    await t.tap(find.text('PC → Android'));
    await t.pump();
    expect(save().onPressed, isNotNull);
    expect(find.text('Modifications non enregistrées.'), findsOneWidget);
    await t.tap(find.text('Annuler les modifications'));
    await t.pump();
    expect(save().onPressed, isNull);
  });

  testWidgets('fenetre lancee sans le service', (t) async {
    await t.pumpWidget(const ElyonApp(api: null));
    expect(find.text('Ouvrez Elyon depuis la zone de notification'), findsOneWidget);
  });

  test('modeles : lecture des reponses du service', () {
    final st = ServiceState.fromJson({
      'version': '0.6.0',
      'port': 41234,
      'addresses': ['192.168.1.42'],
      'peers': [
        {'id': 'abcdef0123', 'connected': true, 'address': '1.2.3.4:5'}
      ],
      'connected': 1,
    });
    expect(st.paired, 1);
    expect(st.peers.first.shortId, 'abcdef01');
    final h = HistoryItem.fromJson({
      'id': 'x',
      'kind': 'rich',
      'origin': 'phone',
      'size': 12,
      'timestamp_ms': 1000,
      'expires_at_ms': 0,
      'preview': 'p',
    });
    expect(h.kind, ItemKind.rich);
    expect(h.origin, ItemOrigin.phone);
    expect(h.expiresAt, isNull);
    final p = PairingSession.fromJson({'active': true, 'size': 2, 'modules': '1001', 'expires_at_ms': 5});
    expect(p.valid, isTrue);
    expect(p.black(0, 0), isTrue);
    expect(p.black(1, 0), isFalse);
    expect(p.black(1, 1), isTrue);
  });

  test('parametres : aller-retour JSON exact (le service refuse les champs inconnus)', () {
    const j = {
      'version': 1,
      'sync': {'direction': 'pc-to-phone', 'rich_text': false},
      'files': {'auto_accept_max_bytes': 0, 'receive_dir': r'D:\Recus'},
      'network': {'port': 50000, 'auto_reconnect': false},
      'security': {'filter_password_managers': true, 'history_ttl': 'session'},
      'system': {'start_in_tray': false, 'discreet_notifications': false},
    };
    final s = Settings.fromJson(j);
    expect(s.toJson(), j);
    final copy = s.copy();
    expect(copy, s);
    copy.port = 41234;
    expect(copy == s, isFalse);
  });

  test('client : seule la boucle locale est acceptee', () {
    expect(() => ElyonApi(address: '192.168.1.2:80', token: 't'), throwsArgumentError);
    expect(() => ElyonApi(address: 'localhost:80', token: 't'), throwsArgumentError);
    expect(ElyonApi(address: '127.0.0.1:4000', token: 't'), isNotNull);
  });

  test("onglet d'ouverture (ELYON_UI_TAB)", () {
    expect(tabFromName('pairing'), AppTab.pairing);
    expect(tabFromName('settings'), AppTab.settings);
    expect(tabFromName(null), AppTab.overview);
    expect(tabFromName('autre'), AppTab.overview);
  });

  test('formats', () {
    expect(formatBytes(512), '512 o');
    expect(formatBytes(1536), '1.5 Ko');
    expect(formatBytes(10 << 20), '10 Mo');
    expect(formatRemaining(const Duration(seconds: 125)), '2 min');
    expect(formatRemaining(const Duration(seconds: 42)), '42 s');
  });
}

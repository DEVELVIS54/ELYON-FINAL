import 'package:elyon/bridge/service_bridge.dart';
import 'package:elyon/ui/main_screen.dart';
import 'package:elyon/ui/theme.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

Map<String, Object?> _state({String status = 'connected', bool paired = true, bool transfers = false}) => {
      'version': '0.6.0',
      'paired': paired,
      'pc_uuid': paired ? '7f1286f3-8579-4657-b991-83b1c3ba0f47' : null,
      'phone_uuid': '9b2c1d3e-4f56-4a78-8b9c-0d1e2f3a4b5c',
      'status': status,
      'error': status == 'waiting' ? 'connexion refusee' : null,
      'address': paired ? '192.168.11.139:41234' : null,
      'saver': false,
      'battery_exempt': false,
      'history': [
        for (var i = 0; i < 10; i++)
          {
            'id': 'id$i',
            'origin': i.isEven ? 'pc' : 'phone',
            'kind': i % 3 == 0 ? 'rich' : 'text',
            'preview': 'Élément $i — ${'texte assez long ' * 8}',
            'size': 120 * (i + 1),
            'time_ms': DateTime(2026, 12, 8, 10, 0, i).millisecondsSinceEpoch,
            'expires_ms': 0,
          }
      ],
      'history_max': 10,
      'transfers': transfers
          ? [
              {'id': 'a', 'name': 'rapport-annuel-2026-version-finale.pdf', 'done': 0, 'total': 52428800, 'incoming': true, 'state': 'ask'},
              {'id': 'b', 'name': 'photo.jpg', 'done': 300000, 'total': 1000000, 'incoming': false, 'state': 'running'},
              {'id': 'c', 'name': 'note.txt', 'done': 0, 'total': 0, 'incoming': true, 'state': 'failed:délai dépassé'},
            ]
          : [],
      'settings': {
        'direction': 'both',
        'rich_text': true,
        'history_ttl': '1h',
        'auto_accept_max_bytes': 10485760,
        'discreet_notifications': true,
      },
    };

Future<void> _pump(WidgetTester t, Map<String, Object?> state, Size size) async {
  t.view.physicalSize = size;
  t.view.devicePixelRatio = 1;
  addTearDown(t.view.reset);
  await t.pumpWidget(MaterialApp(
    theme: buildTheme(),
    home: MainScreen(bridge: ElyonBridge.fake(ElyonState.fromMap(state))),
  ));
  await t.pump();
}

void main() {
  for (final size in const [Size(360, 740), Size(412, 915), Size(600, 960)]) {
    testWidgets('trois onglets sans debordement (${size.width.toInt()}x${size.height.toInt()})', (t) async {
      await _pump(t, _state(transfers: true), size);
      expect(find.text('Connecté au PC'), findsOneWidget);
      expect(find.text('ACTIF'), findsOneWidget);
      await t.scrollUntilVisible(find.text('Accepter'), 200, scrollable: find.byType(Scrollable).first);
      expect(find.text('Accepter'), findsOneWidget);
      await t.tap(find.byKey(const ValueKey('nav-1')));
      await t.pumpAndSettle();
      expect(find.text('Scanner le QR code du PC'), findsOneWidget);
      expect(find.text('Oublier ce PC (révoquer la clé)'), findsOneWidget);
      await t.tap(find.byKey(const ValueKey('nav-2')));
      await t.pumpAndSettle();
      expect(find.text('Sens de synchronisation'), findsOneWidget);
    });
  }

  testWidgets('non appaire : invitation a scanner', (t) async {
    await _pump(t, _state(paired: false, status: 'idle'), const Size(360, 740));
    expect(find.text('Appairez ce téléphone avec votre PC'), findsOneWidget);
    expect(find.byKey(const ValueKey('scan')), findsOneWidget);
    expect(find.text('NON APPAIRÉ'), findsOneWidget);
  });

  testWidgets('hors ligne : envoi desactive et nouvel essai propose', (t) async {
    await _pump(t, _state(status: 'waiting'), const Size(412, 915));
    expect(find.text('PC hors de portée'), findsOneWidget);
    expect(find.text('Réessayer maintenant'), findsOneWidget);
    final send = t.widget<ButtonStyleButton>(find.ancestor(
        of: find.text('Envoyer le presse-papiers au PC'), matching: find.byWidgetPredicate((w) => w is ButtonStyleButton)));
    expect(send.onPressed, isNull);
  });

  test('modele : lecture de l\'etat', () {
    final s = ElyonState.fromMap(_state(transfers: true));
    expect(s.pcShort, '7f1286f3');
    expect(s.host, '192.168.11.139');
    expect(s.history.length, 10);
    expect(s.transfers.first.asking, isTrue);
    expect(s.transfers[1].progress, closeTo(0.3, 1e-9));
    expect(s.transfers[2].failure, 'délai dépassé');
    expect(ElyonState.empty.status, 'idle');
  });
}

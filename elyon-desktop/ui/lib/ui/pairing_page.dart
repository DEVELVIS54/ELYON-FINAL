// Ecran « Appairage » : QR code ephemere (60 s) et telephones appaires.

import 'dart:async';

import 'package:flutter/material.dart';

import '../api/models.dart';
import '../state/controller.dart';
import 'theme.dart';
import 'widgets.dart';

class PairingPage extends StatelessWidget {
  const PairingPage({super.key, required this.c});

  final ElyonController c;

  @override
  Widget build(BuildContext context) {
    return LayoutBuilder(builder: (context, box) {
      final wide = box.maxWidth >= 980;
      final left = _QrPanel(c: c);
      final right = Column(children: [
        const _StepsPanel(),
        const SizedBox(height: 20),
        _PairedPanel(c: c),
      ]);
      return ListView(
        padding: const EdgeInsets.fromLTRB(28, 24, 28, 32),
        children: [
          const _Header(),
          const SizedBox(height: 20),
          if (wide)
            Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Expanded(child: left),
              const SizedBox(width: 20),
              Expanded(child: right),
            ])
          else ...[
            left,
            const SizedBox(height: 20),
            right,
          ],
        ],
      );
    });
  }
}

class _Header extends StatelessWidget {
  const _Header();

  @override
  Widget build(BuildContext context) => const Panel(
        strong: false,
        padding: EdgeInsets.symmetric(horizontal: 20, vertical: 18),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Tag('Appairage hors bande'),
            SizedBox(height: 10),
            Text('Appairage par QR code éphémère (60 s)',
                style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
            SizedBox(height: 4),
            Text(
              'La clé maître de 256 bits voyage dans le QR code, jamais sur le réseau. '
              'Jeton à usage unique, trois essais au plus.',
              style: TextStyle(fontSize: 12, color: Tone.secondary),
            ),
          ],
        ),
      );
}

class _QrPanel extends StatefulWidget {
  const _QrPanel({required this.c});

  final ElyonController c;

  @override
  State<_QrPanel> createState() => _QrPanelState();
}

class _QrPanelState extends State<_QrPanel> {
  Timer? _tick;

  @override
  void initState() {
    super.initState();
    _syncTicker();
  }

  @override
  void didUpdateWidget(covariant _QrPanel old) {
    super.didUpdateWidget(old);
    _syncTicker();
  }

  // Le decompte n'avance que pendant une session ouverte.
  void _syncTicker() {
    final active = widget.c.pairing.valid;
    if (active && _tick == null) {
      _tick = Timer.periodic(const Duration(seconds: 1), (_) {
        if (!mounted) return;
        setState(() {});
        if (!widget.c.pairing.valid || _remaining() <= 0) {
          _tick?.cancel();
          _tick = null;
        }
      });
    } else if (!active) {
      _tick?.cancel();
      _tick = null;
    }
  }

  int _remaining() {
    final e = widget.c.pairing.expiresAt;
    if (e == null) return 0;
    return (e.difference(DateTime.now()).inMilliseconds / 1000).ceil().clamp(0, 60);
  }

  @override
  void dispose() {
    _tick?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = widget.c.pairing;
    final st = widget.c.state!;
    final left = _remaining();
    final showing = p.valid && left > 0;
    return Panel(
      padding: const EdgeInsets.all(22),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(children: [
            const LogoTile(size: 34),
            const SizedBox(width: 12),
            const Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('Windows 11 — Générateur de session',
                      style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700)),
                  Text('Clé enregistrée par Windows DPAPI (CryptProtectData)',
                      style: TextStyle(fontSize: 11.5, color: Tone.secondary)),
                ],
              ),
            ),
            if (showing) Tag('TTL : $left s', filled: true, size: 11),
          ]),
          const SizedBox(height: 16),
          const Divider(),
          const SizedBox(height: 20),
          Center(
            child: Container(
              width: 292,
              height: 292,
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: Tone.white,
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: Tone.black, width: 2),
              ),
              child: showing
                  ? CustomPaint(painter: QrPainter(p))
                  : _QrPlaceholder(expired: p.active || widget.c.pairing.expiresAt != null),
            ),
          ),
          const SizedBox(height: 14),
          if (showing)
            ClipRRect(
              borderRadius: BorderRadius.circular(99),
              child: LinearProgressIndicator(
                value: left / 60,
                minHeight: 4,
                backgroundColor: Tone.muted,
                color: Tone.black,
              ),
            ),
          const SizedBox(height: 16),
          if (showing) ...[
            const Row(children: [
              Icon(Icons.warning_amber_rounded, size: 16),
              SizedBox(width: 6),
              Expanded(
                child: Text('Ce QR code contient la clé de la session : ne le photographiez pas et ne le partagez pas.',
                    style: TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600)),
              ),
            ]),
            const SizedBox(height: 14),
            OutlinedButton(onPressed: widget.c.cancelPairing, child: const Text('Annuler l\'appairage')),
          ] else
            FilledButton.icon(
              onPressed: st.addresses.isEmpty ? null : widget.c.startPairing,
              icon: const Icon(Icons.qr_code_2_rounded, size: 18),
              label: const Text('Générer un QR code (60 s)'),
            ),
          if (st.addresses.isEmpty) ...[
            const SizedBox(height: 10),
            const Text('Aucun réseau local : connectez le PC au Wi-Fi, au câble ou au point d\'accès du téléphone.',
                style: TextStyle(fontSize: 11.5, color: Tone.danger)),
          ],
          const SizedBox(height: 18),
          Container(
            padding: const EdgeInsets.all(12),
            decoration: BoxDecoration(
              color: Tone.subtle,
              borderRadius: BorderRadius.circular(8),
              border: Border.all(color: Tone.border),
            ),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('elyon://pair?v=1&ip=…&port=${st.port}&uuid=…&key=…&token=…',
                    style: mono(size: 11)),
                const SizedBox(height: 6),
                Text(
                  'Interface : ${st.addresses.isEmpty ? '—' : st.addresses.first} · '
                  'découverte mDNS _elyon._tcp.local',
                  style: mono(size: 10.5, color: Tone.secondary),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _QrPlaceholder extends StatelessWidget {
  const _QrPlaceholder({required this.expired});

  final bool expired;

  @override
  Widget build(BuildContext context) => Container(
        decoration: BoxDecoration(
          color: Tone.subtle,
          borderRadius: BorderRadius.circular(6),
        ),
        alignment: Alignment.center,
        padding: const EdgeInsets.all(20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            const Icon(Icons.qr_code_2_rounded, size: 64, color: Tone.borderStrong),
            const SizedBox(height: 10),
            Text(
              expired ? 'QR code expiré ou fermé' : 'Aucun QR code affiché',
              textAlign: TextAlign.center,
              style: mono(size: 11.5, color: Tone.secondary, weight: FontWeight.w600),
            ),
          ],
        ),
      );
}

/// Dessine les modules du QR code (zone de silence comprise).
class QrPainter extends CustomPainter {
  QrPainter(this.p);

  final PairingSession p;

  @override
  void paint(Canvas canvas, Size size) {
    const quiet = 2;
    final n = p.size + 2 * quiet;
    final cell = size.width / n;
    final paint = Paint()
      ..color = Tone.black
      ..isAntiAlias = false;
    for (var y = 0; y < p.size; y++) {
      for (var x = 0; x < p.size; x++) {
        if (p.black(x, y)) {
          canvas.drawRect(
            Rect.fromLTWH((x + quiet) * cell, (y + quiet) * cell, cell + 0.3, cell + 0.3),
            paint,
          );
        }
      }
    }
  }

  @override
  bool shouldRepaint(QrPainter old) => old.p.modules != p.modules;
}

class _StepsPanel extends StatelessWidget {
  const _StepsPanel();

  @override
  Widget build(BuildContext context) {
    const steps = [
      ('Générer', 'Le PC crée une clé de 256 bits et un jeton à usage unique, valables 60 secondes.'),
      ('Scanner', 'Sur Android, ouvrez Elyon et scannez le QR code affiché ici.'),
      ('Vérifier', 'Le téléphone se connecte et présente le jeton, comparé en temps constant.'),
      ('Enregistrer', 'La clé est rangée par DPAPI sur le PC et par Android Keystore sur le téléphone.'),
    ];
    return Panel(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SectionTitle('Déroulement'),
          const SizedBox(height: 12),
          for (var i = 0; i < steps.length; i++)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Container(
                    width: 24,
                    height: 24,
                    alignment: Alignment.center,
                    decoration: BoxDecoration(color: Tone.black, borderRadius: BorderRadius.circular(5)),
                    child: Text('${i + 1}', style: mono(size: 11.5, weight: FontWeight.w700, color: Tone.white)),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(steps[i].$1, style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700)),
                        Text(steps[i].$2, style: const TextStyle(fontSize: 12, color: Tone.secondary)),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          const Text(
            'En l\'absence de routeur, activez le point d\'accès du téléphone et connectez-y le PC : '
            'Elyon détecte le changement de réseau.',
            style: TextStyle(fontSize: 11.5, color: Tone.secondary),
          ),
          const SizedBox(height: 10),
          const Text(
            'Le téléphone ne se connecte pas ? Classez le Wi-Fi de la maison en réseau Privé dans Windows '
            '(Paramètres > Réseau et Internet), puis ouvrez le port d\'Elyon avec scripts\\firewall.ps1 '
            'en administrateur.',
            style: TextStyle(fontSize: 11.5, color: Tone.secondary),
          ),
        ],
      ),
    );
  }
}

class _PairedPanel extends StatelessWidget {
  const _PairedPanel({required this.c});

  final ElyonController c;

  @override
  Widget build(BuildContext context) {
    final peers = c.state!.peers;
    return Panel(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionTitle('Téléphones appairés (${peers.length})'),
          const SizedBox(height: 12),
          if (peers.isEmpty)
            const Text('Aucun téléphone pour l\'instant.', style: TextStyle(fontSize: 12, color: Tone.secondary))
          else
            for (final p in peers)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Row(children: [
                  Dot(on: p.connected),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(p.id, style: mono(size: 11.5, weight: FontWeight.w600)),
                        Text(p.connected ? 'Connecté' : 'Hors ligne',
                            style: mono(size: 10.5, color: Tone.secondary)),
                      ],
                    ),
                  ),
                  SmallButton(
                    label: 'Oublier',
                    danger: true,
                    onPressed: () => _confirm(
                      context,
                      'Oublier ce téléphone ?',
                      'Sa clé est supprimée du coffre et sa connexion est coupée. Il faudra l\'appairer à nouveau.',
                      () => c.unpair(p),
                    ),
                  ),
                ]),
              ),
          if (peers.length > 1) ...[
            const SizedBox(height: 6),
            Align(
              alignment: Alignment.centerLeft,
              child: SmallButton(
                label: 'Oublier tous les téléphones',
                danger: true,
                onPressed: () => _confirm(
                  context,
                  'Oublier tous les téléphones ?',
                  'Toutes les clés sont supprimées. Il faudra appairer chaque téléphone à nouveau.',
                  c.unpairAll,
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

Future<void> _confirm(BuildContext context, String title, String body, Future<void> Function() action) async {
  final ok = await showDialog<bool>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text(title, style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
      content: Text(body, style: const TextStyle(fontSize: 13)),
      actions: [
        TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Annuler')),
        FilledButton(
          style: FilledButton.styleFrom(backgroundColor: Tone.danger),
          onPressed: () => Navigator.pop(ctx, true),
          child: const Text('Oublier'),
        ),
      ],
    ),
  );
  if (ok == true) await action();
}

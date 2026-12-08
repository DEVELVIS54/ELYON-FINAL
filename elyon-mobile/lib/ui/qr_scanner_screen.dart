// Ecran « QR / Hotspot » : PC appaire, scan du QR code (CameraX + ZXing cote
// Kotlin), collage du lien d'appairage, aide au mode point d'acces.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../bridge/service_bridge.dart';
import 'theme.dart';
import 'widgets.dart';

class PairingPage extends StatefulWidget {
  const PairingPage({super.key, required this.bridge});

  final ElyonBridge bridge;

  @override
  State<PairingPage> createState() => _PairingPageState();
}

class _PairingPageState extends State<PairingPage> {
  final _uri = TextEditingController();
  bool _busy = false;

  @override
  void dispose() {
    _uri.dispose();
    super.dispose();
  }

  Future<void> _run(Future<void> Function() action) async {
    setState(() => _busy = true);
    await action();
    if (mounted) setState(() => _busy = false);
  }

  Future<void> _paste() async {
    final d = await Clipboard.getData(Clipboard.kTextPlain);
    if (d?.text != null) _uri.text = d!.text!.trim();
  }

  @override
  Widget build(BuildContext context) {
    final b = widget.bridge;
    final st = b.state;
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 90),
      children: [
        Panel(
          padding: const EdgeInsets.all(18),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            const Align(alignment: Alignment.centerLeft, child: Tag('Appairage hors bande')),
            const SizedBox(height: 10),
            const Text('Scanner le QR code du PC', style: TextStyle(fontSize: 18, fontWeight: FontWeight.w800)),
            const SizedBox(height: 6),
            const Text(
              'Sur le PC : Elyon › Appairage › « Générer un QR code (60 s) ». La clé de 256 bits voyage '
              'dans le QR code, jamais sur le réseau, et sera rangée dans l\'Android Keystore.',
              style: TextStyle(fontSize: 13, color: Tone.secondary, height: 1.4),
            ),
            const SizedBox(height: 14),
            FilledButton.icon(
              onPressed: _busy ? null : () => _run(b.scan),
              icon: _busy
                  ? const SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2, color: Tone.white))
                  : const Icon(Icons.qr_code_scanner_rounded),
              label: Text(_busy ? 'Appairage en cours…' : (st.paired ? 'Appairer à nouveau' : 'Scanner le QR code')),
            ),
          ]),
        ),
        if (st.paired) ...[
          const SizedBox(height: 14),
          _PairedPc(st: st, bridge: b),
        ],
        const SizedBox(height: 14),
        Panel(
          strong: false,
          padding: const EdgeInsets.all(16),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            const SectionTitle('Sans caméra'),
            const SizedBox(height: 8),
            const Text(
              'Collez le lien elyon://pair… ou importez une capture du QR code depuis l\'écran de scan.',
              style: TextStyle(fontSize: 12.5, color: Tone.secondary),
            ),
            const SizedBox(height: 10),
            TextField(
              controller: _uri,
              minLines: 1,
              maxLines: 3,
              style: mono(size: 12),
              autocorrect: false,
              enableSuggestions: false,
              decoration: InputDecoration(
                hintText: 'elyon://pair?v=1&ip=…',
                suffixIcon: IconButton(onPressed: _paste, icon: const Icon(Icons.content_paste_rounded, size: 20)),
              ),
            ),
            const SizedBox(height: 10),
            OutlinedButton(
              onPressed: _busy
                  ? null
                  : () => _run(() async {
                        if (_uri.text.trim().isEmpty) return;
                        await b.pairUri(_uri.text);
                        _uri.clear();
                      }),
              child: const Text('Appairer avec ce lien'),
            ),
          ]),
        ),
        const SizedBox(height: 14),
        const _Steps(),
        const SizedBox(height: 14),
        Panel(
          strong: false,
          padding: const EdgeInsets.all(16),
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Row(children: [
              const Icon(Icons.wifi_tethering_rounded, size: 20),
              const SizedBox(width: 8),
              const Expanded(child: SectionTitle('Mode point d\'accès')),
              Tag(st.connected ? 'LAN OK' : 'LAN', size: 9.5),
            ]),
            const SizedBox(height: 8),
            const Text(
              'Sans routeur : activez le point d\'accès du téléphone et connectez-y le PC. '
              'Elyon détecte le changement de réseau et se reconnecte seul (dernière adresse, puis mDNS _elyon._tcp.local).',
              style: TextStyle(fontSize: 12.5, color: Tone.secondary, height: 1.4),
            ),
          ]),
        ),
      ],
    );
  }
}

class _PairedPc extends StatelessWidget {
  const _PairedPc({required this.st, required this.bridge});

  final ElyonState st;
  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) => Panel(
        padding: const EdgeInsets.all(16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [
            const Icon(Icons.desktop_windows_outlined, size: 22),
            const SizedBox(width: 10),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text('PC ${st.pcShort}', style: mono(size: 13, weight: FontWeight.w700)),
                Text(st.address ?? 'adresse inconnue', style: mono(size: 11, color: Tone.secondary)),
              ]),
            ),
            Dot(on: st.connected),
            const SizedBox(width: 8),
            Tag(st.connected ? 'Vérifié' : 'Hors ligne', filled: st.connected, size: 9.5),
          ]),
          const SizedBox(height: 12),
          OutlinedButton(
            style: OutlinedButton.styleFrom(foregroundColor: Tone.danger, side: const BorderSide(color: Tone.danger)),
            onPressed: () async {
              final ok = await showDialog<bool>(
                context: context,
                builder: (ctx) => AlertDialog(
                  title: const Text('Oublier ce PC ?', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                  content: const Text('La clé est supprimée du Keystore et la connexion est coupée. Il faudra scanner un nouveau QR code.'),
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
              if (ok == true) await bridge.unpair();
            },
            child: const Text('Oublier ce PC (révoquer la clé)'),
          ),
        ]),
      );
}

class _Steps extends StatelessWidget {
  const _Steps();

  @override
  Widget build(BuildContext context) {
    const steps = [
      ('Générer', 'Le PC crée une clé de 256 bits et un jeton à usage unique, valables 60 secondes.'),
      ('Scanner', 'Le téléphone lit le QR code et se connecte au PC sur le réseau local.'),
      ('Vérifier', 'Le jeton est envoyé chiffré et comparé en temps constant ; trois essais au plus.'),
      ('Enregistrer', 'La clé est rangée par DPAPI sur le PC et par Android Keystore ici.'),
    ];
    return Panel(
      strong: false,
      padding: const EdgeInsets.all(16),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        const SectionTitle('Déroulement'),
        const SizedBox(height: 12),
        for (var i = 0; i < steps.length; i++)
          Padding(
            padding: const EdgeInsets.only(bottom: 10),
            child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Container(
                width: 24,
                height: 24,
                alignment: Alignment.center,
                decoration: BoxDecoration(color: Tone.black, borderRadius: BorderRadius.circular(5)),
                child: Text('${i + 1}', style: mono(size: 12, weight: FontWeight.w700, color: Tone.white)),
              ),
              const SizedBox(width: 12),
              Expanded(
                child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(steps[i].$1, style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w700)),
                  Text(steps[i].$2, style: const TextStyle(fontSize: 12.5, color: Tone.secondary)),
                ]),
              ),
            ]),
          ),
      ]),
    );
  }
}

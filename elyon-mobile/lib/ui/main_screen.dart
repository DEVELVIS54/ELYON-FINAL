// Cadre de l'application Android (en-tete, navigation du bas) et ecran
// « Presse-papiers » : etat de la connexion, envoi au PC, fichiers,
// historique en memoire vive.

import 'package:flutter/material.dart';

import '../bridge/service_bridge.dart';
import 'qr_scanner_screen.dart';
import 'settings_screen.dart';
import 'theme.dart';
import 'widgets.dart';

class MainScreen extends StatefulWidget {
  const MainScreen({super.key, required this.bridge});

  final ElyonBridge bridge;

  @override
  State<MainScreen> createState() => _MainScreenState();
}

class _MainScreenState extends State<MainScreen> {
  int _tab = 0;

  @override
  void initState() {
    super.initState();
    widget.bridge.requestNotifications();
  }

  @override
  Widget build(BuildContext context) {
    final b = widget.bridge;
    return ListenableBuilder(
      listenable: b,
      builder: (context, _) {
        final st = b.state;
        final pages = [
          ClipboardPage(bridge: b, onPair: () => setState(() => _tab = 1)),
          PairingPage(bridge: b),
          SettingsPage(bridge: b),
        ];
        return Scaffold(
          backgroundColor: Tone.subtle,
          body: SafeArea(
            bottom: false,
            child: Column(
              children: [
                _Header(st: st, onSettings: () => setState(() => _tab = 2)),
                Expanded(
                  child: Stack(children: [
                    Positioned.fill(child: pages[_tab]),
                    Positioned(left: 16, right: 16, bottom: 12, child: _MessageBar(bridge: b)),
                  ]),
                ),
              ],
            ),
          ),
          bottomNavigationBar: _BottomNav(index: _tab, onTap: (i) => setState(() => _tab = i)),
        );
      },
    );
  }
}

class _Header extends StatelessWidget {
  const _Header({required this.st, required this.onSettings});

  final ElyonState st;
  final VoidCallback onSettings;

  @override
  Widget build(BuildContext context) {
    final label = switch (st.status) {
      'connected' => 'ACTIF',
      'connecting' || 'pairing' => 'CONNEXION',
      'waiting' => 'HORS LIGNE',
      'error' => 'À REFAIRE',
      _ => st.paired ? 'HORS LIGNE' : 'NON APPAIRÉ',
    };
    return Container(
      decoration: const BoxDecoration(
        color: Tone.subtle,
        border: Border(bottom: BorderSide(color: Tone.border)),
      ),
      padding: const EdgeInsets.fromLTRB(16, 10, 12, 10),
      child: Row(children: [
        const LogoTile(size: 36),
        const SizedBox(width: 12),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Row(children: [
              const Flexible(
                child: Text('Elyon Android',
                    maxLines: 1, overflow: TextOverflow.ellipsis, style: TextStyle(fontSize: 16, fontWeight: FontWeight.w800)),
              ),
              const SizedBox(width: 6),
              Tag('v${st.version.isEmpty ? '—' : st.version}', size: 9.5),
            ]),
            const SizedBox(height: 2),
            Text(
              st.paired ? 'Keystore • PC ${st.pcShort}' : 'Keystore • aucun PC appairé',
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: mono(size: 11, color: Tone.secondary),
            ),
          ]),
        ),
        Tag(label, filled: st.connected, size: 10),
        IconButton(
          tooltip: 'Réglages',
          onPressed: onSettings,
          icon: const Icon(Icons.settings_outlined, size: 22),
        ),
      ]),
    );
  }
}

class _BottomNav extends StatelessWidget {
  const _BottomNav({required this.index, required this.onTap});

  final int index;
  final ValueChanged<int> onTap;

  @override
  Widget build(BuildContext context) {
    Widget item(int i, IconData icon, String label) {
      final sel = index == i;
      return Expanded(
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 4),
          child: Material(
            color: sel ? Tone.black : Tone.white,
            shape: RoundedRectangleBorder(
              borderRadius: BorderRadius.circular(8),
              side: BorderSide(color: sel ? Tone.black : Tone.border),
            ),
            child: InkWell(
              key: ValueKey('nav-$i'),
              borderRadius: BorderRadius.circular(8),
              onTap: () => onTap(i),
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 9),
                child: Column(mainAxisSize: MainAxisSize.min, children: [
                  Icon(icon, size: 20, color: sel ? Tone.white : Tone.black),
                  const SizedBox(height: 3),
                  Text(label,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: mono(size: 11, weight: FontWeight.w700, color: sel ? Tone.white : Tone.black)),
                ]),
              ),
            ),
          ),
        ),
      );
    }

    return Container(
      decoration: const BoxDecoration(color: Tone.subtle, border: Border(top: BorderSide(color: Tone.border))),
      child: SafeArea(
        top: false,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(8, 8, 8, 6),
          child: Row(children: [
            item(0, Icons.content_paste_rounded, 'Presse-papiers'),
            item(1, Icons.qr_code_2_rounded, 'QR / Hotspot'),
            item(2, Icons.settings_outlined, 'Paramètres'),
          ]),
        ),
      ),
    );
  }
}

class _MessageBar extends StatelessWidget {
  const _MessageBar({required this.bridge});

  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) => ValueListenableBuilder<(String, bool)?>(
        valueListenable: bridge.message,
        builder: (context, m, _) {
          if (m == null) return const SizedBox.shrink();
          return Material(
            color: m.$2 ? Tone.danger : Tone.black,
            borderRadius: BorderRadius.circular(10),
            elevation: 6,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(14, 12, 6, 12),
              child: Row(children: [
                Icon(m.$2 ? Icons.error_outline_rounded : Icons.check_rounded, color: Tone.white, size: 18),
                const SizedBox(width: 10),
                Expanded(child: Text(m.$1, style: const TextStyle(color: Tone.white, fontSize: 13, fontWeight: FontWeight.w600))),
                IconButton(
                  onPressed: () => bridge.message.value = null,
                  icon: const Icon(Icons.close_rounded, color: Tone.white, size: 18),
                  visualDensity: VisualDensity.compact,
                ),
              ]),
            ),
          );
        },
      );
}

/// Ecran principal : etat, envoi, fichiers, historique.
class ClipboardPage extends StatelessWidget {
  const ClipboardPage({super.key, required this.bridge, required this.onPair});

  final ElyonBridge bridge;
  final VoidCallback onPair;

  @override
  Widget build(BuildContext context) {
    final st = bridge.state;
    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 90),
      children: [
        _StatusCard(st: st, bridge: bridge, onPair: onPair),
        if (st.paired) ...[
          const SizedBox(height: 14),
          _SendCard(st: st, bridge: bridge),
        ],
        for (final t in st.transfers.take(4)) ...[
          const SizedBox(height: 10),
          _TransferTile(t: t, bridge: bridge),
        ],
        const SizedBox(height: 18),
        SectionTitle(
          'Historique RAM (${st.history.length}/${st.historyMax})',
          trailing: Text(_ttl(st.settings.historyTtl), style: mono(size: 11, color: Tone.secondary)),
        ),
        const SizedBox(height: 10),
        if (st.history.isEmpty)
          Container(
            padding: const EdgeInsets.all(18),
            alignment: Alignment.center,
            decoration: BoxDecoration(
              color: Tone.white,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: Tone.border),
            ),
            child: Text('Mémoire vide — aucun élément actif.', style: mono(size: 12, color: Tone.secondary)),
          )
        else
          Container(
            decoration: BoxDecoration(
              color: Tone.white,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: Tone.border),
            ),
            clipBehavior: Clip.antiAlias,
            child: Column(children: [
              for (var i = 0; i < st.history.length; i++) ...[
                if (i > 0) const Divider(),
                _HistoryRow(item: st.history[i], active: i == 0, bridge: bridge),
              ],
            ]),
          ),
        if (st.history.isNotEmpty) ...[
          const SizedBox(height: 12),
          Row(children: [
            const Icon(Icons.memory_rounded, size: 15, color: Tone.secondary),
            const SizedBox(width: 6),
            const Expanded(
              child: Text('Jamais écrit sur le stockage. Chaque élément retiré est écrasé par des zéros.',
                  style: TextStyle(fontSize: 11.5, color: Tone.secondary)),
            ),
            TextButton(
              onPressed: () => _confirmPurge(context),
              child: Text('PURGER (0x00)', style: mono(size: 12, weight: FontWeight.w700)),
            ),
          ]),
        ],
      ],
    );
  }

  static String _ttl(String t) => switch (t) {
        '15m' => '15 min',
        'session' => 'jusqu\'à la fermeture',
        _ => '1 h',
      };

  Future<void> _confirmPurge(BuildContext context) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Purger l\'historique ?', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
        content: const Text('Les éléments en mémoire sont écrasés par des zéros.'),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Annuler')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Purger')),
        ],
      ),
    );
    if (ok == true) await bridge.clearHistory();
  }
}

class _StatusCard extends StatelessWidget {
  const _StatusCard({required this.st, required this.bridge, required this.onPair});

  final ElyonState st;
  final ElyonBridge bridge;
  final VoidCallback onPair;

  @override
  Widget build(BuildContext context) {
    if (!st.paired) {
      return Panel(
        padding: const EdgeInsets.all(18),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          const Align(alignment: Alignment.centerLeft, child: Tag('Première utilisation', filled: true)),
          const SizedBox(height: 12),
          const Text('Appairez ce téléphone avec votre PC', style: TextStyle(fontSize: 18, fontWeight: FontWeight.w800)),
          const SizedBox(height: 6),
          const Text(
            'Sur le PC, ouvrez Elyon › Appairage › « Générer un QR code », puis scannez-le. '
            'La clé reste sur vos deux appareils : aucun compte, aucun serveur.',
            style: TextStyle(fontSize: 13, color: Tone.secondary, height: 1.4),
          ),
          if (st.error != null) ...[
            const SizedBox(height: 10),
            Text(st.error!, style: const TextStyle(fontSize: 12.5, color: Tone.danger, fontWeight: FontWeight.w600)),
          ],
          const SizedBox(height: 16),
          FilledButton.icon(
            key: const ValueKey('scan'),
            onPressed: bridge.scan,
            icon: const Icon(Icons.qr_code_scanner_rounded),
            label: const Text('Scanner le QR code du PC'),
          ),
          const SizedBox(height: 8),
          OutlinedButton(onPressed: onPair, child: const Text('Autres options d\'appairage')),
        ]),
      );
    }
    final (title, detail) = switch (st.status) {
      'connected' => ('Connecté au PC', 'Liaison chiffrée AES-256-GCM avec ${st.host}.'),
      'connecting' || 'pairing' => ('Connexion au PC…', st.host.isEmpty ? 'Recherche sur le réseau local.' : 'Essai sur ${st.host}.'),
      'error' => ('Appairage à refaire', st.error ?? 'Le PC ne reconnaît plus ce téléphone.'),
      _ => ('PC hors de portée', st.error == null ? 'Nouvel essai automatique dès que le PC est joignable.' : 'Dernière erreur : ${st.error}'),
    };
    return Panel(
      padding: const EdgeInsets.all(18),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(children: [
          Dot(on: st.connected, size: 10),
          const SizedBox(width: 10),
          Expanded(child: Text(title, style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w800))),
          Tag(st.saver ? 'Mode économe' : 'Mode actif', size: 9.5),
        ]),
        const SizedBox(height: 6),
        Text(detail, style: const TextStyle(fontSize: 13, color: Tone.secondary, height: 1.35)),
        const SizedBox(height: 10),
        Text('PC ${st.pcShort} · ${st.address ?? 'adresse inconnue'}', style: mono(size: 11.5, color: Tone.secondary)),
        if (!st.connected) ...[
          const SizedBox(height: 12),
          OutlinedButton.icon(
            onPressed: bridge.reconnect,
            icon: const Icon(Icons.refresh_rounded, size: 18),
            label: const Text('Réessayer maintenant'),
          ),
        ],
      ]),
    );
  }
}

class _SendCard extends StatelessWidget {
  const _SendCard({required this.st, required this.bridge});

  final ElyonState st;
  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) {
    return Panel(
      strong: false,
      padding: const EdgeInsets.all(16),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        const SectionTitle('Android → PC'),
        const SizedBox(height: 10),
        FilledButton.icon(
          key: const ValueKey('send-clipboard'),
          onPressed: st.connected ? bridge.sendClipboard : null,
          icon: const Icon(Icons.send_rounded, size: 18),
          label: const Text('Envoyer le presse-papiers au PC'),
        ),
        const SizedBox(height: 8),
        OutlinedButton.icon(
          onPressed: st.connected ? bridge.pickFiles : null,
          icon: const Icon(Icons.upload_file_rounded, size: 18),
          label: const Text('Envoyer un fichier'),
        ),
        const SizedBox(height: 12),
        const Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Icon(Icons.bolt_rounded, size: 18),
          SizedBox(width: 8),
          Expanded(
            child: Text.rich(
              TextSpan(children: [
                TextSpan(text: 'Plus rapide : la tuile ', style: TextStyle(color: Tone.secondary)),
                TextSpan(text: '« Elyon : envoyer »', style: TextStyle(fontWeight: FontWeight.w700)),
                TextSpan(
                    text: ' des Réglages rapides, ou « Partager › Envoyer au PC ». '
                        'Android interdit de lire le presse-papiers en arrière-plan.',
                    style: TextStyle(color: Tone.secondary)),
              ]),
              style: TextStyle(fontSize: 12.5, height: 1.35),
            ),
          ),
        ]),
        Align(
          alignment: Alignment.centerLeft,
          child: TextButton.icon(
            onPressed: bridge.addTile,
            icon: const Icon(Icons.add_box_outlined, size: 18),
            label: const Text('Ajouter la tuile'),
          ),
        ),
      ]),
    );
  }
}

class _HistoryRow extends StatelessWidget {
  const _HistoryRow({required this.item, required this.active, required this.bridge});

  final HistoryItem item;
  final bool active;
  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) {
    return Container(
      color: active ? Tone.subtle : Tone.white,
      padding: const EdgeInsets.fromLTRB(12, 10, 4, 10),
      child: Row(children: [
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Wrap(spacing: 6, runSpacing: 4, crossAxisAlignment: WrapCrossAlignment.center, children: [
              if (active) const Tag('Actif', filled: true, size: 9.5),
              Tag(item.fromPc ? 'PC' : 'Android', size: 9.5),
              Text('${formatTime(item.time)} · ${item.rich ? 'HTML' : 'TEXTE'} · ${formatBytes(item.size)}',
                  style: mono(size: 10.5, color: Tone.secondary)),
            ]),
            const SizedBox(height: 5),
            Text(item.preview.replaceAll('\n', ' ⏎ '), maxLines: 2, overflow: TextOverflow.ellipsis, style: mono(size: 12.5)),
          ]),
        ),
        IconButton(
          tooltip: 'Copier et envoyer',
          onPressed: () => bridge.useHistory(item.id),
          icon: const Icon(Icons.content_copy_rounded, size: 20),
        ),
        IconButton(
          tooltip: 'Effacer (0x00)',
          onPressed: () => bridge.deleteHistory(item.id),
          icon: const Icon(Icons.close_rounded, size: 20),
        ),
      ]),
    );
  }
}

class _TransferTile extends StatelessWidget {
  const _TransferTile({required this.t, required this.bridge});

  final Transfer t;
  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) {
    final String status;
    if (t.asking) {
      status = 'Le PC veut envoyer ce fichier (${formatBytes(t.total)}).';
    } else if (t.failed) {
      status = 'Interrompu : ${t.failure}';
    } else if (t.running) {
      status = '${(t.progress * 100).round()} % · ${formatBytes(t.done)} / ${formatBytes(t.total)}';
    } else {
      status = t.incoming ? 'Reçu dans Téléchargements/Elyon' : 'Envoyé au PC';
    }
    return Panel(
      strong: t.asking,
      padding: const EdgeInsets.all(14),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Row(children: [
          Icon(t.incoming ? Icons.download_rounded : Icons.upload_rounded, size: 20),
          const SizedBox(width: 10),
          Expanded(
            child: Text(t.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w700)),
          ),
          Tag(t.incoming ? 'PC → Android' : 'Android → PC', size: 9.5),
        ]),
        const SizedBox(height: 6),
        Text(status, style: TextStyle(fontSize: 12.5, color: t.failed ? Tone.danger : Tone.secondary)),
        if (t.running) ...[
          const SizedBox(height: 8),
          ClipRRect(
            borderRadius: BorderRadius.circular(99),
            child: LinearProgressIndicator(value: t.progress, minHeight: 4, color: Tone.black, backgroundColor: Tone.muted),
          ),
        ],
        if (t.asking) ...[
          const SizedBox(height: 10),
          Row(children: [
            Expanded(child: OutlinedButton(onPressed: () => bridge.answerFile(t.id, false), child: const Text('Refuser'))),
            const SizedBox(width: 10),
            Expanded(child: FilledButton(onPressed: () => bridge.answerFile(t.id, true), child: const Text('Accepter'))),
          ]),
        ],
      ]),
    );
  }
}

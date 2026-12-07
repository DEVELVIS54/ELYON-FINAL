// Ecran « Vue d'ensemble » : etat de la synchronisation, element actif,
// historique en memoire vive, telephones et reseau.

import 'package:flutter/material.dart';

import '../api/models.dart';
import '../state/controller.dart';
import 'theme.dart';
import 'widgets.dart';

class OverviewPage extends StatelessWidget {
  const OverviewPage({super.key, required this.c, required this.onOpenPairing});

  final ElyonController c;
  final VoidCallback onOpenPairing;

  @override
  Widget build(BuildContext context) {
    final st = c.state!;
    return LayoutBuilder(builder: (context, box) {
      final wide = box.maxWidth >= 1040;
      final main = _ClipboardPanel(c: c);
      final side = Column(
        children: [
          _PhonesPanel(c: c, onOpenPairing: onOpenPairing),
          const SizedBox(height: 20),
          _NetworkPanel(st: st),
        ],
      );
      return ListView(
        padding: const EdgeInsets.fromLTRB(28, 24, 28, 32),
        children: [
          _StatusBanner(c: c),
          const SizedBox(height: 20),
          if (wide)
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(flex: 7, child: main),
                const SizedBox(width: 20),
                Expanded(flex: 5, child: side),
              ],
            )
          else ...[
            main,
            const SizedBox(height: 20),
            side,
          ],
        ],
      );
    });
  }
}

class _StatusBanner extends StatelessWidget {
  const _StatusBanner({required this.c});

  final ElyonController c;

  @override
  Widget build(BuildContext context) {
    final st = c.state!;
    final String title;
    final String detail;
    if (st.paused) {
      title = 'Synchronisation en pause';
      detail = 'Les copies restent sur chaque appareil. Rien n\'est envoyé ni reçu.';
    } else if (st.paired == 0) {
      title = 'Aucun téléphone appairé';
      detail = 'Appairez votre téléphone Android avec le QR code pour commencer.';
    } else if (st.connected == 0) {
      title = 'Téléphone hors ligne';
      detail = 'Elyon attend la connexion du téléphone sur le réseau local.';
    } else {
      title = 'Dernier élément copié = élément prêt à coller sur les deux appareils';
      detail = 'Règle Last-Write-Wins (horodatage, numéro de séquence, appareil) · '
          'aucun serveur · mémoire effacée par des zéros.';
    }
    return Panel(
      padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 18),
      child: Row(
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(children: [
                  Tag(st.paused ? 'En pause' : (st.connected > 0 ? 'État actif unifié' : 'En attente'), filled: true),
                  const SizedBox(width: 10),
                  Flexible(
                    child: Text(
                      st.connected == 0
                          ? '${st.paired} appairé${st.paired > 1 ? 's' : ''} · aucun connecté'
                          : '${st.connected} téléphone${st.connected > 1 ? 's' : ''} connecté${st.connected > 1 ? 's' : ''}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: mono(size: 11.5, color: Tone.secondary),
                    ),
                  ),
                ]),
                const SizedBox(height: 10),
                Text(title, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                const SizedBox(height: 4),
                Text(detail, style: const TextStyle(fontSize: 12, color: Tone.secondary)),
              ],
            ),
          ),
          const SizedBox(width: 16),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              OutlinedButton.icon(
                onPressed: () => c.setPaused(!st.paused),
                icon: Icon(st.paused ? Icons.play_arrow_rounded : Icons.pause_rounded, size: 18),
                label: Text(st.paused ? 'Reprendre' : 'Mettre en pause'),
              ),
              Tooltip(
                message: st.connected == 0 ? 'Aucun téléphone connecté' : 'Envoyer un fichier au téléphone',
                child: FilledButton.icon(
                  onPressed: st.connected == 0 ? null : c.sendFile,
                  icon: const Icon(Icons.upload_file_rounded, size: 18),
                  label: const Text('Envoyer un fichier'),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}

class _ClipboardPanel extends StatelessWidget {
  const _ClipboardPanel({required this.c});

  final ElyonController c;

  @override
  Widget build(BuildContext context) {
    final st = c.state!;
    final active = c.active;
    return Container(
      decoration: BoxDecoration(
        color: Tone.white,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: Tone.black),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Container(
            color: Tone.subtle,
            padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 12),
            child: Row(children: [
              const Tag('Presse-papiers Windows 11'),
              const SizedBox(width: 10),
              const Expanded(
                child: Text('Collage direct avec Ctrl+V, sans ouvrir cette fenêtre',
                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                    overflow: TextOverflow.ellipsis),
              ),
              Text('Port TCP ${st.port}', style: mono(size: 11, color: Tone.secondary)),
            ]),
          ),
          const Divider(),
          Padding(
            padding: const EdgeInsets.all(18),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                SectionTitle('Élément actif',
                    trailing: active == null
                        ? null
                        : Tag(active.origin == ItemOrigin.pc
                            ? 'Origine : PC'
                            : 'Origine : Android ${shortUuid(active.sender)}', filled: true)),
                const SizedBox(height: 10),
                _ActiveItem(item: active),
                const SizedBox(height: 22),
                SectionTitle(
                  'Historique RAM volatile (${c.history.length}/${st.historyMax} éléments max)',
                  trailing: Text(_ttlLabel(st.historyTtl), style: mono(size: 11, color: Tone.secondary)),
                ),
                const SizedBox(height: 10),
                _HistoryList(c: c),
                const SizedBox(height: 14),
                Row(children: [
                  const Icon(Icons.memory_rounded, size: 15, color: Tone.secondary),
                  const SizedBox(width: 6),
                  const Expanded(
                    child: Text(
                      'Jamais écrit sur le disque. Chaque élément retiré est écrasé par des zéros.',
                      style: TextStyle(fontSize: 11.5, color: Tone.secondary),
                    ),
                  ),
                  OutlinedButton(
                    onPressed: c.history.isEmpty ? null : () => _confirmPurge(context),
                    style: OutlinedButton.styleFrom(
                      textStyle: mono(size: 11.5, weight: FontWeight.w700),
                      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                    ),
                    child: const Text('PURGER LA RAM (0x00)'),
                  ),
                ]),
              ],
            ),
          ),
        ],
      ),
    );
  }

  static String _ttlLabel(String ttl) => switch (ttl) {
        '15m' => 'Durée de vie : 15 min · zéro disque',
        'session' => 'Jusqu\'à la fermeture · zéro disque',
        _ => 'Durée de vie : 1 h · zéro disque',
      };

  Future<void> _confirmPurge(BuildContext context) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Purger l\'historique ?', style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
        content: const Text(
          'Les éléments en mémoire sont écrasés par des zéros. Le contenu actuel du presse-papiers Windows reste collable.',
          style: TextStyle(fontSize: 13),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Annuler')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('Purger')),
        ],
      ),
    );
    if (ok == true) await c.clearHistory();
  }
}

class _ActiveItem extends StatelessWidget {
  const _ActiveItem({required this.item});

  final HistoryItem? item;

  @override
  Widget build(BuildContext context) {
    final it = item;
    return Container(
      constraints: const BoxConstraints(minHeight: 64),
      padding: const EdgeInsets.all(14),
      decoration: BoxDecoration(
        color: Tone.subtle,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: Tone.border),
      ),
      child: it == null
          ? Text('Rien de copié pour l\'instant. Copiez un texte sur le PC ou sur le téléphone.',
              style: mono(size: 12, color: Tone.secondary))
          : Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SelectableText(
                  it.preview.isEmpty ? '(vide)' : it.preview + (it.truncated ? ' …' : ''),
                  minLines: 1,
                  maxLines: 4,
                  style: mono(size: 12.5),
                ),
                const SizedBox(height: 10),
                Row(children: [
                  Expanded(
                    child: Text(
                      'Format : ${_kindLabel(it.kind)} · ${formatBytes(it.size)} · ${formatTime(it.timestamp)}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: mono(size: 11, color: Tone.secondary),
                    ),
                  ),
                  const SizedBox(width: 8),
                  const Icon(Icons.check_rounded, size: 14),
                  const SizedBox(width: 4),
                  const Text('Prêt pour ', style: TextStyle(fontSize: 11.5, fontWeight: FontWeight.w600)),
                  const Kbd('Ctrl+V'),
                ]),
              ],
            ),
    );
  }
}

String _kindLabel(ItemKind k) => switch (k) {
      ItemKind.rich => 'TEXT/PLAIN + CF_HTML (assaini)',
      ItemKind.image => 'IMAGE',
      ItemKind.text => 'TEXT/PLAIN',
    };

class _HistoryList extends StatelessWidget {
  const _HistoryList({required this.c});

  final ElyonController c;

  @override
  Widget build(BuildContext context) {
    if (c.history.isEmpty) {
      return Container(
        padding: const EdgeInsets.all(18),
        alignment: Alignment.center,
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: Tone.border),
        ),
        child: Text('Mémoire vide — aucun élément actif.', style: mono(size: 12, color: Tone.secondary)),
      );
    }
    return Container(
      decoration: BoxDecoration(
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: Tone.border),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        children: [
          for (var i = 0; i < c.history.length; i++) ...[
            if (i > 0) const Divider(),
            _HistoryRow(c: c, item: c.history[i], active: i == 0),
          ],
        ],
      ),
    );
  }
}

class _HistoryRow extends StatefulWidget {
  const _HistoryRow({required this.c, required this.item, required this.active});

  final ElyonController c;
  final HistoryItem item;
  final bool active;

  @override
  State<_HistoryRow> createState() => _HistoryRowState();
}

class _HistoryRowState extends State<_HistoryRow> {
  bool _hover = false;

  @override
  Widget build(BuildContext context) {
    final it = widget.item;
    final exp = it.expiresAt;
    return MouseRegion(
      onEnter: (_) => setState(() => _hover = true),
      onExit: (_) => setState(() => _hover = false),
      child: Container(
        color: widget.active || _hover ? Tone.subtle : Tone.white,
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
        child: Row(
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Wrap(
                    spacing: 6,
                    runSpacing: 4,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      if (widget.active) const Tag('Actif', filled: true, size: 9.5),
                      Tag(it.origin == ItemOrigin.pc ? 'PC' : 'Android', size: 9.5),
                      Text(
                        '${formatTime(it.timestamp)} · ${_kindShort(it.kind)} · ${formatBytes(it.size)}'
                        '${exp != null ? ' · expire dans ${formatRemaining(exp.difference(DateTime.now()))}' : ''}',
                        style: mono(size: 10.5, color: Tone.secondary),
                      ),
                    ],
                  ),
                  const SizedBox(height: 5),
                  Text(
                    it.preview.replaceAll('\n', ' ⏎ '),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: mono(size: 12),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 12),
            SmallButton(
              label: 'Utiliser',
              tooltip: 'Remettre dans le presse-papiers et envoyer au téléphone',
              onPressed: it.kind == ItemKind.image ? null : () => widget.c.useItem(it),
            ),
            const SizedBox(width: 6),
            SmallButton(
              label: '',
              icon: Icons.close_rounded,
              tooltip: 'Effacer cet élément (0x00)',
              onPressed: () => widget.c.deleteItem(it),
            ),
          ],
        ),
      ),
    );
  }

  static String _kindShort(ItemKind k) => switch (k) {
        ItemKind.rich => 'TEXTE + HTML',
        ItemKind.image => 'IMAGE',
        ItemKind.text => 'TEXTE',
      };
}

class _PhonesPanel extends StatelessWidget {
  const _PhonesPanel({required this.c, required this.onOpenPairing});

  final ElyonController c;
  final VoidCallback onOpenPairing;

  @override
  Widget build(BuildContext context) {
    final st = c.state!;
    return Panel(
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SectionTitle('Téléphones Android',
              trailing: Tag(st.connected > 0 ? 'Connecté' : 'Hors ligne', filled: st.connected > 0)),
          const SizedBox(height: 12),
          if (st.peers.isEmpty)
            Container(
              padding: const EdgeInsets.all(14),
              decoration: BoxDecoration(
                color: Tone.subtle,
                borderRadius: BorderRadius.circular(8),
                border: Border.all(color: Tone.border),
              ),
              child: const Text(
                'Aucun téléphone appairé. Scannez le QR code avec l\'application Elyon Android.',
                style: TextStyle(fontSize: 12, color: Tone.secondary),
              ),
            )
          else
            for (final p in st.peers)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Container(
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: p.connected ? Tone.black : Tone.border),
                  ),
                  child: Row(children: [
                    const Icon(Icons.phone_android_rounded, size: 20),
                    const SizedBox(width: 10),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text('Android · ${p.shortId}',
                              style: mono(size: 12, weight: FontWeight.w700)),
                          Text(
                            p.connected ? 'Connecté · ${_host(p.address)}' : 'Appairé · hors ligne',
                            style: mono(size: 10.5, color: Tone.secondary),
                          ),
                        ],
                      ),
                    ),
                    Dot(on: p.connected),
                  ]),
                ),
              ),
          const SizedBox(height: 6),
          OutlinedButton.icon(
            onPressed: onOpenPairing,
            icon: const Icon(Icons.qr_code_2_rounded, size: 18),
            label: Text(st.peers.isEmpty ? 'Appairer un téléphone' : 'Appairer un autre téléphone'),
          ),
        ],
      ),
    );
  }

  static String _host(String addr) {
    final i = addr.lastIndexOf(':');
    return i > 0 ? addr.substring(0, i) : addr;
  }
}

class _NetworkPanel extends StatelessWidget {
  const _NetworkPanel({required this.st});

  final ServiceState st;

  @override
  Widget build(BuildContext context) {
    Widget line(String k, String v) => Padding(
          padding: const EdgeInsets.symmetric(vertical: 5),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              SizedBox(width: 128, child: Text(k, style: const TextStyle(fontSize: 12, color: Tone.secondary))),
              Expanded(child: SelectableText(v, style: mono(size: 11.5, weight: FontWeight.w600))),
            ],
          ),
        );
    return Panel(
      strong: false,
      padding: const EdgeInsets.all(18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const SectionTitle('Réseau local & sécurité', trailing: Tag('P2P · zéro cloud')),
          const SizedBox(height: 10),
          line('Adresse du PC', st.addresses.isEmpty ? 'Aucun réseau local' : st.addresses.join(', ')),
          line('Port TCP', '${st.port}'),
          line('Découverte', '_elyon._tcp.local (mDNS)'),
          line('Chiffrement', 'AES-256-GCM · une clé par sens'),
          line('Anti-écho', 'SHA-256 · verrou de 400 ms'),
          line('Identifiant PC', shortUuid(st.deviceId)),
          line('Version', 'Elyon ${st.version}'),
        ],
      ),
    );
  }
}

// Ecran « Parametres » du telephone : synchronisation, fichiers,
// confidentialite, energie. Chaque changement est valide par le coeur Kotlin.

import 'package:flutter/material.dart';

import '../bridge/service_bridge.dart';
import 'theme.dart';
import 'widgets.dart';

class SettingsPage extends StatelessWidget {
  const SettingsPage({super.key, required this.bridge});

  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) {
    final st = bridge.state;
    final s = st.settings;
    void set(String k, Object v) => bridge.updateSettings({k: v});

    const sizes = <int, String>{
      0: 'Toujours demander',
      1 << 20: '1 Mo',
      10 << 20: '10 Mo',
      50 << 20: '50 Mo',
      100 << 20: '100 Mo',
      500 << 20: '500 Mo',
      1 << 30: '1 Go',
    };
    final sizeItems = Map<int, String>.of(sizes);
    sizeItems.putIfAbsent(s.autoAcceptMaxBytes, () => formatBytes(s.autoAcceptMaxBytes));

    return ListView(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 90),
      children: [
        _Group(title: '1. Synchronisation', tag: '4 flux', rows: [
          _Row(
            title: 'Sens de synchronisation',
            text: 'Le dernier élément copié devient actif partout (Last-Write-Wins).',
            below: SizedBox(
              width: double.infinity,
              child: SegmentedButton<String>(
                showSelectedIcon: false,
                style: _seg,
                segments: const [
                  ButtonSegment(value: 'both', label: Text('Deux sens')),
                  ButtonSegment(value: 'pc-to-phone', label: Text('PC → Tél.')),
                  ButtonSegment(value: 'phone-to-pc', label: Text('Tél. → PC')),
                ],
                selected: {s.direction},
                onSelectionChanged: (v) => set('direction', v.first),
              ),
            ),
          ),
          _Row(
            title: 'Texte enrichi',
            text: 'Gras, listes, tableaux et liens conservés. HTML assaini à la réception (liste blanche).',
            control: CompactSwitch(value: s.richText, onChanged: (v) => set('rich_text', v)),
          ),
          _Row(
            title: 'Rétention RAM (10 éléments)',
            text: 'Écrasement par des zéros à l\'expiration. Rien n\'est écrit sur le stockage.',
            control: _Drop<String>(
              value: s.historyTtl,
              items: const {'15m': '15 min', '1h': '1 heure', 'session': 'À la fermeture'},
              onChanged: (v) => set('history_ttl', v),
            ),
          ),
        ]),
        const SizedBox(height: 14),
        _Group(title: '2. Fichiers & anti-fuite', tag: 'AES-256-GCM', rows: [
          _Row(
            title: 'Acceptation automatique',
            text: 'Au-delà, Elyon demande avant de recevoir. Destination : Téléchargements/Elyon.',
            control: _Drop<int>(value: s.autoAcceptMaxBytes, items: sizeItems, onChanged: (v) => set('auto_accept_max_bytes', v)),
          ),
          const _Row(
            title: 'Gestionnaires de mots de passe',
            text: 'Copies marquées sensibles (EXTRA_IS_SENSITIVE) jamais lues ni transmises. Toujours actif.',
            control: CompactSwitch(value: true, onChanged: null),
          ),
          _Row(
            title: 'Notifications discrètes',
            text: 'Aucun contenu sur l\'écran verrouillé.',
            control: CompactSwitch(value: s.discreet, onChanged: (v) => set('discreet_notifications', v)),
          ),
          const _Row(
            title: 'Clé 256 bits',
            text: 'Chiffrée par une clé Android Keystore non exportable, exclue des sauvegardes.',
            control: Icon(Icons.lock_rounded, size: 20),
          ),
        ]),
        const SizedBox(height: 14),
        _Group(title: '3. Énergie & système', tag: st.saver ? 'Économe' : 'Actif', rows: [
          _Row(
            title: 'Mode d\'énergie',
            text: st.saver
                ? 'Économe : écran éteint sur batterie, keepalive toutes les 30 s.'
                : 'Actif : écran allumé ou en charge, keepalive toutes les 15 s.',
            control: Tag(st.saver ? 'Économe' : 'Actif', filled: !st.saver, size: 10),
          ),
          _Row(
            title: 'Optimisation de la batterie',
            text: st.batteryExempt
                ? 'Elyon est exempté : la connexion tient écran éteint.'
                : 'Certains constructeurs coupent les applications en arrière-plan. Exemptez Elyon pour garder la connexion.',
            control: SmallButton(label: st.batteryExempt ? 'Réglé' : 'Régler', onPressed: bridge.openBatterySettings),
          ),
          _Row(
            title: 'Notifications',
            text: 'Indispensables pour « Copié depuis PC — Appuyer pour copier ».',
            control: SmallButton(label: 'Ouvrir', onPressed: bridge.openNotificationSettings),
          ),
          _Row(
            title: 'Tuile des Réglages rapides',
            text: 'Un balayage, un appui : le presse-papiers part au PC.',
            control: SmallButton(label: 'Ajouter', onPressed: bridge.addTile),
          ),
        ]),
        const SizedBox(height: 18),
        Center(
          child: Text(
            'Elyon ${st.version} · téléphone ${st.phoneUuid.length >= 8 ? st.phoneUuid.substring(0, 8) : '—'}\n'
            'Zéro cloud · zéro télémétrie · aucun service Google',
            textAlign: TextAlign.center,
            style: mono(size: 11, color: Tone.secondary),
          ),
        ),
      ],
    );
  }

  static final _seg = ButtonStyle(
    visualDensity: VisualDensity.compact,
    textStyle: WidgetStatePropertyAll(mono(size: 11.5, weight: FontWeight.w600)),
    backgroundColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? Tone.black : Tone.white),
    foregroundColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? Tone.white : Tone.black),
    side: const WidgetStatePropertyAll(BorderSide(color: Tone.black)),
    shape: WidgetStatePropertyAll(RoundedRectangleBorder(borderRadius: BorderRadius.circular(8))),
  );
}

class _Group extends StatelessWidget {
  const _Group({required this.title, required this.tag, required this.rows});

  final String title;
  final String tag;
  final List<Widget> rows;

  @override
  Widget build(BuildContext context) => Container(
        decoration: BoxDecoration(color: Tone.white, borderRadius: BorderRadius.circular(12)),
        // Bord peint par-dessus l'en-tete gris, pour des coins nets.
        foregroundDecoration: BoxDecoration(
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: Tone.black),
        ),
        clipBehavior: Clip.antiAlias,
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Container(
            color: Tone.subtle,
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 12),
            child: SectionTitle(title, trailing: Tag(tag, size: 9.5)),
          ),
          for (final r in rows) ...[const Divider(), r],
        ]),
      );
}

class _Row extends StatelessWidget {
  const _Row({required this.title, required this.text, this.control, this.below});

  final String title;
  final String text;
  final Widget? control;
  final Widget? below;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 13),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Text(title, style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w700)),
                const SizedBox(height: 3),
                Text(text, style: const TextStyle(fontSize: 12, color: Tone.secondary, height: 1.35)),
              ]),
            ),
            if (control != null) ...[const SizedBox(width: 12), control!],
          ]),
          if (below != null) ...[const SizedBox(height: 10), below!],
        ]),
      );
}

class _Drop<T> extends StatelessWidget {
  const _Drop({required this.value, required this.items, required this.onChanged});

  final T value;
  final Map<T, String> items;
  final ValueChanged<T> onChanged;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 10),
        decoration: BoxDecoration(
          color: Tone.white,
          borderRadius: BorderRadius.circular(8),
          border: Border.all(color: Tone.black),
        ),
        child: DropdownButtonHideUnderline(
          child: DropdownButton<T>(
            value: value,
            isDense: true,
            dropdownColor: Tone.white,
            borderRadius: BorderRadius.circular(8),
            style: mono(size: 12, weight: FontWeight.w600),
            icon: const Icon(Icons.expand_more_rounded, size: 18),
            items: [for (final e in items.entries) DropdownMenuItem<T>(value: e.key, child: Text(e.value))],
            onChanged: (v) {
              if (v != null) onChanged(v);
            },
          ),
        ),
      );
}

// Ecran « Parametres » : les dix cles de la section 7 du cahier des charges.
// Le service valide strictement les valeurs avant de les chiffrer (DPAPI).

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../api/models.dart';
import '../state/controller.dart';
import 'theme.dart';
import 'widgets.dart';

class SettingsPage extends StatefulWidget {
  const SettingsPage({super.key, required this.c});

  final ElyonController c;

  @override
  State<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends State<SettingsPage> {
  late Settings _edit;
  late final TextEditingController _port;
  late final TextEditingController _dir;
  List<String> _problems = const [];
  bool _saving = false;

  Settings get _saved => widget.c.settings!;

  @override
  void initState() {
    super.initState();
    _edit = _saved.copy();
    _port = TextEditingController(text: '${_edit.port}');
    _dir = TextEditingController(text: _edit.receiveDir);
  }

  @override
  void dispose() {
    _port.dispose();
    _dir.dispose();
    super.dispose();
  }

  bool get _dirty => _edit != _saved;

  void _set(void Function(Settings s) f) => setState(() {
        f(_edit);
        _problems = const [];
      });

  void _reset() => setState(() {
        _edit = _saved.copy();
        _port.text = '${_edit.port}';
        _dir.text = _edit.receiveDir;
        _problems = const [];
      });

  Future<void> _save() async {
    setState(() => _saving = true);
    final problems = await widget.c.saveSettings(_edit);
    if (!mounted) return;
    setState(() {
      _saving = false;
      _problems = problems ?? const [];
    });
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        Expanded(
          child: LayoutBuilder(builder: (context, box) {
            final cols = box.maxWidth >= 1100 ? 3 : (box.maxWidth >= 760 ? 2 : 1);
            final groups = [_syncGroup(), _filesGroup(), _systemGroup()];
            return ListView(
              padding: const EdgeInsets.fromLTRB(28, 24, 28, 24),
              children: [
                _header(),
                const SizedBox(height: 20),
                _grid(groups, cols),
              ],
            );
          }),
        ),
        _saveBar(),
      ],
    );
  }

  Widget _grid(List<Widget> items, int cols) {
    final rows = <Widget>[];
    for (var i = 0; i < items.length; i += cols) {
      final slice = items.sublist(i, (i + cols).clamp(0, items.length));
      rows.add(IntrinsicHeight(
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            for (var j = 0; j < cols; j++) ...[
              if (j > 0) const SizedBox(width: 20),
              Expanded(child: j < slice.length ? slice[j] : const SizedBox()),
            ],
          ],
        ),
      ));
      rows.add(const SizedBox(height: 20));
    }
    return Column(children: rows);
  }

  Widget _header() => const Panel(
        padding: EdgeInsets.symmetric(horizontal: 20, vertical: 18),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Tag('Configuration & sécurité', filled: true),
            SizedBox(height: 10),
            Text('Paramètres système & charte anti-fuite',
                style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
            SizedBox(height: 4),
            Text(
              'Les paramètres sont chiffrés dans le coffre Elyon (Windows DPAPI). '
              'Une valeur invalide est refusée, jamais corrigée en silence.',
              style: TextStyle(fontSize: 12, color: Tone.secondary),
            ),
          ],
        ),
      );

  Widget _group(String title, String tag, List<Widget> rows) => Container(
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
              padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 14),
              child: SectionTitle(title, trailing: Tag(tag)),
            ),
            for (final r in rows) ...[const Divider(), r],
          ],
        ),
      );

  Widget _syncGroup() => _group('1. Synchronisation & RAM', '4 flux', [
        SettingRow(
          title: 'Sens de synchronisation',
          description: 'Le dernier élément copié devient actif partout (Last-Write-Wins).',
          control: const SizedBox(),
          below: SizedBox(
            width: double.infinity,
            child: SegmentedButton<String>(
              showSelectedIcon: false,
              style: _segStyle,
              segments: const [
                ButtonSegment(value: 'both', label: Text('Deux sens')),
                ButtonSegment(value: 'pc-to-phone', label: Text('PC → Android')),
                ButtonSegment(value: 'phone-to-pc', label: Text('Android → PC')),
              ],
              selected: {_edit.direction},
              onSelectionChanged: (v) => _set((s) => s.direction = v.first),
            ),
          ),
        ),
        SettingRow(
          title: 'Texte enrichi (CF_HTML)',
          description: 'Structure conservée (gras, listes, tableaux, liens). HTML assaini par liste blanche.',
          control: CompactSwitch(value: _edit.richText, onChanged: (v) => _set((s) => s.richText = v)),
        ),
        SettingRow(
          title: 'Rétention RAM (10 éléments max)',
          description: 'Écrasement par des zéros à l\'expiration. Rien n\'est écrit sur le disque.',
          control: _dropdown<String>(
            value: _edit.historyTtl,
            items: const {'15m': '15 minutes', '1h': '1 heure', 'session': 'À la fermeture'},
            onChanged: (v) => _set((s) => s.historyTtl = v),
          ),
        ),
      ]);

  Widget _filesGroup() {
    const sizes = <int, String>{
      0: 'Toujours demander',
      1 << 20: '1 Mo',
      10 << 20: '10 Mo',
      50 << 20: '50 Mo',
      100 << 20: '100 Mo',
      500 << 20: '500 Mo',
      1 << 30: '1 Go',
    };
    final items = Map<int, String>.of(sizes);
    if (!items.containsKey(_edit.autoAcceptMaxBytes)) {
      items[_edit.autoAcceptMaxBytes] = formatBytes(_edit.autoAcceptMaxBytes);
    }
    final home = widget.c.state?.receiveDir ?? '';
    return _group('2. Fichiers & anti-fuite', 'AES-256-GCM', [
      SettingRow(
        title: 'Acceptation automatique',
        description: 'Au-delà de ce seuil, Elyon demande avant de recevoir un fichier.',
        control: _dropdown<int>(
          value: _edit.autoAcceptMaxBytes,
          items: items,
          onChanged: (v) => _set((s) => s.autoAcceptMaxBytes = v),
        ),
      ),
      SettingRow(
        title: 'Dossier de réception',
        description: 'Vide : dossier par défaut. Un nom existant reçoit un suffixe « (1) ».',
        control: const SizedBox(),
        below: TextField(
          controller: _dir,
          style: mono(size: 12),
          decoration: InputDecoration(hintText: home.isEmpty ? r'Downloads\Elyon' : home),
          inputFormatters: [LengthLimitingTextInputFormatter(260)],
          onChanged: (v) => _set((s) => s.receiveDir = v.trim()),
        ),
      ),
      const SettingRow(
        title: 'Filtrage des gestionnaires de mots de passe',
        description: 'Bitwarden, KeePass, 1Password… : jamais lus, transmis ni journalisés. Toujours actif en 1.0.',
        control: CompactSwitch(value: true, onChanged: null),
      ),
      SettingRow(
        title: 'Stockage des clés 256 bits',
        description: 'Windows : DPAPI (CryptProtectData) · Android : Keystore matériel.',
        control: const Icon(Icons.lock_rounded, size: 18),
      ),
    ]);
  }

  Widget _systemGroup() {
    final port = int.tryParse(_port.text);
    final portError = port == null || port < 1024 || port > 65535 ? 'Entre 1024 et 65535' : null;
    return _group('3. Réseau & système', 'P2P local', [
      SettingRow(
        title: 'Port TCP',
        description: 'Port d\'écoute d\'Elyon sur le réseau local. Changement pris en compte au redémarrage.',
        control: SizedBox(
          width: 110,
          child: TextField(
            controller: _port,
            style: mono(size: 12.5, weight: FontWeight.w600),
            textAlign: TextAlign.center,
            keyboardType: TextInputType.number,
            inputFormatters: [FilteringTextInputFormatter.digitsOnly, LengthLimitingTextInputFormatter(5)],
            decoration: InputDecoration(errorText: portError, errorStyle: const TextStyle(fontSize: 10)),
            onChanged: (v) => _set((s) => s.port = int.tryParse(v) ?? 0),
          ),
        ),
      ),
      SettingRow(
        title: 'Reconnexion automatique',
        description: 'Dernière adresse connue, puis découverte mDNS lors d\'un changement de réseau.',
        control: CompactSwitch(value: _edit.autoReconnect, onChanged: (v) => _set((s) => s.autoReconnect = v)),
      ),
      SettingRow(
        title: 'Démarrer dans la zone de notification',
        description: 'Désactivé : cette fenêtre s\'ouvre au lancement d\'Elyon.',
        control: CompactSwitch(value: _edit.startInTray, onChanged: (v) => _set((s) => s.startInTray = v)),
      ),
      SettingRow(
        title: 'Notifications discrètes',
        description: 'Aucun contenu ni nom de fichier dans les notifications de Windows.',
        control: CompactSwitch(
            value: _edit.discreetNotifications, onChanged: (v) => _set((s) => s.discreetNotifications = v)),
      ),
      SettingRow(
        title: 'Quitter Elyon',
        description: 'Arrête la synchronisation et efface l\'historique de la mémoire.',
        control: SmallButton(label: 'Quitter', danger: true, onPressed: _confirmQuit),
      ),
    ]);
  }

  Future<void> _confirmQuit() async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Quitter Elyon ?', style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
        content: const Text(
          'La synchronisation s\'arrête et l\'historique est effacé. Relancez elyon.exe pour reprendre.',
          style: TextStyle(fontSize: 13),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('Annuler')),
          FilledButton(
            style: FilledButton.styleFrom(backgroundColor: Tone.danger),
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Quitter'),
          ),
        ],
      ),
    );
    if (ok == true) await widget.c.quitService();
  }

  Widget _saveBar() {
    final dirty = _dirty;
    return Container(
      decoration: const BoxDecoration(
        color: Tone.white,
        border: Border(top: BorderSide(color: Tone.border)),
      ),
      padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 12),
      child: Row(
        children: [
          Expanded(
            child: _problems.isNotEmpty
                ? Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      for (final p in _problems)
                        Text('• $p', style: mono(size: 11.5, color: Tone.danger, weight: FontWeight.w600)),
                    ],
                  )
                : Text(
                    dirty ? 'Modifications non enregistrées.' : 'Paramètres à jour · chiffrés par DPAPI.',
                    style: mono(size: 11.5, color: dirty ? Tone.black : Tone.secondary, weight: FontWeight.w600),
                  ),
          ),
          TextButton(onPressed: dirty && !_saving ? _reset : null, child: const Text('Annuler les modifications')),
          const SizedBox(width: 8),
          FilledButton(
            onPressed: dirty && !_saving ? _save : null,
            child: Text(_saving ? 'Enregistrement…' : 'Enregistrer'),
          ),
        ],
      ),
    );
  }

  static final _segStyle = ButtonStyle(
    visualDensity: VisualDensity.compact,
    textStyle: WidgetStatePropertyAll(mono(size: 11.5, weight: FontWeight.w600)),
    backgroundColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? Tone.black : Tone.white),
    foregroundColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? Tone.white : Tone.black),
    side: const WidgetStatePropertyAll(BorderSide(color: Tone.black)),
    shape: WidgetStatePropertyAll(RoundedRectangleBorder(borderRadius: BorderRadius.circular(6))),
  );

  Widget _dropdown<T>({
    required T value,
    required Map<T, String> items,
    required ValueChanged<T> onChanged,
  }) =>
      Container(
        padding: const EdgeInsets.symmetric(horizontal: 10),
        decoration: BoxDecoration(
          color: Tone.white,
          borderRadius: BorderRadius.circular(6),
          border: Border.all(color: Tone.black),
        ),
        child: DropdownButtonHideUnderline(
          child: DropdownButton<T>(
            value: value,
            isDense: true,
            focusColor: Colors.transparent,
            dropdownColor: Tone.white,
            borderRadius: BorderRadius.circular(8),
            style: mono(size: 12, weight: FontWeight.w600),
            icon: const Icon(Icons.expand_more_rounded, size: 18),
            items: [
              for (final e in items.entries) DropdownMenuItem<T>(value: e.key, child: Text(e.value)),
            ],
            onChanged: (v) {
              if (v != null) onChanged(v);
            },
          ),
        ),
      );
}

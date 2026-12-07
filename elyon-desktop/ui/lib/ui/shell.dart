// Cadre de la fenetre : barre superieure (identite, etat, onglets), contenu
// de l'onglet choisi, bandeau de message et pied de page.

import 'package:flutter/material.dart';

import '../state/controller.dart';
import 'overview_page.dart';
import 'pairing_page.dart';
import 'settings_page.dart';
import 'theme.dart';
import 'widgets.dart';

enum AppTab { overview, pairing, settings }

class Shell extends StatefulWidget {
  const Shell({super.key, required this.c, this.initialTab = AppTab.overview});

  final ElyonController c;
  final AppTab initialTab;

  @override
  State<Shell> createState() => _ShellState();
}

/// Onglet d'ouverture demande par la variable ELYON_UI_TAB (overview,
/// pairing ou settings) ; toute autre valeur ouvre la vue d'ensemble.
AppTab tabFromName(String? name) => switch (name) {
      'pairing' => AppTab.pairing,
      'settings' => AppTab.settings,
      _ => AppTab.overview,
    };

class _ShellState extends State<Shell> {
  late AppTab _tab = widget.initialTab;

  void _go(AppTab t) => setState(() => _tab = t);

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: widget.c,
      builder: (context, _) {
        final c = widget.c;
        Widget body;
        if (c.state == null || c.settings == null) {
          body = c.link == Link.offline ? const _Offline() : const _Loading();
        } else {
          body = switch (_tab) {
            AppTab.overview => OverviewPage(c: c, onOpenPairing: () => _go(AppTab.pairing)),
            AppTab.pairing => PairingPage(c: c),
            AppTab.settings => SettingsPage(c: c),
          };
        }
        return Scaffold(
          body: Column(
            children: [
              _TopBar(c: c, tab: _tab, onTab: _go),
              if (c.link == Link.offline && c.state != null) const _OfflineStrip(),
              Expanded(
                child: Stack(
                  children: [
                    Positioned.fill(child: body),
                    if (c.toast != null)
                      Positioned(
                        right: 24,
                        bottom: 20,
                        child: _Toast(text: c.toast!, error: c.toastIsError, onClose: c.dismissToast),
                      ),
                  ],
                ),
              ),
              const _Footer(),
            ],
          ),
        );
      },
    );
  }
}

class _TopBar extends StatelessWidget {
  const _TopBar({required this.c, required this.tab, required this.onTab});

  final ElyonController c;
  final AppTab tab;
  final ValueChanged<AppTab> onTab;

  @override
  Widget build(BuildContext context) {
    final st = c.state;
    final online = c.link == Link.online && st != null;
    final String status;
    if (!online) {
      status = 'SERVICE INJOIGNABLE';
    } else if (st.paused) {
      status = 'AES-256-GCM • EN PAUSE';
    } else if (st.connected > 0) {
      status = 'AES-256-GCM • P2P ACTIF';
    } else {
      status = 'AES-256-GCM • EN ATTENTE';
    }
    return Container(
      decoration: const BoxDecoration(
        color: Tone.white,
        border: Border(bottom: BorderSide(color: Tone.border)),
      ),
      padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 12),
      child: LayoutBuilder(builder: (context, box) {
        // Libelles complets, courts, puis icones seules selon la largeur.
        final w = box.maxWidth;
        final mode = w >= 1240 ? 2 : (w >= 860 ? 1 : 0);
        String label(String full, String short) => mode == 2 ? full : (mode == 1 ? short : '');
        return Row(
          children: [
            const LogoTile(size: 38),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(children: [
                    const Text('ELYON',
                        style: TextStyle(fontSize: 16, fontWeight: FontWeight.w800, letterSpacing: -0.2)),
                    const SizedBox(width: 8),
                    Tag(st == null ? 'v—' : 'v${st.version}', size: 10),
                    const SizedBox(width: 8),
                    Flexible(
                      child: Container(
                        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                        decoration: BoxDecoration(
                          color: Tone.subtle,
                          borderRadius: BorderRadius.circular(4),
                          border: Border.all(color: Tone.border),
                        ),
                        child: Row(mainAxisSize: MainAxisSize.min, children: [
                          Dot(on: online && st.connected > 0 && !st.paused, size: 7),
                          const SizedBox(width: 6),
                          Flexible(
                            child: Text(status,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: mono(size: 10.5, weight: FontWeight.w600)),
                          ),
                        ]),
                      ),
                    ),
                  ]),
                  const SizedBox(height: 2),
                  const Text(
                    'Presse-papiers unifié temps réel • Windows 11 & Android • zéro cloud',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 11.5, color: Tone.secondary),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 16),
            _TabButton(
              key: const ValueKey('tab-overview'),
              label: label("Vue d'ensemble", "Vue d'ensemble"),
              tooltip: "Vue d'ensemble",
              icon: Icons.dashboard_outlined,
              selected: tab == AppTab.overview,
              onTap: () => onTab(AppTab.overview),
            ),
            const SizedBox(width: 8),
            _TabButton(
              key: const ValueKey('tab-pairing'),
              label: label('Appairage & réseau', 'Appairage'),
              tooltip: 'Appairage',
              icon: Icons.qr_code_2_rounded,
              selected: tab == AppTab.pairing,
              badge: c.pairing.valid,
              onTap: () => onTab(AppTab.pairing),
            ),
            const SizedBox(width: 8),
            _TabButton(
              key: const ValueKey('tab-settings'),
              label: label('Paramètres & anti-fuite', 'Paramètres'),
              tooltip: 'Paramètres & anti-fuite',
              icon: Icons.settings_outlined,
              selected: tab == AppTab.settings,
              onTap: () => onTab(AppTab.settings),
            ),
          ],
        );
      }),
    );
  }
}

class _TabButton extends StatelessWidget {
  const _TabButton({
    super.key,
    required this.label,
    required this.tooltip,
    required this.icon,
    required this.selected,
    required this.onTap,
    this.badge = false,
  });

  final String label;
  final String tooltip;
  final IconData icon;
  final bool selected;
  final bool badge;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final button = Material(
      color: selected ? Tone.black : Tone.white,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(6),
        side: BorderSide(color: selected ? Tone.black : Tone.border),
      ),
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(6),
        hoverColor: selected ? Colors.transparent : Tone.muted,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            Icon(icon, size: 16, color: selected ? Tone.white : Tone.black),
            if (label.isNotEmpty) ...[
              const SizedBox(width: 7),
              Text(label,
                  style: TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                    color: selected ? Tone.white : Tone.black,
                  )),
            ],
            if (badge) ...[
              const SizedBox(width: 7),
              Container(
                width: 7,
                height: 7,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: selected ? Tone.white : Tone.black,
                ),
              ),
            ],
          ]),
        ),
      ),
    );
    return label.isEmpty ? Tooltip(message: tooltip, child: button) : button;
  }
}

class _Toast extends StatelessWidget {
  const _Toast({required this.text, required this.error, required this.onClose});

  final String text;
  final bool error;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) => Material(
        color: error ? Tone.danger : Tone.black,
        borderRadius: BorderRadius.circular(8),
        elevation: 6,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 460),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(14, 10, 6, 10),
            child: Row(mainAxisSize: MainAxisSize.min, children: [
              Icon(error ? Icons.error_outline_rounded : Icons.check_rounded, size: 16, color: Tone.white),
              const SizedBox(width: 10),
              Flexible(child: Text(text, style: mono(size: 12, color: Tone.white, weight: FontWeight.w600))),
              IconButton(
                onPressed: onClose,
                iconSize: 16,
                visualDensity: VisualDensity.compact,
                color: Tone.white,
                icon: const Icon(Icons.close_rounded),
              ),
            ]),
          ),
        ),
      );
}

class _OfflineStrip extends StatelessWidget {
  const _OfflineStrip();

  @override
  Widget build(BuildContext context) => Container(
        width: double.infinity,
        color: Tone.black,
        padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 8),
        child: Text('Connexion au service Elyon perdue — nouvel essai en cours…',
            style: mono(size: 11.5, color: Tone.white, weight: FontWeight.w600)),
      );
}

class _Loading extends StatelessWidget {
  const _Loading();

  @override
  Widget build(BuildContext context) => const Center(
        child: SizedBox(width: 22, height: 22, child: CircularProgressIndicator(strokeWidth: 2, color: Tone.black)),
      );
}

class _Offline extends StatelessWidget {
  const _Offline();

  @override
  Widget build(BuildContext context) => Center(
        child: Panel(
          padding: const EdgeInsets.all(28),
          child: SizedBox(
            width: 420,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Icon(Icons.link_off_rounded, size: 36),
                const SizedBox(height: 12),
                const Text('Service Elyon injoignable', style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
                const SizedBox(height: 6),
                Text(
                  'elyon.exe ne répond pas. Relancez-le : cette fenêtre se reconnectera seule.',
                  textAlign: TextAlign.center,
                  style: mono(size: 12, color: Tone.secondary),
                ),
              ],
            ),
          ),
        ),
      );
}

class _Footer extends StatelessWidget {
  const _Footer();

  @override
  Widget build(BuildContext context) => Container(
        decoration: const BoxDecoration(
          color: Tone.white,
          border: Border(top: BorderSide(color: Tone.border)),
        ),
        padding: const EdgeInsets.symmetric(horizontal: 28, vertical: 9),
        child: Row(children: [
          Expanded(
            child: Text('ELYON • Synchronisation P2P souveraine (Windows 11 + Android)',
                maxLines: 1, overflow: TextOverflow.ellipsis, style: mono(size: 10.5, color: Tone.secondary)),
          ),
          const SizedBox(width: 16),
          Expanded(
            child: Text('AES-256-GCM • Zéro cloud • Zéro télémétrie',
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                textAlign: TextAlign.right,
                style: mono(size: 10.5, color: Tone.secondary)),
          ),
        ]),
      );
}

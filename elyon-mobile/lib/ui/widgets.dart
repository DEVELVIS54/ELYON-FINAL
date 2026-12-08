// Composants communs (repris de la fenetre du PC pour une identite commune).

import 'package:flutter/material.dart';

import 'theme.dart';

/// Carte a bordure fine (noire si [strong]).
class Panel extends StatelessWidget {
  const Panel({
    super.key,
    required this.child,
    this.strong = true,
    this.padding = const EdgeInsets.all(20),
    this.color = Tone.white,
    this.radius = 12,
  });

  final Widget child;
  final bool strong;
  final EdgeInsets padding;
  final Color color;
  final double radius;

  @override
  Widget build(BuildContext context) => Container(
        padding: padding,
        decoration: BoxDecoration(
          color: color,
          borderRadius: BorderRadius.circular(radius),
          border: Border.all(color: strong ? Tone.black : Tone.border),
        ),
        child: child,
      );
}

/// Etiquette en majuscules a chasse fixe (« ACTIF », « PC », ...).
class Tag extends StatelessWidget {
  const Tag(this.text, {super.key, this.filled = false, this.size = 10.5});

  final String text;
  final bool filled;
  final double size;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
        decoration: BoxDecoration(
          color: filled ? Tone.black : Tone.white,
          borderRadius: BorderRadius.circular(4),
          border: Border.all(color: Tone.black),
        ),
        child: Text(
          text.toUpperCase(),
          style: mono(
            size: size,
            weight: FontWeight.w700,
            color: filled ? Tone.white : Tone.black,
            letterSpacing: 0.4,
          ),
        ),
      );
}

/// Titre de section : petites capitales espacees.
class SectionTitle extends StatelessWidget {
  const SectionTitle(this.text, {super.key, this.trailing});

  final String text;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) => Row(
        children: [
          Expanded(
            child: Text(
              text.toUpperCase(),
              style: const TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w700,
                letterSpacing: 0.8,
              ),
            ),
          ),
          ?trailing,
        ],
      );
}

/// Pastille d'etat (pleine = actif).
class Dot extends StatelessWidget {
  const Dot({super.key, required this.on, this.size = 8});

  final bool on;
  final double size;

  @override
  Widget build(BuildContext context) => Container(
        width: size,
        height: size,
        decoration: BoxDecoration(
          shape: BoxShape.circle,
          color: on ? Tone.black : Tone.white,
          border: Border.all(color: on ? Tone.black : Tone.faint, width: 1.5),
        ),
      );
}

/// Ligne de parametre : libelle, description, commande a droite.
class SettingRow extends StatelessWidget {
  const SettingRow({
    super.key,
    required this.title,
    required this.description,
    required this.control,
    this.below,
  });

  final String title;
  final String description;
  final Widget control;
  final Widget? below;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.center,
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(title,
                          style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700)),
                      const SizedBox(height: 3),
                      Text(description,
                          style: const TextStyle(fontSize: 11.5, color: Tone.secondary, height: 1.35)),
                    ],
                  ),
                ),
                const SizedBox(width: 16),
                control,
              ],
            ),
            if (below != null) ...[const SizedBox(height: 10), below!],
          ],
        ),
      );
}

/// Interrupteur a l'echelle des lignes de parametres.
class CompactSwitch extends StatelessWidget {
  const CompactSwitch({super.key, required this.value, required this.onChanged});

  final bool value;
  final ValueChanged<bool>? onChanged;

  @override
  Widget build(BuildContext context) => SizedBox(
        width: 46,
        height: 28,
        child: FittedBox(
          fit: BoxFit.contain,
          child: Switch(value: value, onChanged: onChanged),
        ),
      );
}

/// Touche de clavier (« Ctrl+V »).
class Kbd extends StatelessWidget {
  const Kbd(this.text, {super.key});

  final String text;

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
        decoration: BoxDecoration(
          color: Tone.white,
          borderRadius: BorderRadius.circular(4),
          border: Border.all(color: Tone.border),
        ),
        child: Text(text, style: mono(size: 11, weight: FontWeight.w600)),
      );
}

/// Bouton compact a bordure (actions secondaires des listes).
class SmallButton extends StatelessWidget {
  const SmallButton({
    super.key,
    required this.label,
    required this.onPressed,
    this.icon,
    this.tooltip,
    this.danger = false,
  });

  final String label;
  final VoidCallback? onPressed;
  final IconData? icon;
  final String? tooltip;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final fg = danger ? Tone.danger : Tone.black;
    final b = OutlinedButton(
      onPressed: onPressed,
      style: OutlinedButton.styleFrom(
        foregroundColor: fg,
        side: BorderSide(color: danger ? Tone.danger : Tone.border),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
        minimumSize: const Size(0, 30),
        textStyle: mono(size: 11.5, weight: FontWeight.w600),
      ).copyWith(
        side: WidgetStateProperty.resolveWith((s) => BorderSide(
              color: s.contains(WidgetState.hovered) ? fg : (danger ? Tone.danger : Tone.border),
            )),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (icon != null) ...[Icon(icon, size: 14), if (label.isNotEmpty) const SizedBox(width: 6)],
          if (label.isNotEmpty) Text(label),
        ],
      ),
    );
    return tooltip == null ? b : Tooltip(message: tooltip!, child: b);
  }
}

/// Logo Elyon : presse-papiers et deux fleches de synchronisation, dessine a
/// partir du meme trace que l'icone du PC (grille 24 x 24).
class ElyonMark extends StatelessWidget {
  const ElyonMark({super.key, this.size = 22, this.color = Tone.white});

  final double size;
  final Color color;

  @override
  Widget build(BuildContext context) =>
      CustomPaint(size: Size.square(size), painter: _MarkPainter(color));
}

class _MarkPainter extends CustomPainter {
  _MarkPainter(this.color);

  final Color color;

  @override
  void paint(Canvas canvas, Size size) {
    final s = size.width / 24;
    canvas.scale(s);
    final stroke = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = 2
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    const r = Radius.circular(2);
    final board = Path()
      ..moveTo(16, 4)
      ..lineTo(18, 4)
      ..arcToPoint(const Offset(20, 6), radius: r)
      ..lineTo(20, 20)
      ..arcToPoint(const Offset(18, 22), radius: r)
      ..lineTo(6, 22)
      ..arcToPoint(const Offset(4, 20), radius: r)
      ..lineTo(4, 6)
      ..arcToPoint(const Offset(6, 4), radius: r)
      ..lineTo(8, 4);
    canvas.drawPath(board, stroke);
    canvas.drawRRect(
      RRect.fromLTRBR(8, 2, 16, 6, const Radius.circular(1)),
      Paint()..color = color,
    );
    final arrows = Path()
      ..moveTo(9, 12)
      ..lineTo(15, 12)
      ..moveTo(13, 10)
      ..lineTo(15, 12)
      ..lineTo(13, 14)
      ..moveTo(15, 16)
      ..lineTo(9, 16)
      ..moveTo(11, 14)
      ..lineTo(9, 16)
      ..lineTo(11, 18);
    canvas.drawPath(arrows, stroke);
  }

  @override
  bool shouldRepaint(_MarkPainter old) => old.color != color;
}

/// Tuile noire portant le logo.
class LogoTile extends StatelessWidget {
  const LogoTile({super.key, this.size = 36});

  final double size;

  @override
  Widget build(BuildContext context) => Container(
        width: size,
        height: size,
        decoration: BoxDecoration(
          color: Tone.black,
          borderRadius: BorderRadius.circular(size * 0.18),
        ),
        alignment: Alignment.center,
        child: ElyonMark(size: size * 0.6),
      );
}

String formatBytes(int n) {
  if (n < 1024) return '$n o';
  if (n < 1 << 20) return '${(n / 1024).toStringAsFixed(n < 10 << 10 ? 1 : 0)} Ko';
  if (n < 1 << 30) return '${(n / (1 << 20)).toStringAsFixed(n < 10 << 20 ? 1 : 0)} Mo';
  return '${(n / (1 << 30)).toStringAsFixed(1)} Go';
}

String two(int n) => n.toString().padLeft(2, '0');

String formatTime(DateTime t) => '${two(t.hour)}:${two(t.minute)}:${two(t.second)}';

String shortUuid(String id) => id.length > 8 ? id.substring(0, 8) : id;

/// Duree restante lisible (« 42 min », « 35 s »).
String formatRemaining(Duration d) {
  if (d.isNegative) return '0 s';
  if (d.inMinutes >= 1) return '${d.inMinutes} min';
  return '${d.inSeconds} s';
}

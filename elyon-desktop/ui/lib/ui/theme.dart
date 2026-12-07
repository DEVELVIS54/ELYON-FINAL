// Theme monochrome d'Elyon (cahier des charges 3.8 : blanc #FFFFFF, noir
// #000000), repris de la maquette : gris neutres, bordures fines, chiffres et
// identifiants en police a chasse fixe. Polices du systeme uniquement (aucun
// telechargement).

import 'package:flutter/material.dart';

abstract final class Tone {
  static const black = Color(0xFF000000);
  static const white = Color(0xFFFFFFFF);
  static const subtle = Color(0xFFFAFAFA);
  static const muted = Color(0xFFF4F4F5);
  static const border = Color(0xFFE4E4E7);
  static const borderStrong = Color(0xFFD4D4D8);
  static const secondary = Color(0xFF71717A);
  static const faint = Color(0xFFA1A1AA);
  static const danger = Color(0xFFB91C1C);
}

const String sansFont = 'Segoe UI';
const String monoFont = 'Cascadia Mono';
const List<String> monoFallback = ['Consolas', 'Courier New'];

TextStyle mono({
  double size = 12,
  FontWeight weight = FontWeight.w500,
  Color color = Tone.black,
  double? letterSpacing,
}) =>
    TextStyle(
      fontFamily: monoFont,
      fontFamilyFallback: monoFallback,
      fontSize: size,
      fontWeight: weight,
      color: color,
      letterSpacing: letterSpacing,
      height: 1.35,
    );

ThemeData buildTheme() {
  const scheme = ColorScheme.light(
    primary: Tone.black,
    onPrimary: Tone.white,
    secondary: Tone.black,
    onSecondary: Tone.white,
    surface: Tone.white,
    onSurface: Tone.black,
    error: Tone.danger,
    outline: Tone.border,
  );
  final base = ThemeData(
    useMaterial3: true,
    colorScheme: scheme,
    fontFamily: sansFont,
    scaffoldBackgroundColor: Tone.subtle,
    splashFactory: NoSplash.splashFactory,
    visualDensity: VisualDensity.compact,
  );
  final shape = RoundedRectangleBorder(borderRadius: BorderRadius.circular(6));
  return base.copyWith(
    textTheme: base.textTheme.apply(bodyColor: Tone.black, displayColor: Tone.black),
    dividerTheme: const DividerThemeData(color: Tone.border, thickness: 1, space: 1),
    tooltipTheme: TooltipThemeData(
      decoration: BoxDecoration(color: Tone.black, borderRadius: BorderRadius.circular(4)),
      textStyle: mono(size: 11, color: Tone.white),
      waitDuration: const Duration(milliseconds: 400),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        backgroundColor: Tone.black,
        foregroundColor: Tone.white,
        disabledBackgroundColor: Tone.muted,
        disabledForegroundColor: Tone.faint,
        shape: shape,
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
        textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        foregroundColor: Tone.black,
        side: const BorderSide(color: Tone.black),
        shape: shape,
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
        textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(
        foregroundColor: Tone.black,
        shape: shape,
        textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
      ),
    ),
    switchTheme: SwitchThemeData(
      thumbColor: WidgetStateProperty.resolveWith((s) =>
          s.contains(WidgetState.disabled) ? Tone.borderStrong : Tone.white),
      trackColor: WidgetStateProperty.resolveWith((s) {
        if (s.contains(WidgetState.disabled)) {
          return s.contains(WidgetState.selected) ? Tone.secondary : Tone.muted;
        }
        return s.contains(WidgetState.selected) ? Tone.black : Tone.borderStrong;
      }),
      trackOutlineColor: const WidgetStatePropertyAll(Colors.transparent),
      materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
    ),
    inputDecorationTheme: InputDecorationTheme(
      isDense: true,
      filled: true,
      fillColor: Tone.subtle,
      contentPadding: const EdgeInsets.symmetric(horizontal: 10, vertical: 11),
      hintStyle: mono(size: 12, color: Tone.faint),
      enabledBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(6),
        borderSide: const BorderSide(color: Tone.border),
      ),
      focusedBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(6),
        borderSide: const BorderSide(color: Tone.black),
      ),
      errorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(6),
        borderSide: const BorderSide(color: Tone.danger),
      ),
      focusedErrorBorder: OutlineInputBorder(
        borderRadius: BorderRadius.circular(6),
        borderSide: const BorderSide(color: Tone.danger),
      ),
    ),
    scrollbarTheme: ScrollbarThemeData(
      thumbColor: WidgetStateProperty.resolveWith(
          (s) => s.contains(WidgetState.hovered) ? Tone.black : Tone.borderStrong),
      thickness: const WidgetStatePropertyAll(5),
      radius: const Radius.circular(99),
    ),
    dialogTheme: DialogThemeData(
      backgroundColor: Tone.white,
      surfaceTintColor: Colors.transparent,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(12),
        side: const BorderSide(color: Tone.black),
      ),
    ),
  );
}

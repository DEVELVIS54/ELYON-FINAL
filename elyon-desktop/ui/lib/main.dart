// Fenetre Elyon pour Windows 11.
//
// Ce processus n'affiche que l'interface : le reseau P2P, la cryptographie et
// le presse-papiers restent dans le service elyon.exe, qui lance cette
// fenetre et lui transmet l'adresse (127.0.0.1) et le jeton de son API locale.

import 'dart:io';

import 'package:flutter/material.dart';

import 'api/client.dart';
import 'state/controller.dart';
import 'ui/shell.dart';
import 'ui/theme.dart';
import 'ui/widgets.dart';

void main() {
  final api = ElyonApi.fromEnvironment();
  runApp(ElyonApp(api: api));
}

class ElyonApp extends StatefulWidget {
  const ElyonApp({super.key, required this.api});

  final ElyonApi? api;

  @override
  State<ElyonApp> createState() => _ElyonAppState();
}

class _ElyonAppState extends State<ElyonApp> {
  ElyonController? _c;

  @override
  void initState() {
    super.initState();
    final api = widget.api;
    if (api != null) _c = ElyonController(api)..start();
  }

  @override
  void dispose() {
    _c?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
        title: 'Elyon',
        debugShowCheckedModeBanner: false,
        theme: buildTheme(),
        home: _c == null
            ? const NotLaunchedByService()
            : Shell(c: _c!, initialTab: tabFromName(Platform.environment['ELYON_UI_TAB'])),
      );
}

/// Affiche quand la fenetre est ouverte directement, sans passer par elyon.exe.
class NotLaunchedByService extends StatelessWidget {
  const NotLaunchedByService({super.key});

  @override
  Widget build(BuildContext context) => Scaffold(
        body: Center(
          child: Panel(
            padding: const EdgeInsets.all(28),
            child: SizedBox(
              width: 440,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const LogoTile(size: 48),
                  const SizedBox(height: 16),
                  const Text('Ouvrez Elyon depuis la zone de notification',
                      textAlign: TextAlign.center,
                      style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
                  const SizedBox(height: 8),
                  Text(
                    'Cette fenêtre est lancée par elyon.exe : cliquez sur l\'icône Elyon '
                    'près de l\'horloge, ou lancez elyon.exe.',
                    textAlign: TextAlign.center,
                    style: mono(size: 12, color: Tone.secondary),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
}

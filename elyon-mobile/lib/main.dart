// Application Elyon pour Android. Flutter n'affiche que l'interface : le
// service natif Kotlin (reseau, cryptographie, presse-papiers, notifications)
// fait tout le travail et reste actif quand l'interface est fermee.

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'bridge/service_bridge.dart';
import 'ui/main_screen.dart';
import 'ui/theme.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  SystemChrome.setSystemUIOverlayStyle(const SystemUiOverlayStyle(
    statusBarColor: Tone.subtle,
    statusBarIconBrightness: Brightness.dark,
    systemNavigationBarColor: Tone.subtle,
    systemNavigationBarIconBrightness: Brightness.dark,
  ));
  runApp(ElyonApp(bridge: ElyonBridge()));
}

class ElyonApp extends StatelessWidget {
  const ElyonApp({super.key, required this.bridge});

  final ElyonBridge bridge;

  @override
  Widget build(BuildContext context) => MaterialApp(
        title: 'Elyon',
        debugShowCheckedModeBanner: false,
        theme: buildTheme(),
        home: MainScreen(bridge: bridge),
      );
}

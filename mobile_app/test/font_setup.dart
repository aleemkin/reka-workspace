import 'package:flutter/services.dart';

Future<void> loadFonts() async {
  final loader = FontLoader('Inter');
  // Dynamic test fonts do not read the app's weight mapping. Load regular
  // and let the renderer synthesize bold, keeping body copy at its real weight.
  loader.addFont(rootBundle.load('assets/fonts/Inter.ttf'));
  await loader.load();
  final code = FontLoader('Source Code Pro')
    ..addFont(rootBundle.load('assets/fonts/SourceCodePro-Regular.otf'));
  await code.load();
  final icons = FontLoader('MaterialIcons')
    ..addFont(rootBundle.load('fonts/MaterialIcons-Regular.otf'));
  await icons.load();
}

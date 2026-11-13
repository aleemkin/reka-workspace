// Run with: flutter test --no-pub tool/capture_release_ui_test.dart
// Writes phone-size design previews to ../.generated/release/previews/.
import 'dart:io';
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/data/study_repository.dart';
import 'package:mobile_app/main.dart';
import 'package:mobile_app/models/study_models.dart';
import 'package:mobile_app/screens/chat_screen.dart';
import 'package:mobile_app/screens/content_screens.dart';
import 'package:mobile_app/services/obsidian_links.dart';
import 'package:mobile_app/state/library_cubit.dart';
import 'package:mobile_app/theme/app_theme.dart';

import '../test/account_experience_test.dart' show connection, catalog;
import '../test/font_setup.dart';
import '../test/support/fakes.dart';

void main() {
  setUpAll(loadFonts);
  testWidgets('capture the release experience', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.resetPhysicalSize);
    addTearDown(tester.view.resetDevicePixelRatio);
    final key = GlobalKey();
    Future<void> capture(String name) async {
      await tester.pumpAndSettle();
      expect(tester.takeException(), null, reason: name);
      await tester.runAsync(() async {
        final boundary =
            key.currentContext!.findRenderObject()! as RenderRepaintBoundary;
        final image = await boundary.toImage(pixelRatio: 2);
        final bytes = await image.toByteData(format: ui.ImageByteFormat.png);
        final output = File('../.generated/release/previews/$name.png');
        await output.parent.create(recursive: true);
        await output.writeAsBytes(bytes!.buffer.asUint8List());
        image.dispose();
      });
    }

    for (final mode in [ThemeMode.dark, ThemeMode.light]) {
      await tester.pumpWidget(
        RepaintBoundary(
          key: key,
          child: RekaMobileApp(
            api: apiFor((r) {
              if (r.url.path.endsWith('/vaults')) {
                return jsonResponse({'vaults': []});
              }
              if (r.url.path.endsWith('/ai/connection')) {
                return jsonResponse({
                  'connected': false,
                  'status': 'disconnected',
                  'settings': {},
                });
              }
              return libraryResponse(r);
            }),
            sessionStore: MemoryStore()..session(),
            initialThemeMode: mode,
            persistAppearance: false,
            checkoutGateway: TestGateway(null),
          ),
        ),
      );
      await capture('onboarding-${mode.name}');
      await tester.tap(find.text('Account').last);
      await capture('account-new-${mode.name}');
      await tester.pumpWidget(const SizedBox());
      await tester.pump();
    }
    await tester.pumpWidget(
      RepaintBoundary(
        key: key,
        child: RekaMobileApp(
          api: apiFor((r) {
            if (r.url.path.endsWith('/ai/connection')) {
              return jsonResponse(connection);
            }
            if (r.url.path.endsWith('/ai/models')) return jsonResponse(catalog);
            return libraryResponse(r);
          }),
          sessionStore: MemoryStore()..session(),
          persistAppearance: false,
          checkoutGateway: TestGateway(null),
        ),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Account').last);
    await capture('account-connected-dark');
    await tester.scrollUntilVisible(find.text('Study material'), 200);
    await tester.tap(find.text('Study material'));
    await capture('model-picker-dark');
    await tester.pumpWidget(const SizedBox());
    await tester.pump();

    final expires = DateTime.now()
        .add(const Duration(days: 7))
        .millisecondsSinceEpoch;
    final api = apiFor((r) {
      if (r.url.path.endsWith('/chats/thread')) {
        return jsonResponse({
          'thread': {'id': 'thread', 'concept_id': 'c1', 'expires_at': expires},
          'messages': [],
        });
      }
      return libraryResponse(r);
    });
    final library = LibraryCubit(StudyRepository(api), MemoryStore(), user);
    await library.initialize();
    library.pause();
    await tester.pumpWidget(
      RepaintBoundary(
        key: key,
        child: ObsidianLinks(
          service: ObsidianLinkService(),
          child: MaterialApp(
            theme: AppTheme.dark,
            debugShowCheckedModeBanner: false,
            home: ChatScreen(repository: library, threadId: 'thread'),
          ),
        ),
      ),
    );
    await capture('chat-dark');
    await tester.pumpWidget(const SizedBox());
    await tester.pump();
    await tester.pumpWidget(
      RepaintBoundary(
        key: key,
        child: ObsidianLinks(
          service: ObsidianLinkService(),
          child: MaterialApp(
            theme: AppTheme.dark,
            debugShowCheckedModeBanner: false,
            home: ConceptScreen(
              concept: const StudyConcept(
                'A key that stays yours',
                'SSH public-key authentication proves your identity without sending your private key to the server.\n\nKeep the **private key** on your device. Place its matching public key in the server’s `authorized_keys` file.\n\n```sh\nssh -i ~/.ssh/id_ed25519 user@host\n```\n\nThe server checks a signature made by your private key. The key itself stays on your device.',
                'Cells',
                id: 'c1',
                sourceNoteId: 'n1',
                keyTerms: ['Private key', 'Public key', 'Signature'],
              ),
              vault: library.selectedVault,
              repository: library,
            ),
          ),
        ),
      ),
    );
    await capture('study-dark');
    await tester.pumpWidget(const SizedBox());
    await tester.pump();
    await library.close();
    api.close();
  });
}

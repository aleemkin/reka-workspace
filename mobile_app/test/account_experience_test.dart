import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/data/ai_repository.dart';
import 'package:mobile_app/main.dart';

import 'font_setup.dart';
import 'support/fakes.dart';

final connection = {
  'connected': true,
  'status': 'connected',
  'email': 'ada@example.org',
  'settings': {
    for (final task in ['study', 'question', 'judge', 'chat'])
      task: {'model': 'gpt-6.1-sol', 'reasoning': 'low'},
  },
};
final catalog = {
  'models': [
    {
      'slug': 'gpt-6.1-sol',
      'display_name': 'GPT 6.1 Sol',
      'supported': true,
      'capabilities': {
        'reasoning_levels': ['low', 'medium', 'high', 'xhigh', 'max'],
      },
    },
    {
      'slug': 'gpt-6-luna',
      'display_name': 'GPT 6 Luna',
      'supported': true,
      'capabilities': {
        'reasoning_levels': ['low', 'medium', 'high'],
      },
    },
  ],
};

void main() {
  setUpAll(loadFonts);
  for (final mode in [ThemeMode.light, ThemeMode.dark]) {
    testWidgets(
      'saved connection can recover without repeating OAuth on a narrow ${mode.name} screen',
      (tester) async {
        tester.view.physicalSize = const Size(320, 800);
        tester.view.devicePixelRatio = 1;
        tester.platformDispatcher.textScaleFactorTestValue = 1.3;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
        var checks = 0;
        var oauth = 0;
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .setMockMethodCallHandler(AiRepository.channel, (_) async {
              oauth++;
              throw PlatformException(code: 'unexpected_oauth');
            });
        addTearDown(
          () => TestDefaultBinaryMessengerBinding
              .instance
              .defaultBinaryMessenger
              .setMockMethodCallHandler(AiRepository.channel, null),
        );
        final api = apiFor((r) {
          if (r.url.path.endsWith('/ai/connection/check')) {
            checks++;
            return checks == 1
                ? jsonResponse({'error': 'provider_unavailable'}, status: 503)
                : jsonResponse({'verified': true});
          }
          if (r.url.path.endsWith('/ai/connection')) {
            return jsonResponse(connection);
          }
          if (r.url.path.endsWith('/ai/models')) return jsonResponse(catalog);
          return libraryResponse(r);
        });
        await tester.pumpWidget(
          RekaMobileApp(
            api: api,
            sessionStore: MemoryStore()..session(),
            initialThemeMode: mode,
            persistAppearance: false,
            checkoutGateway: TestGateway(null),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.text('Account').last);
        await tester.pumpAndSettle();
        await tester.scrollUntilVisible(find.text('Check connection'), 200);
        await tester.tap(find.text('Check connection'));
        await tester.pumpAndSettle();
        expect(find.text('Check connection'), findsOneWidget);
        expect(find.textContaining('temporarily unavailable'), findsOneWidget);
        await tester.ensureVisible(find.text('Check connection'));
        await tester.tap(find.text('Check connection'));
        await tester.pumpAndSettle();
        expect(checks, 2);
        expect(oauth, 0);
        expect(find.text('Your connection is ready'), findsOneWidget);
        expect(tester.takeException(), null);
        await tester.pumpWidget(const SizedBox());
        await tester.pump();
      },
    );
  }
  testWidgets(
    'task model and reasoning are saved together from the model sheet',
    (tester) async {
      Map<String, dynamic>? saved;
      final api = apiFor((r) {
        if (r.url.path.endsWith('/ai/connection')) {
          return jsonResponse(connection);
        }
        if (r.url.path.endsWith('/ai/models')) return jsonResponse(catalog);
        if (r.url.path.endsWith('/ai/settings/study')) {
          saved = jsonDecode(r.body);
          return jsonResponse(saved);
        }
        return libraryResponse(r);
      });
      await tester.pumpWidget(
        RekaMobileApp(
          api: api,
          sessionStore: MemoryStore()..session(),
          persistAppearance: false,
          checkoutGateway: TestGateway(null),
        ),
      );
      await tester.pumpAndSettle();
      await tester.tap(find.text('Account').last);
      await tester.pumpAndSettle();
      await tester.scrollUntilVisible(find.text('Study material'), 250);
      await tester.tap(find.text('Study material'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Deep'));
      await tester.tap(find.text('Save model'));
      await tester.pumpAndSettle();
      expect(saved, {'model': 'gpt-6.1-sol', 'reasoning': 'high'});
      expect(find.text('Study material updated'), findsOneWidget);
      expect(tester.takeException(), null);
      await tester.pumpWidget(const SizedBox());
      await tester.pump();
    },
  );
}

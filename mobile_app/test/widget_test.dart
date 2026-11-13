import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/main.dart';
import 'package:mobile_app/data/study_repository.dart';
import 'package:mobile_app/models/study_models.dart';
import 'package:mobile_app/state/library_cubit.dart';
import 'package:mobile_app/screens/content_screens.dart';
import 'package:mobile_app/screens/practice_screen.dart';
import 'package:mobile_app/theme/app_theme.dart';

import 'support/fakes.dart';
import 'font_setup.dart';

void main() {
  setUpAll(loadFonts);
  for (final mode in [ThemeMode.dark, ThemeMode.light]) {
    testWidgets('Google sign-in fits narrow Android display in ${mode.name}', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(320, 720);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      await tester.pumpWidget(
        RekaMobileApp(
          api: apiFor(libraryResponse),
          sessionStore: MemoryStore(),
          initialThemeMode: mode,
          persistAppearance: false,
          checkoutGateway: TestGateway(null),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Continue with Google'), findsOneWidget);
      expect(find.text('Make it stick.'), findsOneWidget);
      expect(tester.takeException(), null);
    });
    testWidgets('connected tabs render real data in ${mode.name}', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(393, 852);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);
      final store = MemoryStore()..session();
      await tester.pumpWidget(
        RekaMobileApp(
          api: apiFor(libraryResponse),
          sessionStore: store,
          initialThemeMode: mode,
          persistAppearance: false,
          checkoutGateway: TestGateway(null),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('My knowledge'.toUpperCase()), findsWidgets);
      expect(tester.takeException(), null);
      for (final label in ['Vaults', 'Analytics', 'Account', 'Today']) {
        await tester.tap(find.text(label).last);
        await tester.pumpAndSettle();
        expect(tester.takeException(), null, reason: '$label ${mode.name}');
      }
      await tester.pumpWidget(const SizedBox());
      await tester.pump();
    });
  }
  testWidgets('new account has Obsidian onboarding and no invented library', (
    tester,
  ) async {
    final api = apiFor(
      (r) => r.url.path.endsWith('/vaults')
          ? jsonResponse({'vaults': []})
          : libraryResponse(r),
    );
    await tester.pumpWidget(
      RekaMobileApp(
        api: api,
        sessionStore: MemoryStore()..session(),
        persistAppearance: false,
        checkoutGateway: TestGateway(null),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.textContaining('Obsidian'), findsWidgets);
    expect(find.text('Cells'), findsNothing);
    expect(tester.takeException(), null);
    await tester.pumpWidget(const SizedBox());
    await tester.pump();
  });
  testWidgets(
    'reader retries the real content boundary after an unavailable response',
    (tester) async {
      var calls = 0;
      final api = apiFor((r) {
        if (r.url.path.endsWith('/content')) {
          calls++;
          if (calls == 1) {
            return jsonResponse({'error': 'unavailable'}, status: 503);
          }
          return jsonResponse({
            'note_id': 'n1',
            'revision_id': 'r1',
            'content': '# Cells\n\nATP stores chemical energy.',
            'word_count': 6,
          });
        }
        return libraryResponse(r);
      });
      final library = LibraryCubit(StudyRepository(api), MemoryStore(), user);
      await library.initialize();
      library.pause();
      await tester.pumpWidget(
        MaterialApp(
          theme: AppTheme.light,
          home: NoteScreen(
            note: library.selectedVault.notes.single,
            vault: library.selectedVault,
            repository: library,
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text('Try again'), findsOneWidget);
      await tester.tap(find.text('Try again'));
      await tester.pumpAndSettle();
      expect(
        find.textContaining('ATP stores chemical energy.'),
        findsOneWidget,
      );
      expect(calls, 2);
      expect(tester.takeException(), null);
      await tester.pumpWidget(const SizedBox());
      await library.close();
      api.close();
    },
  );

  for (final mode in [ThemeMode.light, ThemeMode.dark]) {
    testWidgets(
      'server feedback and dispute form fit narrow enlarged text in ${mode.name}',
      (tester) async {
        tester.view.physicalSize = const Size(320, 800);
        tester.view.devicePixelRatio = 1;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        final api = apiFor(libraryResponse);
        final library = LibraryCubit(StudyRepository(api), MemoryStore(), user)
          ..pause();
        final answer = SubmittedAnswer(
          id: 'a1',
          vaultId: 'v1',
          question: PracticeQuestion.fromJson(questionJson),
          submittedAt: DateTime.now(),
          state: EvaluationState.completed,
          transcript: 'ATP stores energy',
          evaluation: {
            'id': 'e1',
            'rating': 3,
            'coverage': 1.0,
            'overall': 'correct',
            'detail': '[{"ID":"p1","Verdict":"hit","Evidence":"energy","Note":"Correct"}]',
            'rubric': [
              {'id': 'p1', 'text': 'ATP stores energy'},
            ],
            'review': {'interval_days': 4.5},
          },
        );
        await tester.pumpWidget(
          MaterialApp(
            theme: AppTheme.light,
            darkTheme: AppTheme.dark,
            themeMode: mode,
            builder: (context, child) => MediaQuery(
              data: MediaQuery.of(context)
                  .copyWith(textScaler: TextScaler.linear(1.3)),
              child: child!,
            ),
            home: FeedbackScreen(repository: library, answer: answer),
          ),
        );
        await tester.pumpAndSettle();
        expect(tester.takeException(), null);
        await tester.scrollUntilVisible(
          find.text('Flag grading or transcription'),
          250,
        );
        await tester.pumpAndSettle();
        await tester.ensureVisible(find.text('Flag grading or transcription'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Flag grading or transcription'));
        await tester.pumpAndSettle();
        expect(find.text('Additional details (optional)'), findsOneWidget);
        expect(tester.takeException(), null);
        await tester.pumpWidget(const SizedBox());
        await library.close();
        api.close();
      },
    );
  }
}

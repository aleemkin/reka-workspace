import 'dart:async';
import 'dart:io';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/data/api_client.dart';
import 'package:mobile_app/data/study_repository.dart';
import 'package:mobile_app/models/study_models.dart';
import 'package:mobile_app/state/library_cubit.dart';
import 'package:mobile_app/state/practice_cubit.dart';

import 'support/fakes.dart';

void main() {
  test('library maps server metadata and follows every concept page', () async {
    final api = apiFor((r) {
      if (r.url.path.endsWith('/concepts')) {
        if (r.url.queryParameters['cursor'] == 'c1') {
          return jsonResponse({
            'concepts': [
              {...conceptJson, 'id': 'c2'},
            ],
            'next_cursor': '',
          });
        }
        return jsonResponse({
          'concepts': [conceptJson],
          'next_cursor': 'c1',
        });
      }
      return libraryResponse(r);
    });
    final library = LibraryCubit(StudyRepository(api), MemoryStore(), user);
    await library.initialize();
    expect(library.state.phase, LibraryPhase.ready);
    expect(library.selectedVault.notes.single.concepts, 2);
    expect(library.conceptsFor('v1').first.sourcePath, 'Bio/Cells.md');
    expect(library.conceptsFor('v1').first.keyTerms, ['ATP']);
    expect(library.queueFor('v1').available, 4);
    expect(library.settingsFor('v1').retention, 91);
    expect(library.insightsFor('v1').forecast, [3, 0, 0, 0, 0, 0, 0]);
    await library.close();
    api.close();
  });
  test(
    'repeating pagination cursor fails explicitly rather than hanging',
    () async {
      final api = apiFor(
        (_) => jsonResponse({
          'concepts': [conceptJson],
          'next_cursor': 'same',
        }),
      );
      await expectLater(
        StudyRepository(api).concepts('v1'),
        throwsA(isA<ApiFailure>()),
      );
      api.close();
    },
  );
  for (final recover in [false, true]) {
    test(
      'accepted audio continues before feedback; recovery=$recover',
      () async {
        final temp = await Directory.systemTemp.createTemp('reka-practice-');
        addTearDown(() => temp.delete(recursive: true));
        var uploads = 0, next = 0;
        final evaluation = Completer<void>();
        final api = apiFor((r) async {
          expect(r.headers['authorization'], 'Bearer rk_live_test');
          if (r.url.path.endsWith('/practice/start')) return jsonResponse({});
          if (r.url.path.endsWith('/practice/next')) {
            expect(r.url.queryParameters['note_ids'], 'n1');
            next++;
            return jsonResponse({
              ...questionJson,
              'attempt_id': next == 1 ? 'a1' : 'a2',
            });
          }
          if (r.url.path.endsWith('/audio')) {
            uploads++;
            expect(r.headers['content-type'], 'audio/wav');
            expect(r.bodyBytes.length, 100);
            if (recover) throw const ApiFailure('response lost');
            return jsonResponse({'transcript': 'ATP energy'}, status: 202);
          }
          if (r.url.path.endsWith('/status')) {
            if (r.url.queryParameters['wait'] == '0') {
              return jsonResponse({
                'pipeline_state': 'transcribed',
                'status': 'processing',
                'transcript': 'ATP energy',
              });
            }
            await evaluation.future;
            return jsonResponse({
              'status': 'completed',
              'transcript': 'ATP energy',
            });
          }
          if (r.url.path.endsWith('/evaluation')) {
            return jsonResponse({'id': 'e1', 'rating': 3, 'coverage': 1.0});
          }
          return libraryResponse(r);
        });
        final store = MemoryStore();
        final library = LibraryCubit(StudyRepository(api), store, user);
        final practice = PracticeCubit(
          library,
          'v1',
          noteId: 'n1',
          recorder: TestRecorder('${temp.path}/answer.wav'),
        );
        await practice.start();
        await practice.record();
        await practice.stop();
        expect(practice.state.phase, PracticePhase.recorded);
        await practice.send();
        expect(practice.state.phase, PracticePhase.ready);
        expect(practice.state.question!.attemptId, 'a2');
        expect(uploads, 1);
        expect(library.answers.single.state, EvaluationState.processing);
        expect(await File('${temp.path}/answer.wav').exists(), false);
        expect(store.values['answers_u1'], contains('a1'));
        final completed = library.stream.firstWhere(
          (_) => library.answers.single.state == EvaluationState.completed,
        );
        evaluation.complete();
        await completed.timeout(const Duration(seconds: 2));
        expect(library.answers.single.rating, 3);
        await practice.close();
        await library.close();
        api.close();
      },
    );
  }
  test('a next-question failure cannot reupload an accepted answer', () async {
    final temp = await Directory.systemTemp.createTemp('reka-retry-');
    addTearDown(() => temp.delete(recursive: true));
    var next = 0, uploads = 0;
    final api = apiFor((r) {
      if (r.url.path.endsWith('/practice/start')) return jsonResponse({});
      if (r.url.path.endsWith('/practice/next')) {
        next++;
        if (next == 2) throw const ApiFailure('Offline');
        return jsonResponse({
          ...questionJson,
          'attempt_id': next == 1 ? 'a1' : 'a2',
        });
      }
      if (r.url.path.endsWith('/audio')) {
        uploads++;
        return jsonResponse({}, status: 202);
      }
      return libraryResponse(r);
    });
    final library = LibraryCubit(StudyRepository(api), MemoryStore(), user)
      ..pause();
    final practice = PracticeCubit(
      library,
      'v1',
      recorder: TestRecorder('${temp.path}/answer.wav'),
    );
    await practice.start();
    await practice.record();
    await practice.stop();
    await practice.send();
    expect(practice.state.phase, PracticePhase.failed);
    expect(practice.state.path, null);
    await practice.start();
    expect(practice.state.question!.attemptId, 'a2');
    await practice.send();
    expect(uploads, 1);
    await practice.close();
    await library.close();
    api.close();
  });
  test('accepted submission is recovered after process death without uploading twice', () async {
    final store = MemoryStore();
    final pending = SubmittedAnswer(
      id: 'a1',
      vaultId: 'v1',
      question: PracticeQuestion.fromJson(questionJson),
      submittedAt: DateTime.now(),
    );
    store.values['submissions_u1'] = jsonEncode([pending.toJson()]);
    var uploads = 0;
    final api = apiFor((r) {
      if (r.url.path.endsWith('/audio')) uploads++;
      if (r.url.path.endsWith('/status')) {
        return jsonResponse({
          'status': 'completed',
          'pipeline_state': 'evaluated',
          'transcript': 'ATP stores energy',
        });
      }
      if (r.url.path.endsWith('/evaluation')) {
        return jsonResponse({'id': 'e1', 'rating': 3, 'coverage': 1.0});
      }
      return libraryResponse(r);
    });
    final library = LibraryCubit(StudyRepository(api), store, user);
    final recovered = library.stream.firstWhere(
      (_) =>
          library.answers.isNotEmpty &&
          library.answers.first.state == EvaluationState.completed,
    );
    await library.initialize();
    await recovered.timeout(const Duration(seconds: 2));
    expect(uploads, 0);
    expect(library.answers.single.transcript, 'ATP stores energy');
    await library.close();
    expect(jsonDecode(store.values['submissions_u1']!), isEmpty);
    api.close();
  });

  test('foreground recovery never labels an active upload as failed', () async {
    final store = MemoryStore();
    final answer = SubmittedAnswer(
      id: 'a1',
      vaultId: 'v1',
      question: PracticeQuestion.fromJson(questionJson),
      submittedAt: DateTime.now().subtract(const Duration(minutes: 6)),
    );
    var statusCalls = 0;
    final api = apiFor((r) {
      if (r.url.path.endsWith('/status')) {
        statusCalls++;
        return jsonResponse({
          'status': 'processing',
          'pipeline_state': 'awaiting_input',
        });
      }
      return libraryResponse(r);
    });
    final library = LibraryCubit(StudyRepository(api), store, user);
    await library.prepareSubmission(answer);
    await library.initialize();
    await Future<void>.delayed(Duration.zero);
    expect(statusCalls, 0);
    expect(library.answers, isEmpty);
    library.releaseSubmission(answer.id);
    await library.close();
    api.close();
  });

  test(
    'integer currency formatting preserves tiny charges and large balances',
    () {
      expect(inr(100000000), '₹1.00');
      expect(inr(123456, precision: 6), '₹0.001234');
      expect(inr(-1000000), '-₹0.01');
      expect(inr(999999999999999), '₹9999999.99');
    },
  );
}

import 'dart:io';

import '../models/study_models.dart';
import 'api_client.dart';

class StudyRepository {
  StudyRepository(this.api);
  final ApiClient api;
  Future<List<Vault>> vaults() async =>
      array(object(await api.request('GET', 'vaults'))['vaults'])
          .map((j) => Vault.fromJson(object(j)))
          .toList();
  Future<Json> vault(String id) async =>
      object(await api.request('GET', 'vaults/$id'));
  Future<List<StudyNote>> notes(String id) async {
    final all = <StudyNote>[];
    String cursor = '';
    final seen = <String>{};
    do {
      final data = object(
        await api.request(
          'GET',
          'vaults/$id/notes',
          query: {
            'limit': '200',
            'lifecycle': 'all',
            if (cursor.isNotEmpty) 'cursor': cursor,
          },
        ),
      );
      all.addAll(
        array(data['notes']).map((n) => StudyNote.fromJson(object(n))),
      );
      cursor = data['cursor'] ?? '';
      if (cursor.isNotEmpty && !seen.add(cursor)) {
        throw const ApiFailure(
          'The server returned an invalid page. Please refresh.',
        );
      }
    } while (cursor.isNotEmpty);
    return all;
  }

  Future<List<StudyConcept>> concepts(String id) async {
    final all = <StudyConcept>[];
    String cursor = '';
    final seen = <String>{};
    do {
      final data = object(
        await api.request(
          'GET',
          'vaults/$id/concepts',
          query: {'limit': '200', if (cursor.isNotEmpty) 'cursor': cursor},
        ),
      );
      all.addAll(
        array(data['concepts']).map((n) => StudyConcept.fromJson(object(n))),
      );
      cursor = data['next_cursor'] ?? '';
      if (cursor.isNotEmpty && !seen.add(cursor)) {
        throw const ApiFailure(
          'The server returned an invalid page. Please refresh.',
        );
      }
    } while (cursor.isNotEmpty);
    return all;
  }

  Future<NoteContent> content(String id) async => NoteContent.fromJson(
    object(await api.request('GET', 'notes/$id/content')),
  );
  Future<StudyNote> patchNote(String id, Json patch) async =>
      StudyNote.fromJson(
        object(await api.request('PATCH', 'notes/$id', body: patch)),
      );
  Future<LearningSettings> saveSettings(
    String id,
    LearningSettings settings,
  ) async => LearningSettings.fromJson(
    object(
      object(
        await api.request(
          'PATCH',
          'vaults/$id/settings',
          body: settings.toJson(),
        ),
      )['settings'],
    ),
  );
  Future<QueueSnapshot> summary(String id) async => QueueSnapshot.fromJson(
    object(await api.request('GET', 'vaults/$id/practice/summary')),
  );
  Future<VaultInsights> insights(String id) async => VaultInsights.fromJson(
    object(await api.request('GET', 'vaults/$id/analytics')),
  );
  Future<List<StudyReview>> history(
    String id, {
    int? since,
    int limit = 100,
  }) async => array(
    object(
      await api.request(
        'GET',
        'vaults/$id/practice/history',
        query: {'limit': '$limit', if (since != null) 'since': '$since'},
      ),
    )['reviews'],
  ).map((j) => StudyReview.fromJson(object(j))).toList();
  Future<void> start(String id, {String? noteId, String? conceptId}) async {
    await api.request(
      'POST',
      'vaults/$id/practice/start',
      body: {
        if (noteId != null) 'note_ids': [noteId],
        'concept_id': ?conceptId,
      },
    );
  }

  Future<PracticeQuestion?> next(
    String id, {
    String? noteId,
    String? conceptId,
  }) async {
    final data = object(
      await api.request(
        'GET',
        'vaults/$id/practice/next',
        query: {'note_ids': ?noteId, 'concept_id': ?conceptId},
      ),
    );
    return data['done'] == true ? null : PracticeQuestion.fromJson(data);
  }

  Future<void> finish(String id) async {
    await api.request('POST', 'vaults/$id/practice/finish', body: {});
  }

  Future<Json> upload(String attemptId, String path) async {
    final file = File(path);
    if (!await file.exists()) {
      throw const ApiFailure(
        'This recording is no longer on your device. Please record again.',
      );
    }
    final length = await file.length();
    if (length < 45) {
      throw const ApiFailure('No audio was recorded. Please try again.');
    }
    if (length > 32 * 1024 * 1024) {
      throw const ApiFailure(
        'The recording is too large. Please record a shorter answer.',
      );
    }
    return object(
      await api.request(
        'POST',
        'attempts/$attemptId/audio',
        bytes: await file.readAsBytes(),
        timeout: const Duration(minutes: 2),
      ),
    );
  }

  Future<Json> status(String id, {bool wait = true}) async => object(
    await api.request(
      'GET',
      'attempts/$id/status',
      query: wait ? null : {'wait': '0'},
      timeout: const Duration(seconds: 25),
    ),
  );
  Future<Json> evaluation(String id) async =>
      object(await api.request('GET', 'attempts/$id/evaluation'));
  Future<void> flag(String id, String reason, String note) async {
    await api.request(
      'POST',
      'evaluations/$id/flag',
      body: {'reason': reason, if (note.trim().isNotEmpty) 'note': note.trim()},
    );
  }
}

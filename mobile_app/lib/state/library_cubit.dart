import 'dart:async';
import 'dart:convert';

import 'package:flutter_bloc/flutter_bloc.dart';

import '../data/api_client.dart';
import '../data/session_store.dart';
import '../data/study_repository.dart';
import '../models/study_models.dart';

enum LibraryPhase { loading, ready, empty, failed }

class LibraryState {
  const LibraryState(
    this.phase, {
    this.error,
    this.refreshing = false,
    this.revision = 0,
  });
  final LibraryPhase phase;
  final String? error;
  final bool refreshing;
  final int revision;
}

class LibraryCubit extends Cubit<LibraryState> {
  LibraryCubit(this.remote, this.store, this.user)
    : super(const LibraryState(LibraryPhase.loading));
  final StudyRepository remote;
  final SessionStore store;
  final UserProfile user;
  int dailyReviewGoal = 20;
  List<Vault> _vaults = [];
  String? _selected;
  final _notes = <String, List<StudyConcept>>{};
  final _settings = <String, LearningSettings>{};
  final _queues = <String, QueueSnapshot>{};
  final _insights = <String, VaultInsights>{};
  final _history = <String, List<StudyReview>>{};
  final _answers = <SubmittedAnswer>[];
  final _polling = <String>{};
  final _submissions = <String, SubmittedAnswer>{};
  final _activeSubmissions = <String>{};
  Timer? _recoveryTimer;
  bool _active = true;
  bool _recovering = false;
  int _generation = 0;
  Future<void> _persisting = Future.value();
  Timer? _refreshTimer;
  List<Vault> get vaults => List.unmodifiable(_vaults);
  Vault get selectedVault => _vaults.firstWhere((v) => v.id == _selected);
  List<SubmittedAnswer> get answers => List.unmodifiable(_answers);
  List<StudyConcept> conceptsFor(String id) =>
      List.unmodifiable(_notes[id] ?? []);
  LearningSettings settingsFor(String id) =>
      _settings[id] ?? LearningSettings();
  QueueSnapshot queueFor(String id) => _queues[id] ?? const QueueSnapshot();
  VaultInsights insightsFor(String id) =>
      _insights[id] ?? const VaultInsights();
  List<StudyReview> reviewLogFor(String id) =>
      List.unmodifiable(_history[id] ?? []);
  void _changed() {
    if (!isClosed) {
      emit(
        LibraryState(
          state.phase,
          error: state.error,
          refreshing: state.refreshing,
          revision: state.revision + 1,
        ),
      );
    }
  }

  Future<void> initialize() async {
    try {
      dailyReviewGoal =
          int.tryParse(await store.read('daily_goal_${user.id}') ?? '20') ?? 20;
      final saved = await store.read('answers_${user.id}');
      if (saved != null) {
        try {
          _answers.addAll(
            array(jsonDecode(saved))
                .map((a) => SubmittedAnswer.fromJson(object(a))),
          );
        } catch (_) {
          await store.delete('answers_${user.id}');
        }
      }
      final selected = await store.read('selected_${user.id}');
      await refresh(selected: selected);
      resume();
    } catch (e) {
      if (!isClosed) {
        emit(LibraryState(LibraryPhase.failed, error: e.toString()));
      }
    }
  }

  Future<void> refresh({String? selected}) async {
    final generation = ++_generation;
    final wasReady = state.phase == LibraryPhase.ready;
    if (!isClosed) {
      emit(
        LibraryState(
          wasReady ? LibraryPhase.ready : LibraryPhase.loading,
          refreshing: wasReady,
          revision: state.revision + 1,
        ),
      );
    }
    try {
      final vaults = await remote.vaults();
      if (isClosed || generation != _generation) return;
      if (vaults.isEmpty) {
        _vaults = [];
        _selected = null;
        emit(const LibraryState(LibraryPhase.empty));
        return;
      }
      final id = vaults.any((v) => v.id == (selected ?? _selected))
          ? (selected ?? _selected)!
          : vaults.first.id;
      final data = await Future.wait<dynamic>([
        remote.vault(id),
        remote.notes(id),
        remote.concepts(id),
        remote.summary(id),
        remote.insights(id),
        remote.history(id),
      ]);
      if (isClosed || generation != _generation) return;
      final v = vaults.firstWhere((v) => v.id == id);
      final concepts = data[2] as List<StudyConcept>;
      v.notes.addAll(
        (data[1] as List<StudyNote>).map(
          (n) => n.copyWith(
            concepts: concepts.where((c) => c.sourceNoteId == n.id).length,
          ),
        ),
      );
      v.due = (data[3] as QueueSnapshot).due;
      v.libraryLoaded = true;
      _vaults = vaults;
      _selected = id;
      _notes[id] = concepts;
      _settings[id] = LearningSettings.fromJson(
        object(object(data[0])['settings']),
      );
      _queues[id] = data[3];
      _insights[id] = data[4];
      _history[id] = data[5];
      await store.write('selected_${user.id}', id);
      if (!isClosed && generation == _generation) {
        emit(LibraryState(LibraryPhase.ready, revision: state.revision + 1));
      }
    } catch (e) {
      if (!isClosed && generation == _generation) {
        emit(
          LibraryState(
            wasReady ? LibraryPhase.ready : LibraryPhase.failed,
            error: e.toString(),
            revision: state.revision + 1,
          ),
        );
      }
    }
  }

  Future<void> setDailyGoal(int value) async {
    if (value < 1 || value > 500) {
      throw const ApiFailure('Choose a goal from 1 to 500 reviews.');
    }
    await store.write('daily_goal_${user.id}', '$value');
    dailyReviewGoal = value;
    _changed();
  }

  Future<void> selectVault(String id) => refresh(selected: id);
  Future<NoteContent> fetchNoteContent(String vaultId, String id) async {
    final content = await remote.content(id);
    if (!isClosed) {
      final v = _vaults.firstWhere((v) => v.id == vaultId);
      final index = v.notes.indexWhere((n) => n.id == id);
      if (index >= 0) {
        v.notes[index] = v.notes[index].copyWith(content: content);
        _changed();
      }
    }
    return content;
  }

  Future<void> updateNoteMetadata(
    String vaultId,
    String id, {
    bool? enrolled,
    String? importance,
    bool? markedForReview,
    String? lifecycle,
  }) async {
    final note = await remote.patchNote(id, {
      'enrolled': ?enrolled,
      'importance': ?importance,
      'marked_for_review': ?markedForReview,
      'lifecycle': ?lifecycle,
    });
    if (isClosed) return;
    final v = _vaults.firstWhere((v) => v.id == vaultId);
    final index = v.notes.indexWhere((n) => n.id == id);
    if (index >= 0) {
      v.notes[index] = note.copyWith(concepts: v.notes[index].concepts);
    }
    _queues[vaultId] = await remote.summary(vaultId);
    _changed();
  }

  Future<void> saveSettings(String id, LearningSettings settings) async {
    final value = await remote.saveSettings(id, settings);
    if (!isClosed) {
      _settings[id] = value;
      _changed();
    }
  }

  Future<void> flagAnswer(
    SubmittedAnswer answer,
    String reason,
    String note,
  ) async {
    await remote.flag(answer.evaluationId, reason, note);
    if (!isClosed) {
      answer.flagged = true;
      _changed();
      await persist();
    }
  }

  // Persist the submission identity before sending bytes, so a process death
  // between server acceptance and its response can be reconciled after sign-in.
  Future<void> prepareSubmission(SubmittedAnswer answer) async {
    _activeSubmissions.add(answer.id);
    _submissions[answer.id] = answer;
    await _saveSubmissions();
  }

  void releaseSubmission(String id) {
    _activeSubmissions.remove(id);
  }

  Future<void> acceptSubmission(SubmittedAnswer answer) async {
    _activeSubmissions.remove(answer.id);
    if (await addAnswer(answer)) {
      _submissions.remove(answer.id);
      try {
        await _saveSubmissions();
      } catch (_) {
        /* Reconciliation is idempotent. */
      }
    }
  }

  Future<void> _saveSubmissions() {
    final data = jsonEncode(
      _submissions.values.map((a) => a.toJson()).toList(),
    );
    _persisting = _persisting.catchError((_) {}).then((_) async {
      if (!isClosed) await store.write('submissions_${user.id}', data);
    });
    return _persisting;
  }

  Future<void> _recoverSubmissions() async {
    if (_recovering || isClosed) return;
    _recovering = true;
    try {
      final raw = await store.read('submissions_${user.id}');
      if (raw == null || isClosed) return;
      for (final item in array(jsonDecode(raw))) {
        final answer = SubmittedAnswer.fromJson(object(item));
        _submissions[answer.id] = answer;
      }
      for (final answer in _submissions.values.toList()) {
        if (isClosed) return;
        if (_activeSubmissions.contains(answer.id)) continue;
        try {
          final status = await remote.status(answer.id, wait: false);
          if (isClosed) return;
          if (status['pipeline_state'] == 'awaiting_input' &&
              DateTime.now().difference(answer.submittedAt) <
                  const Duration(minutes: 5)) {
            continue; // An interrupted HTTP request may still be committing.
          }
          if (status['pipeline_state'] == 'awaiting_input' ||
              status['status'] == 'failed') {
            answer.state = EvaluationState.failed;
            answer.error = 'This recording was not accepted. Start a new practice session to record it again.';
          } else {
            answer.transcript = status['transcript'] ?? '';
          }
          await acceptSubmission(answer);
        } on ApiFailure catch (e) {
          if (e.status == 404) {
            _submissions.remove(answer.id);
            await _saveSubmissions();
          }
          // Transient failures retain the intent for the next foreground refresh.
        }
      }
    } catch (_) {
      /* A damaged recovery record cannot block the library. */
    } finally {
      _recovering = false;
      _recoveryTimer?.cancel();
      if (_active && !isClosed && _submissions.isNotEmpty) {
        _recoveryTimer = Timer(
          const Duration(seconds: 5),
          () => unawaited(_recoverSubmissions()),
        );
      }
    }
  }

  Future<bool> addAnswer(SubmittedAnswer answer) async {
    if (isClosed) return false;
    var saved = true;
    if (_answers.every((a) => a.id != answer.id)) _answers.insert(0, answer);
    _changed();
    try {
      await persist();
    } catch (_) {
      saved = false;
      answer.error = "Feedback could not be saved on this device. It remains available in review history.";
    }
    _schedulePolling();
    return saved;
  }

  Future<void> persist() {
    final data = jsonEncode(_answers.take(50).map((a) => a.toJson()).toList());
    _persisting = _persisting.catchError((_) {}).then((_) async {
      if (!isClosed) await store.write('answers_${user.id}', data);
    });
    return _persisting;
  }

  void pause() {
    _active = false;
    _recoveryTimer?.cancel();
  }

  void resume() {
    if (isClosed) return;
    _active = true;
    unawaited(_recoverSubmissions());
    _schedulePolling();
  }

  void _schedulePolling() {
    if (!_active || isClosed) return;
    for (final a in _answers.where(
      (a) => a.state == EvaluationState.processing,
    )) {
      if (_polling.length >= 3) break;
      if (_polling.add(a.id)) unawaited(_poll(a));
    }
  }

  Future<void> _poll(SubmittedAnswer answer) async {
    try {
      while (_active &&
          !isClosed &&
          answer.state == EvaluationState.processing) {
        try {
          final status = await remote.status(answer.id);
          if (isClosed) return;
          answer.blockedReason = status['blocked_reason'] ?? '';
          answer.error = '';
          if (status['transcript'] is String &&
              status['transcript'].isNotEmpty) {
            answer.transcript = status['transcript'];
          }
          if (status['status'] == 'completed') {
            answer.evaluation = await remote.evaluation(answer.id);
            if (isClosed) return;
            answer.state = EvaluationState.completed;
            await persist();
            _refreshTimer?.cancel();
            _refreshTimer = Timer(const Duration(milliseconds: 500), () {
              if (_active && !isClosed) unawaited(refresh());
            });
          } else if (status['status'] == 'failed') {
            answer.state = EvaluationState.failed;
            answer.error =
                'This answer could not be evaluated. You can retry practice.';
            await persist();
          }
          _changed();
          if (answer.state == EvaluationState.processing) {
            await Future<void>.delayed(const Duration(seconds: 1));
          }
        } catch (e) {
          if (isClosed) return;
          answer.error = e.toString();
          _changed();
          if (e is ApiFailure && (e.status == 401 || e.status == 404)) {
            if (e.status == 401) _active = false;
            if (e.status == 404) {
              answer.state = EvaluationState.failed;
              await persist();
            }
            break;
          }
          await Future<void>.delayed(
            Duration(seconds: e is ApiFailure ? e.retryAfter.clamp(2, 30) : 5),
          );
        }
      }
    } finally {
      _polling.remove(answer.id);
      if (_active && !isClosed) _schedulePolling();
    }
  }

  Future<SubmittedAnswer> evaluationForReview(
    StudyReview review,
    String vaultId,
  ) async {
    final id = review.attemptId;
    if (id == null) {
      throw const ApiFailure('This review does not have a recorded answer.');
    }
    final existing = _answers.where((a) => a.id == id);
    if (existing.isNotEmpty && existing.first.evaluation != null) {
      return existing.first;
    }
    final data = await Future.wait([
      remote.status(id, wait: false),
      remote.evaluation(id),
    ]);
    final answer = SubmittedAnswer(
      id: id,
      vaultId: vaultId,
      question: PracticeQuestion(
        attemptId: id,
        prompt: review.question,
        source: review.source,
      ),
      submittedAt: review.reviewedAt,
      transcript: data[0]['transcript'] ?? '',
      evaluation: data[1],
      state: EvaluationState.completed,
    );
    await addAnswer(answer);
    return answer;
  }

  @override
  Future<void> close() {
    _active = false;
    _generation++;
    _refreshTimer?.cancel();
    _recoveryTimer?.cancel();
    final closing = super.close();
    return Future.wait([closing, _persisting.catchError((_) {})]).then((_) {});
  }
}

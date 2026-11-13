import 'dart:async';

import 'package:flutter_bloc/flutter_bloc.dart';

import '../data/api_client.dart';
import '../models/study_models.dart';
import '../services/audio_recorder.dart';
import 'library_cubit.dart';

enum PracticePhase {
  loading,
  ready,
  recording,
  stopping,
  recorded,
  uploading,
  finished,
  failed,
}

class PracticeState {
  const PracticeState(
    this.phase, {
    this.question,
    this.path,
    this.error,
    this.seconds = 0,
    this.submitted = 0,
    this.levels = const [],
  });
  final PracticePhase phase;
  final PracticeQuestion? question;
  final String? path, error;
  final int seconds, submitted;
  final List<double> levels;
  PracticeState copy({
    PracticePhase? phase,
    PracticeQuestion? question,
    String? path,
    String? error,
    int? seconds,
    int? submitted,
    List<double>? levels,
    bool clearPath = false,
  }) => PracticeState(
    phase ?? this.phase,
    question: question ?? this.question,
    path: clearPath ? null : path ?? this.path,
    error: error,
    seconds: seconds ?? this.seconds,
    submitted: submitted ?? this.submitted,
    levels: levels ?? this.levels,
  );
}

class PracticeCubit extends Cubit<PracticeState> {
  PracticeCubit(
    this.library,
    this.vaultId, {
    this.noteId,
    this.conceptId,
    RecorderService? recorder,
  }) : recorder = recorder ?? DeviceRecorder(),
       super(const PracticeState(PracticePhase.loading));
  final LibraryCubit library;
  final String vaultId;
  final String? noteId, conceptId;
  final RecorderService recorder;
  final ids = <String>[];
  Timer? _timer;
  StreamSubscription<double>? _levels;
  bool _busy = false;
  bool _started = false;
  Future<void> start() async {
    if (_busy || isClosed) return;
    _busy = true;
    emit(state.copy(phase: PracticePhase.loading));
    try {
      if (!_started) {
        await library.remote.start(
          vaultId,
          noteId: noteId,
          conceptId: conceptId,
        );
        _started = true;
      }
      final q = await library.remote.next(
        vaultId,
        noteId: noteId,
        conceptId: conceptId,
      );
      if (!isClosed) {
        emit(
          PracticeState(
            q == null ? PracticePhase.finished : PracticePhase.ready,
            question: q,
            submitted: ids.length,
          ),
        );
      }
    } catch (e) {
      if (!isClosed) {
        emit(state.copy(phase: PracticePhase.failed, error: e.toString()));
      }
    } finally {
      _busy = false;
    }
  }

  Future<void> record() async {
    if (_busy || isClosed || state.question == null) return;
    _busy = true;
    try {
      await deleteRecording(state.path);
      await recorder.start();
      if (isClosed) {
        await recorder.cancel();
        return;
      }
      emit(
        state.copy(
          phase: PracticePhase.recording,
          seconds: 0,
          clearPath: true,
          levels: List.filled(27, .04),
        ),
      );
      _timer = Timer.periodic(const Duration(seconds: 1), (_) {
        if (isClosed) return;
        emit(state.copy(seconds: state.seconds + 1));
        if (state.seconds >= 295) unawaited(stop());
      });
      _levels = recorder.levels.listen(
        (value) {
          if (!isClosed && state.phase == PracticePhase.recording) {
            emit(state.copy(levels: [...state.levels.skip(1), value]));
          }
        },
        onError: (_) {
          /* Recording remains usable if the device has no amplitude meter. */
        },
      );
    } catch (e) {
      if (!isClosed) {
        emit(
          state.copy(
            phase: PracticePhase.ready,
            error: e.toString(),
            clearPath: true,
          ),
        );
      }
    } finally {
      _busy = false;
    }
  }

  Future<void> stop() async {
    if (_busy || state.phase != PracticePhase.recording || isClosed) return;
    _busy = true;
    _timer?.cancel();
    await _levels?.cancel();
    emit(state.copy(phase: PracticePhase.stopping));
    try {
      final path = await recorder.stop();
      if (!isClosed) {
        emit(
          state.copy(
            phase: path == null ? PracticePhase.ready : PracticePhase.recorded,
            path: path,
            error: path == null
                ? 'No recording was saved. Please try again.'
                : null,
          ),
        );
      }
    } catch (e) {
      if (!isClosed) {
        emit(
          state.copy(
            phase: PracticePhase.ready,
            error: e.toString(),
            clearPath: true,
          ),
        );
      }
    } finally {
      _busy = false;
    }
  }

  Future<void> send() async {
    if (_busy || isClosed || state.path == null || state.question == null) {
      return;
    }
    _busy = true;
    emit(state.copy(phase: PracticePhase.uploading));
    final q = state.question!;
    final path = state.path!;
    final answer = SubmittedAnswer(
      id: q.attemptId,
      vaultId: vaultId,
      question: q,
      submittedAt: DateTime.now(),
    );
    try {
      await library.prepareSubmission(answer);
      Json result;
      try {
        result = await library.remote.upload(q.attemptId, path);
      } on ApiFailure catch (e) {
        if (e.status != 0 && e.status != 409) rethrow;
        final recovered = await library.remote.status(q.attemptId, wait: false);
        if (recovered['pipeline_state'] == 'awaiting_input' ||
            recovered['pipeline_state'] == null &&
                recovered['status'] != 'completed') {
          rethrow;
        }
        result = recovered;
      }
      answer.transcript = result['transcript'] ?? '';
      await library.acceptSubmission(answer);
      ids.add(answer.id);
      await deleteRecording(path);
      if (isClosed) return;
      emit(PracticeState(PracticePhase.loading, submitted: ids.length));
      // Acceptance is durable. A failure fetching the next question never reuploads audio.
      final next = await library.remote.next(
        vaultId,
        noteId: noteId,
        conceptId: conceptId,
      );
      if (!isClosed) {
        emit(
          PracticeState(
            next == null ? PracticePhase.finished : PracticePhase.ready,
            question: next,
            submitted: ids.length,
          ),
        );
      }
    } catch (e) {
      if (!isClosed) {
        emit(
          state.copy(
            phase: ids.contains(q.attemptId)
                ? PracticePhase.failed
                : PracticePhase.recorded,
            error: e.toString(),
            clearPath: ids.contains(q.attemptId),
          ),
        );
      }
    } finally {
      library.releaseSubmission(q.attemptId);
      _busy = false;
    }
  }

  Future<bool> finish() async {
    if (_busy || isClosed) return false;
    _busy = true;
    try {
      _timer?.cancel();
      await _levels?.cancel();
      if (state.phase == PracticePhase.recording ||
          state.phase == PracticePhase.stopping) {
        await recorder.cancel();
      }
      await deleteRecording(state.path);
      await library.remote.finish(vaultId);
      if (!isClosed) {
        emit(PracticeState(PracticePhase.finished, submitted: ids.length));
      }
      unawaited(library.refresh());
      return true;
    } catch (e) {
      if (!isClosed) emit(state.copy(error: e.toString()));
      return false;
    } finally {
      _busy = false;
    }
  }

  @override
  Future<void> close() async {
    _timer?.cancel();
    await _levels?.cancel();
    if (state.phase == PracticePhase.recording) await recorder.cancel();
    await deleteRecording(state.path);
    await recorder.dispose();
    return super.close();
  }
}

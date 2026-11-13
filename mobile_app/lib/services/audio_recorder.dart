import 'dart:io';

import 'package:path_provider/path_provider.dart';
import 'package:record/record.dart';

import '../data/api_client.dart';
import '../data/auth_repository.dart';

abstract interface class RecorderService {
  Future<void> start();
  Future<String?> stop();
  Future<void> cancel();
  Stream<double> get levels;
  Future<void> dispose();
}

class DeviceRecorder implements RecorderService {
  final _recorder = AudioRecorder();
  String? _path;
  @override
  Stream<double> get levels => _recorder
      .onAmplitudeChanged(const Duration(milliseconds: 120))
      .map((a) => ((a.current + 60) / 60).clamp(0.0, 1.0));
  @override
  Future<void> start() async {
    if (!await _recorder.hasPermission()) {
      throw const ApiFailure(
        'Microphone permission is needed to record an answer. Allow it in Android Settings, then try again.',
      );
    }
    final folder = Directory(
      '${(await getApplicationSupportDirectory()).path}/recordings',
    );
    await folder.create(recursive: true);
    _path = '${folder.path}/${secureNonce()}.wav';
    await _recorder.start(
      const RecordConfig(
        encoder: AudioEncoder.wav,
        sampleRate: 16000,
        numChannels: 1,
        autoGain: true,
        echoCancel: true,
        noiseSuppress: true,
      ),
      path: _path!,
    );
  }

  @override
  Future<String?> stop() async => await _recorder.stop() ?? _path;
  @override
  Future<void> cancel() async {
    await _recorder.cancel();
    await deleteRecording(_path);
    _path = null;
  }

  @override
  Future<void> dispose() async {
    await _recorder.dispose();
    await deleteRecording(_path);
  }
}

Future<void> deleteRecording(String? path) async {
  if (path == null) return;
  try {
    final f = File(path);
    if (await f.exists()) await f.delete();
  } catch (_) {
    /* Android may already have reclaimed an obsolete recording. */
  }
}

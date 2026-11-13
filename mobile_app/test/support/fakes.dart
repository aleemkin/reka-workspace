import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:mobile_app/data/api_client.dart';
import 'package:mobile_app/data/session_store.dart';
import 'package:mobile_app/models/study_models.dart';
import 'package:mobile_app/services/audio_recorder.dart';
import 'package:mobile_app/state/billing_cubit.dart';

class MemoryStore implements SessionStore {
  final values = <String, String>{};
  @override
  Future<String?> read(String key) async => values[key];
  @override
  Future<void> write(String key, String value) async {
    values[key] = value;
  }

  @override
  Future<void> delete(String key) async {
    values.remove(key);
  }

  void session({DateTime? expiry}) {
    values['session'] = jsonEncode({
      'token': 'rk_live_test',
      'expires_at': (expiry ?? DateTime.now().add(const Duration(hours: 1)))
          .millisecondsSinceEpoch,
    });
  }
}

const user = UserProfile(id: 'u1', name: 'Ada', email: 'ada@example.org');
http.Response jsonResponse(dynamic data, {int status = 200}) => http.Response(
  jsonEncode(data),
  status,
  headers: {'content-type': 'application/json'},
);
ApiClient apiFor(FutureOr<http.Response> Function(http.Request) handler) =>
    ApiClient(client: MockClient((r) async => await handler(r)))
      ..accessToken = 'rk_live_test';

class TestRecorder implements RecorderService {
  TestRecorder(this.path);
  final String path;
  @override
  Stream<double> get levels => const Stream.empty();
  @override
  Future<void> start() async {
    await File(path).writeAsBytes(List<int>.filled(100, 0));
  }

  @override
  Future<String?> stop() async => path;
  @override
  Future<void> cancel() async {}
  @override
  Future<void> dispose() async {}
}

class TestGateway implements CheckoutGateway {
  Json? options;
  final Json? result;
  TestGateway(this.result);
  @override
  Future<Json?> open(Json value) async {
    options = value;
    return result;
  }

  @override
  void dispose() {}
}

final vaultJson = {'id': 'v1', 'name': 'My knowledge'};
final noteJson = {
  'id': 'n1',
  'title': 'Cells',
  'path': 'Bio/Cells.md',
  'lifecycle': 'active',
  'enrolled': true,
  'importance': 'core',
  'updated_at': 1000,
};
final conceptJson = {
  'id': 'c1',
  'note_id': 'n1',
  'note_title': 'Cells',
  'note_path': 'Bio/Cells.md',
  'title': 'ATP',
  'statement': 'Cellular energy',
  'kind': 'mechanism',
  'key_terms': [
    {'term': 'ATP'},
  ],
  'anchors': [
    {'quote': 'Energy'},
  ],
  'schedule': {
    'stability': 4.5,
    'difficulty': 5.2,
    'reps': 2,
    'lapses': 1,
    'state': 'review',
    'due_at': 1000,
  },
};
final questionJson = {
  'attempt_id': 'a1',
  'question_text': 'What is ATP?',
  'note_title': 'Cells',
  'concept_id': 'c1',
  'est_answer_seconds': 30,
  'feedback_mode': 'deferred',
};
http.Response libraryResponse(http.Request r) {
  final path = r.url.path.replaceFirst('/api/v1/', '');
  return switch (path) {
    'auth/me' => jsonResponse({'user': user.toJson()}),
    'vaults' => jsonResponse({
      'vaults': [vaultJson],
    }),
    'vaults/v1' => jsonResponse({
      'vault': vaultJson,
      'settings': {
        'desired_retention': .91,
        'model_mode': 'balanced',
        'allow_practice_ahead': true,
      },
    }),
    'vaults/v1/notes' => jsonResponse({
      'notes': [noteJson],
      'cursor': '',
    }),
    'vaults/v1/concepts' => jsonResponse({
      'concepts': [conceptJson],
      'next_cursor': '',
    }),
    'vaults/v1/practice/summary' => jsonResponse({
      'due_count': 3,
      'total_available': 4,
      'reviewed_today': 2,
    }),
    'vaults/v1/analytics' => jsonResponse({
      'total_reviews': 10,
      'passed_reviews': 8,
      'retention_rate': .8,
      'forecast_7d': [
        {'due_count': 3},
      ],
    }),
    'vaults/v1/practice/history' => jsonResponse({'reviews': []}),
    'billing/balance' => jsonResponse({
      'available_units': 100000000,
      'reserved_units': 0,
      'mode': 'enforced',
    }),
    'billing/prices' => jsonResponse({
      'payments_enabled': true,
      'gateway_key_id': 'rzp_test_public',
      'min_topup_paise': 10000,
      'max_topup_paise': 100000,
      'modes': {'balanced': 'model'},
    }),
    'billing/usage' => jsonResponse([]),
    _ => jsonResponse({'error': 'Unexpected route: $path'}, status: 404),
  };
}

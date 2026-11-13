import 'dart:convert';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/data/ai_repository.dart';

import 'support/fakes.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(AiRepository.channel, null);
  });
  test('phone import transfers credentials once and only retains its host identifier', () async {
    final store = MemoryStore();
    var imports = 0;
    var checks = 0;
    String? host;
    final api = apiFor((r) {
      if (r.url.path.endsWith('/ai/connection/start')) {
        final body = jsonDecode(r.body);
        host ??= body['phone_host_id'];
        expect(body['phone_host_id'], host);
        expect(host, startsWith('urn:uuid:'));
        return jsonResponse({
          'id': 'pending',
          'nonce': 'nonce',
          'client_id': 'dynamic_agent_client',
        });
      }
      if (r.url.path.endsWith('/ai/connection/import')) {
        imports++;
        final b = jsonDecode(r.body);
        expect(b['id'], 'pending');
        expect(b['credentials']['refresh_token'], 'secret-refresh');
        return jsonResponse({'connected': true});
      }
      if (r.url.path.endsWith('/ai/connection/check')) {
        checks++;
        return jsonResponse({'verified': true});
      }
      throw StateError('Unexpected request ${r.url.path}');
    })..accessToken = 'rk_live_native';
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(AiRepository.channel, (call) async {
          expect(call.method, 'signIn');
          expect(call.arguments['nonce'], 'nonce');
          expect(call.arguments['phone_host_id'], host);
          return {
            'client_id': 'oaiapp_test',
            'access_token': 'secret-access',
            'refresh_token': 'secret-refresh',
            'id_token': 'token',
            'scope': 'chatgpt.tokens.use.direct',
            'expires_in': 3600,
          };
        });
    final ai = AiRepository(api, store);
    await ai.connect();
    await ai.connect();
    expect(imports, 2);
    expect(checks, 2);
    expect(store.values.keys, contains('chatgpt-phone-host'));
    expect(jsonEncode(store.values), isNot(contains('secret-refresh')));
    expect(jsonEncode(store.values), isNot(contains('secret-access')));
    api.close();
  });
  test('cancelled browser never imports credentials', () async {
    final store = MemoryStore();
    var calls = 0;
    final api = apiFor((r) {
      calls++;
      return jsonResponse({
        'id': 'pending',
        'nonce': 'nonce',
        'client_id': 'dynamic_agent_client',
      });
    })..accessToken = 'rk_live_native';
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(AiRepository.channel, (call) async {
          throw PlatformException(code: 'cancelled');
        });
    await expectLater(
      AiRepository(api, store).connect(),
      throwsA(isA<PlatformException>()),
    );
    expect(calls, 1);
    api.close();
  });
}

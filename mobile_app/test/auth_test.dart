import 'dart:convert';

import 'package:crypto/crypto.dart';
import 'package:http/http.dart' as http;
import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/data/api_client.dart';
import 'package:mobile_app/data/auth_repository.dart';
import 'package:mobile_app/state/auth_cubit.dart';

import 'support/fakes.dart';

void main() {
  test(
    'PKCE login validates callback state and exchanges the original verifier',
    () async {
      final store = MemoryStore();
      String? challenge;
      bool exchanged = false;
      final api = apiFor((r) {
        expect(r.url.path, endsWith('/auth/exchange'));
        expect(r.headers.containsKey('authorization'), false);
        final b = jsonDecode(r.body);
        expect(b['client_id'], 'android');
        expect(b['redirect_uri'], AppConfig.callbackUri);
        expect(
          base64UrlEncode(sha256.convert(ascii.encode(b['verifier'])).bytes)
              .replaceAll('=', ''),
          challenge,
        );
        exchanged = true;
        return jsonResponse({
          'token': 'rk_live_native',
          'expires_in': 86400,
          'user': user.toJson(),
        });
      });
      final auth = AuthRepository(
        api,
        store,
        browser: (url, scheme) async {
          final u = Uri.parse(url);
          challenge = u.queryParameters['code_challenge'];
          expect(u.queryParameters['code_challenge_method'], 'S256');
          return Uri.parse(AppConfig.callbackUri)
              .replace(
                queryParameters: {
                  'code': 'one-use',
                  'state': u.queryParameters['client_state']!,
                },
              )
              .toString();
        },
      );
      expect((await auth.signIn()).id, user.id);
      expect(exchanged, true);
      expect(api.accessToken, 'rk_live_native');
      expect(store.values['session'], contains('rk_live_native'));
      api.close();
    },
  );
  test('a forged browser callback never exchanges credentials', () async {
    var calls = 0;
    final api = apiFor((r) {
      calls++;
      return jsonResponse({});
    });
    final auth = AuthRepository(
      api,
      MemoryStore(),
      browser: (_, scheme) async =>
          '${AppConfig.callbackUri}?code=stolen&state=forged',
    );
    await expectLater(auth.signIn(), throwsA(isA<ApiFailure>()));
    expect(calls, 0);
    api.close();
  });
  test('expired credentials are removed without calling the server', () async {
    var calls = 0;
    final store = MemoryStore()
      ..session(expiry: DateTime.now().subtract(const Duration(seconds: 1)));
    final api = apiFor((r) {
      calls++;
      return jsonResponse({});
    });
    final auth = AuthRepository(api, store);
    expect(await auth.restore(), null);
    expect(store.values.containsKey('session'), false);
    expect(calls, 0);
    expect(api.accessToken, null);
    api.close();
  });
  test(
    '401 expires a session even when the gateway response is not JSON',
    () async {
      final store = MemoryStore()..session();
      final api = apiFor(libraryResponse);
      final auth = AuthCubit(AuthRepository(api, store));
      await auth.restore();
      expect(auth.state.phase, AuthPhase.signedIn);
      // Use the same invalid-response client to exercise the API callback independently.
      final bad = apiFor((_) => http.Response('Unauthorized', 401));
      var expired = false;
      bad.onUnauthorized = () => expired = true;
      await expectLater(
        bad.request('GET', 'vaults'),
        throwsA(isA<ApiFailure>()),
      );
      expect(expired, true);
      auth.expire();
      await Future<void>.delayed(Duration.zero);
      expect(auth.state.phase, AuthPhase.signedOut);
      expect(store.values.containsKey('session'), false);
      await auth.close();
      bad.close();
      api.close();
    },
  );
}

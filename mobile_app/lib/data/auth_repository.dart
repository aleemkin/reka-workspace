import 'dart:convert';
import 'dart:math';

import 'package:crypto/crypto.dart';
import 'package:flutter_web_auth_2/flutter_web_auth_2.dart';

import '../models/study_models.dart';
import 'api_client.dart';
import 'session_store.dart';

typedef BrowserLogin = Future<String> Function(String url, String scheme);
String secureNonce() =>
    base64UrlEncode(List<int>.generate(32, (_) => Random.secure().nextInt(256)))
        .replaceAll('=', '');

class AuthRepository {
  AuthRepository(this.api, this.store, {BrowserLogin? browser})
    : browser = browser ?? _browser;
  final ApiClient api;
  final SessionStore store;
  final BrowserLogin browser;
  UserProfile? user;
  DateTime? expiresAt;
  static Future<String> _browser(String url, String scheme) =>
      FlutterWebAuth2.authenticate(url: url, callbackUrlScheme: scheme);
  Future<UserProfile?> restore() async {
    final raw = await store.read('session');
    if (raw == null) return null;
    Json saved;
    try {
      saved = object(jsonDecode(raw));
    } catch (_) {
      await clear();
      return null;
    }
    if (integer(saved['expires_at']) <= DateTime.now().millisecondsSinceEpoch) {
      await clear();
      return null;
    }
    api.accessToken = saved['token'];
    expiresAt = date(saved['expires_at']);
    final result = object(await api.request('GET', 'auth/me'));
    user = UserProfile.fromJson(object(result['user']));
    return user;
  }

  Future<UserProfile> signIn() async {
    final verifier = secureNonce();
    final state = secureNonce();
    final challenge = base64UrlEncode(
      sha256.convert(ascii.encode(verifier)).bytes,
    ).replaceAll('=', '');
    final login = api.uri('auth/google/login', {
      'client_id': AppConfig.nativeClient,
      'redirect_uri': AppConfig.callbackUri,
      'client_state': state,
      'code_challenge': challenge,
      'code_challenge_method': 'S256',
    });
    final result = Uri.parse(
      await browser(login.toString(), AppConfig.callbackScheme),
    );
    if (result.scheme != AppConfig.callbackScheme ||
        result.host != 'oauth' ||
        result.path != '/callback' ||
        result.queryParameters['state'] != state ||
        result.queryParameters['code'] == null ||
        result.queryParameters['error'] != null) {
      throw const ApiFailure(
        'The sign-in response could not be verified. Please try again.',
      );
    }
    final data = object(
      await api.request(
        'POST',
        'auth/exchange',
        body: {
          'code': result.queryParameters['code'],
          'client_id': AppConfig.nativeClient,
          'redirect_uri': AppConfig.callbackUri,
          'verifier': verifier,
        },
        authenticated: false,
      ),
    );
    final token = data['token'];
    if (token is! String || !token.startsWith('rk_live_')) {
      throw const ApiFailure('The server did not issue a valid session.');
    }
    final profile = UserProfile.fromJson(object(data['user']));
    if (profile.id.isEmpty) {
      throw const ApiFailure('The server did not return an account.');
    }
    final expiry = DateTime.now().add(
      Duration(seconds: integer(data['expires_in'], 86400)),
    );
    await store.write(
      'session',
      jsonEncode({
        'token': token,
        'expires_at': expiry.millisecondsSinceEpoch,
        'user': profile.toJson(),
      }),
    );
    api.accessToken = token;
    expiresAt = expiry;
    user = profile;
    return profile;
  }

  Future<void> signOut() async {
    try {
      if (api.accessToken != null) await api.request('POST', 'auth/logout');
    } finally {
      await clear();
    }
  }

  Future<void> clear() async {
    api.accessToken = null;
    user = null;
    expiresAt = null;
    await store.delete('session');
  }
}

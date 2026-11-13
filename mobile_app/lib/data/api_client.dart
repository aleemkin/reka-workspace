import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:http/http.dart' as http;

import '../models/study_models.dart';

class ApiFailure implements Exception {
  const ApiFailure(this.message, {this.status = 0, this.retryAfter = 2});
  final String message;
  final int status, retryAfter;
  @override
  String toString() => message;
  bool get unauthorized => status == 401;
}

class AppConfig {
  static const origin = String.fromEnvironment(
    'REKA_BASE_URL',
    defaultValue: 'https://reka.aleemk.in',
  );
  static const nativeClient = 'android';
  static const callbackScheme = 'in.aleemk.reka';
  static const callbackUri = '$callbackScheme://oauth/callback';
}

class ApiClient {
  ApiClient({http.Client? client, Uri? base})
    : client = client ?? http.Client(),
      base = base ?? Uri.parse('${AppConfig.origin}/api/v1/');
  final http.Client client;
  final Uri base;
  String? accessToken;
  void Function()? onUnauthorized;
  Uri uri(String path, [Map<String, String>? query]) =>
      base.resolve(path).replace(queryParameters: query);
  Future<dynamic> request(
    String method,
    String path, {
    Json? body,
    Map<String, String>? query,
    String? idempotencyKey,
    List<int>? bytes,
    bool authenticated = true,
    Duration timeout = const Duration(seconds: 30),
  }) async {
    final token = accessToken;
    if (authenticated && (token == null || token.isEmpty)) {
      throw const ApiFailure('Please sign in to continue.', status: 401);
    }
    final request = http.Request(method, uri(path, query));
    request.followRedirects = false;
    request.headers['Accept'] = 'application/json';
    if (authenticated) request.headers['Authorization'] = 'Bearer $token';
    if (idempotencyKey != null) {
      request.headers['Idempotency-Key'] = idempotencyKey;
    }
    if (bytes != null) {
      request.headers['Content-Type'] = 'audio/wav';
      request.bodyBytes = bytes;
    } else if (body != null) {
      request.headers['Content-Type'] = 'application/json';
      request.body = jsonEncode(body);
    }
    try {
      final response = await http.Response.fromStream(
        await client.send(request).timeout(timeout),
      ).timeout(timeout);
      if (response.statusCode == 401 && authenticated && accessToken == token) {
        onUnauthorized?.call();
      }
      dynamic data;
      try {
        data = response.body.isEmpty
            ? null
            : jsonDecode(utf8.decode(response.bodyBytes));
      } catch (_) {
        throw ApiFailure(
          response.statusCode >= 500
              ? 'The service is unavailable. Please try again.'
              : 'The server returned an unexpected response.',
          status: response.statusCode,
        );
      }
      if (response.statusCode < 200 || response.statusCode >= 300) {
        throw ApiFailure(
          _error(response.statusCode, object(data)['error']?.toString()),
          status: response.statusCode,
          retryAfter: (int.tryParse(response.headers['retry-after'] ?? '') ?? 2)
              .clamp(1, 300),
        );
      }
      return data;
    } on ApiFailure {
      rethrow;
    } on TimeoutException {
      throw const ApiFailure(
        'The request timed out. Check your connection and try again.',
      );
    } on SocketException {
      throw const ApiFailure(
        'You appear to be offline. Check your internet connection.',
      );
    } on http.ClientException {
      throw const ApiFailure(
        'Could not reach Reka. Check your connection and try again.',
      );
    }
  }

  String _error(int status, String? server) {
    final explanation = switch (server) {
      'chatgpt_connection_required' =>
        'Connect ChatGPT in Account to continue.',
      'chatgpt_reconnect_required' => 'Your ChatGPT connection needs attention. Check it in Account, then reconnect if needed.',
      'chatgpt_usage_limit' => 'Your ChatGPT allowance is currently used up. Try again when it resets.',
      'provider_unavailable' =>
        'ChatGPT is temporarily unavailable. Please try again shortly.',
      'model_unavailable' => 'This model is unavailable for your account. Choose another model in Account.',
      'model_or_scope_unavailable' => 'Your ChatGPT account cannot use this model. Choose another model or check your connection.',
      'reasoning_unavailable' =>
        'This reasoning setting is unavailable for the selected model.',
      'model_request_rejected' => 'This model could not use the selected settings. Try another model or reasoning level.',
      'request_outcome_unknown' => 'The connection ended before the result was confirmed. Check your latest activity before trying again.',
      'chat_expired' => 'This conversation has expired. Start a new one from the concept or evaluation.',
      _ => null,
    };
    if (explanation != null) return explanation;
    if (server != null &&
        (server.startsWith('chatgpt_') ||
            server.startsWith('model_') ||
            server.startsWith('reasoning_') ||
            server.startsWith('request_') ||
            server.startsWith('chat_'))) {
      return server.replaceAll('_', ' ');
    }
    return switch (status) {
      400 =>
        server == 'failed to initiate google login'
            ? 'Google sign-in is not configured for this Android client yet.'
            : server ?? 'Please check the information and try again.',
      401 => 'Your session expired. Please sign in again.',
      402 => 'Your balance is too low. Add funds in Account to continue.',
      403 => 'This action is unavailable for your account.',
      404 => 'This item is unavailable or has not been synced yet.',
      409 => 'This request was already submitted or changed. Refresh before retrying.',
      413 => 'The recording is too large. Please record a shorter answer.',
      429 => 'The service is busy. Please wait a moment and try again.',
      _ =>
        status >= 500
            ? 'Reka is temporarily unavailable. Please try again.'
            : 'The request could not be completed.',
    };
  }

  void close() => client.close();
}

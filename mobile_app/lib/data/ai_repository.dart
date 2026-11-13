import 'dart:convert';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;

import '../models/study_models.dart';
import 'api_client.dart';
import 'session_store.dart';

class AiRepository {
  AiRepository(this.api, this.store);
  final ApiClient api;
  final SessionStore store;
  static const channel = MethodChannel('reka/chatgpt');
  Future<Json> status() async =>
      object(await api.request('GET', 'ai/connection'));
  Future<List<Json>> models() async =>
      array(object(await api.request('GET', 'ai/models'))['models'])
          .map(object)
          .toList();
  Future<void> connect() async {
    var host = await store.read('chatgpt-phone-host');
    if (host == null) {
      final bytes = List<int>.generate(16, (_) => Random.secure().nextInt(256));
      bytes[6] = (bytes[6] & 15) | 64;
      bytes[8] = (bytes[8] & 63) | 128;
      final h = bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
      host =
          'urn:uuid:${h.substring(0, 8)}-${h.substring(8, 12)}-${h.substring(12, 16)}-${h.substring(16, 20)}-${h.substring(20)}';
      await store.write('chatgpt-phone-host', host);
    }
    final pending = object(
      await api.request(
        'POST',
        'ai/connection/start',
        body: {'phone_host_id': host},
      ),
    );
    final credentials = await channel.invokeMapMethod<String, dynamic>(
      'signIn',
      {
        'nonce': pending['nonce'],
        'client_id': pending['client_id'],
        'phone_host_id': host,
      },
    );
    if (credentials == null) {
      throw const ApiFailure('ChatGPT connection was cancelled.');
    }
    try {
      await api.request(
        'POST',
        'ai/connection/import',
        body: {'id': pending['id'], 'credentials': credentials},
        timeout: const Duration(seconds: 60),
      );
      await api.request(
        'POST',
        'ai/connection/check',
        timeout: const Duration(minutes: 2),
      );
    } finally {
      // Credentials exist only for this import. The VM owns later refreshes.
      credentials.clear();
    }
  }

  Future<void> disconnect() async {
    await api.request('DELETE', 'ai/connection');
  }

  Future<void> verify() async {
    await api.request(
      'POST',
      'ai/connection/check',
      timeout: const Duration(minutes: 2),
    );
  }

  Future<void> save(String task, String model, String reasoning) async {
    await api.request(
      'PATCH',
      'ai/settings/$task',
      body: {'model': model, 'reasoning': reasoning},
      timeout: const Duration(minutes: 2),
    );
  }

  Future<Json> createThread({String? conceptId, String? evaluationId}) async =>
      object(
        await api.request(
          'POST',
          'chats',
          body: {'concept_id': ?conceptId, 'evaluation_id': ?evaluationId},
        ),
      );
  Future<List<Json>> threads() async =>
      array(object(await api.request('GET', 'chats'))['threads'])
          .map(object)
          .toList();
  Future<Json> thread(String id) async =>
      object(await api.request('GET', 'chats/$id'));
  Future<void> deleteThread(String id) async {
    await api.request('DELETE', 'chats/$id');
  }

  Stream<Json> send(String thread, String id, String content) async* {
    final token = api.accessToken;
    if (token == null) throw const ApiFailure('Please sign in.', status: 401);
    final client = http.Client();
    try {
      final request = http.Request('POST', api.uri('chats/$thread/messages'));
      request.followRedirects = false;
      request.headers.addAll({
        'Authorization': 'Bearer $token',
        'Accept': 'text/event-stream',
        'Content-Type': 'application/json',
      });
      request.body = jsonEncode({'id': id, 'content': content});
      final response = await client
          .send(request)
          .timeout(const Duration(seconds: 60));
      if (response.statusCode != 200) {
        throw ApiFailure(
          'Chat is unavailable. Check your connection or ChatGPT allowance.',
          status: response.statusCode,
        );
      }
      String event = '';
      await for (final line
          in response.stream
              .transform(utf8.decoder)
              .transform(const LineSplitter())
              .timeout(const Duration(minutes: 5))) {
        if (line.startsWith('event:')) event = line.substring(6).trim();
        if (line.startsWith('data:')) {
          yield {...object(jsonDecode(line.substring(5))), 'event': event};
        }
      }
    } finally {
      client.close();
    }
  }
}

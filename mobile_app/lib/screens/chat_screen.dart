import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';

import '../data/ai_repository.dart';
import '../data/api_client.dart';
import '../models/study_models.dart';
import '../services/obsidian_links.dart';
import '../state/library_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';

String _expiresLabel(BuildContext context, dynamic value) {
  final date = DateTime.fromMillisecondsSinceEpoch(integer(value)).toLocal();
  return MaterialLocalizations.of(context).formatMediumDate(date);
}

class ChatScreen extends StatefulWidget {
  const ChatScreen({
    super.key,
    required this.repository,
    this.conceptId,
    this.evaluationId,
    this.threadId,
  });
  final LibraryCubit repository;
  final String? conceptId, evaluationId, threadId;
  @override
  State<ChatScreen> createState() => _ChatScreenState();
}

class _ChatScreenState extends State<ChatScreen> {
  late final ai = AiRepository(
    widget.repository.remote.api,
    widget.repository.store,
  );
  final input = TextEditingController();
  final scroll = ScrollController();
  Json? thread;
  List<Json> messages = [];
  String? error, pendingId, pendingText;
  bool sending = false, expired = false, loading = true;
  Timer? expiryTimer;
  @override
  void initState() {
    super.initState();
    load();
  }

  @override
  void dispose() {
    expiryTimer?.cancel();
    input.dispose();
    scroll.dispose();
    super.dispose();
  }

  Future<void> load() async {
    setState(() {
      loading = true;
      error = null;
    });
    try {
      final t =
          thread ??
          (widget.threadId == null
              ? await ai.createThread(
                  conceptId: widget.conceptId,
                  evaluationId: widget.evaluationId,
                )
              : object((await ai.thread(widget.threadId!))['thread']));
      // Retain an already-created thread when a subsequent read needs retrying.
      if (!mounted) return;
      thread = t;
      final data = await ai.thread(t['id'].toString());
      if (!mounted) return;
      setState(() {
        thread = object(data['thread']);
        messages = array(data['messages']).map(object).toList();
        pendingId = null;
        pendingText = null;
      });
      expiryTimer?.cancel();
      final remaining = DateTime.fromMillisecondsSinceEpoch(
        integer(thread!['expires_at']),
      ).difference(DateTime.now());
      expiryTimer = Timer(remaining.isNegative ? Duration.zero : remaining, () {
        if (mounted) {
          setState(() {
            expired = true;
            messages.clear();
            input.clear();
            pendingId = null;
            pendingText = null;
            error = 'This conversation has expired. Start a new one from the concept or evaluation.';
          });
        }
      });
      scrollToEnd(force: true);
    } catch (e) {
      if (mounted) {
        setState(
          () => error = e is ApiFailure
              ? e.message
              : 'Could not open this conversation. Please try again.',
        );
      }
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  void scrollToEnd({bool force = false}) {
    final follow =
        force || !scroll.hasClients || scroll.position.extentAfter < 140;
    if (!follow) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted && scroll.hasClients) {
        scroll.jumpTo(scroll.position.maxScrollExtent);
      }
    });
  }

  Future<void> send({bool retry = false}) async {
    final text = retry ? pendingText ?? '' : input.text.trim();
    if (text.isEmpty || sending || thread == null || expired) return;
    final id = retry
        ? pendingId!
        : List.generate(
            24,
            (_) =>
                Random.secure().nextInt(256).toRadixString(16).padLeft(2, '0'),
          ).join();
    input.clear();
    setState(() {
      sending = true;
      error = null;
      pendingId = id;
      pendingText = text;
      if (retry) {
        messages.last['content'] = '';
      } else {
        messages.add({'role': 'user', 'content': text});
        messages.add({'role': 'assistant', 'content': ''});
      }
    });
    scrollToEnd(force: true);
    try {
      var completed = false;
      await for (final event in ai.send(thread!['id'].toString(), id, text)) {
        if (!mounted || expired) return;
        if (event['event'] == 'error') {
          throw ApiFailure(switch (event['code']) {
            'chatgpt_usage_limit' =>
              'Your ChatGPT allowance is used up. Try again when it resets.',
            'chatgpt_reconnect_required' =>
              'Check your ChatGPT connection in Account before trying again.',
            'note_exceeds_model_token_budget' => 'This conversation has reached the model’s context limit. Start a new conversation.',
            'chat_expired_or_not_found' => 'This conversation has expired. Start a new one from the concept or evaluation.',
            _ => 'The reply could not finish. You can retry or reopen this conversation.',
          });
        }
        if (event['event'] == 'delta') {
          setState(
            () => messages.last['content'] =
                '${messages.last['content']}${event['text'] ?? ''}',
          );
          scrollToEnd();
        }
        if (event['event'] == 'done') completed = true;
      }
      if (!completed) {
        throw const ApiFailure(
          'The reply was interrupted. Check your connection and try again.',
        );
      }
      if (mounted) {
        setState(() {
          pendingId = null;
          pendingText = null;
        });
      }
    } catch (e) {
      if (mounted && !expired) {
        setState(
          () => error = e is ApiFailure
              ? e.message
              : 'The reply was interrupted. Please try again.',
        );
      }
    } finally {
      if (mounted) setState(() => sending = false);
    }
  }

  Future<void> delete() async {
    final yes = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Delete conversation?'),
        content: const Text(
          'Your study material and learning progress stay saved.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep it'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (yes != true || !mounted) return;
    try {
      await ai.deleteThread(thread!['id'].toString());
      if (mounted) Navigator.pop(context);
    } catch (_) {
      if (mounted) {
        message(
          context,
          'Could not delete this conversation. Please try again.',
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(
      title: const Text('A little more clarity'),
      actions: [
        if (thread != null)
          IconButton(
            tooltip: 'Delete conversation',
            onPressed: sending ? null : delete,
            icon: const Icon(Icons.delete_outline_rounded),
          ),
      ],
    ),
    body: Column(
      children: [
        Container(
          width: double.infinity,
          padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 12),
          color: context.colors.accentSoft,
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(
                Icons.bookmark_border_rounded,
                size: 18,
                color: context.colors.accent,
              ),
              const SizedBox(width: 10),
              Expanded(
                child: Text(
                  thread == null
                      ? 'A space to ask, explore and understand.'
                      : 'Saved until ${_expiresLabel(context, thread!['expires_at'])} · your grade stays unchanged',
                  style: context.type.bodySmall?.copyWith(
                    color: context.colors.accent,
                  ),
                ),
              ),
            ],
          ),
        ),
        Expanded(
          child: loading
              ? const Center(child: CircularProgressIndicator(strokeWidth: 2))
              : messages.isEmpty
              ? _ChatWelcome(
                  expired: expired,
                  onQuestion: thread == null || expired
                      ? null
                      : (text) {
                          input.text = text;
                          send();
                        },
                )
              : ListView.builder(
                  controller: scroll,
                  padding: const EdgeInsets.fromLTRB(20, 24, 20, 8),
                  itemCount: messages.length,
                  itemBuilder: (context, i) => _ChatMessage(
                    message: messages[i],
                    thinking: sending && i == messages.length - 1,
                  ),
                ),
        ),
        if (error != null)
          Padding(
            padding: const EdgeInsets.fromLTRB(20, 8, 20, 8),
            child: Surface(
              color: Theme.of(context).colorScheme.errorContainer,
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    error!,
                    style: context.type.bodySmall?.copyWith(
                      color: Theme.of(context).colorScheme.onErrorContainer,
                    ),
                  ),
                  if (!expired && !sending)
                    TextButton(
                      onPressed: pendingId != null
                          ? () => send(retry: true)
                          : load,
                      child: Text(
                        pendingId != null ? 'Retry reply' : 'Try again',
                      ),
                    ),
                ],
              ),
            ),
          ),
        SafeArea(
          top: false,
          child: Container(
            padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
            decoration: BoxDecoration(
              color: context.colors.background,
              border: Border(top: BorderSide(color: context.colors.line)),
            ),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                Expanded(
                  child: TextField(
                    controller: input,
                    minLines: 1,
                    maxLines: 5,
                    enabled: thread != null && !sending && !expired && !loading,
                    textCapitalization: TextCapitalization.sentences,
                    decoration: const InputDecoration(
                      hintText: 'What would you like to understand?',
                      contentPadding: EdgeInsets.symmetric(
                        horizontal: 16,
                        vertical: 14,
                      ),
                    ),
                  ),
                ),
                const SizedBox(width: 10),
                ValueListenableBuilder<TextEditingValue>(
                  valueListenable: input,
                  builder: (context, value, _) => IconButton.filled(
                    tooltip: 'Send message',
                    style: IconButton.styleFrom(
                      minimumSize: const Size(48, 48),
                    ),
                    onPressed:
                        thread == null ||
                            sending ||
                            expired ||
                            loading ||
                            value.text.trim().isEmpty
                        ? null
                        : () => send(),
                    icon: sending
                        ? const SizedBox(
                            width: 20,
                            height: 20,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Icons.arrow_upward_rounded),
                  ),
                ),
              ],
            ),
          ),
        ),
      ],
    ),
  );
}

class _ChatWelcome extends StatelessWidget {
  const _ChatWelcome({required this.expired, this.onQuestion});
  final bool expired;
  final ValueChanged<String>? onQuestion;
  @override
  Widget build(BuildContext context) => Center(
    child: SingleChildScrollView(
      padding: const EdgeInsets.all(28),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            padding: const EdgeInsets.all(20),
            decoration: BoxDecoration(
              color: context.colors.accentSoft,
              shape: BoxShape.circle,
            ),
            child: Icon(
              Icons.auto_awesome_outlined,
              color: context.colors.accent,
              size: 30,
            ),
          ),
          const SizedBox(height: 22),
          Text(
            expired
                ? 'Room for a new conversation'
                : 'Make room for a good question.',
            style: context.type.headlineMedium,
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: 12),
          Text(
            expired ? 'Open a concept or evaluation to start again.' : 'Ask for a simpler explanation, a practical example, or help with the part that hasn’t clicked yet.',
            style: context.type.bodyMedium?.copyWith(
              color: context.colors.muted,
            ),
            textAlign: TextAlign.center,
          ),
          if (!expired) ...[
            const SizedBox(height: 24),
            Wrap(
              alignment: WrapAlignment.center,
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final text in [
                  'Explain it simply',
                  'Give me an example',
                  'Check my understanding',
                ])
                  ActionChip(
                    label: Text(text),
                    onPressed: onQuestion == null
                        ? null
                        : () => onQuestion!(text),
                  ),
              ],
            ),
          ],
        ],
      ),
    ),
  );
}

class _ChatMessage extends StatelessWidget {
  const _ChatMessage({required this.message, required this.thinking});
  final Json message;
  final bool thinking;
  @override
  Widget build(BuildContext context) {
    final isUser = message['role'] == 'user';
    final content = message['content']?.toString() ?? '';
    return Padding(
      padding: const EdgeInsets.only(bottom: 20),
      child: Align(
        alignment: isUser ? Alignment.centerRight : Alignment.centerLeft,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 640),
          child: Surface(
            border: !isUser,
            color: isUser ? context.colors.accentSoft : context.colors.surface,
            radius: 20,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Icon(
                      isUser
                          ? Icons.person_outline_rounded
                          : Icons.auto_awesome_outlined,
                      size: 15,
                      color: context.colors.accent,
                    ),
                    const SizedBox(width: 7),
                    Text(
                      isUser ? 'You' : 'Reka',
                      style: context.type.labelLarge?.copyWith(
                        color: context.colors.accent,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 10),
                if (content.isEmpty)
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (thinking) ...[
                        const SizedBox(
                          width: 12,
                          height: 12,
                          child: CircularProgressIndicator(strokeWidth: 1.5),
                        ),
                        const SizedBox(width: 10),
                      ],
                      Flexible(
                        child: Text(
                          thinking
                              ? 'Thinking it through…'
                              : 'Reply interrupted',
                          style: context.type.bodySmall,
                        ),
                      ),
                    ],
                  )
                else
                  MarkdownBody(
                    data: content,
                    selectable: true,
                    styleSheet: MarkdownStyleSheet.fromTheme(Theme.of(context))
                        .copyWith(
                          p: context.type.bodyLarge,
                          code: TextStyle(
                            fontFamily: 'Source Code Pro',
                            fontSize: 13,
                            height: 1.6,
                            color: context.colors.teal,
                          ),
                          blockSpacing: 14,
                          codeblockDecoration: BoxDecoration(
                            color: context.colors.subtle,
                            borderRadius: BorderRadius.circular(12),
                          ),
                          blockquoteDecoration: BoxDecoration(
                            color: context.colors.subtle,
                            borderRadius: BorderRadius.circular(8),
                          ),
                        ),
                    onTapLink: (_, href, _) {
                      if (href != null) {
                        ObsidianLinks.of(context).openExternal(Uri.parse(href));
                      }
                    },
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class ChatHistoryScreen extends StatefulWidget {
  const ChatHistoryScreen({super.key, required this.repository});
  final LibraryCubit repository;
  @override
  State<ChatHistoryScreen> createState() => _ChatHistoryScreenState();
}

class _ChatHistoryScreenState extends State<ChatHistoryScreen> {
  late final ai = AiRepository(
    widget.repository.remote.api,
    widget.repository.store,
  );
  late Future<List<Json>> items = ai.threads();
  Future<void> refresh() async {
    final next = ai.threads();
    setState(() => items = next);
    await next;
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Saved conversations')),
    body: RefreshIndicator(
      onRefresh: refresh,
      child: FutureBuilder<List<Json>>(
        future: items,
        builder: (context, snapshot) {
          if (snapshot.hasError) {
            return ListView(
              padding: const EdgeInsets.all(24),
              children: [
                const EmptyState(
                  title: 'Couldn’t load conversations',
                  message:
                      'Your connection may need a moment. Please try again.',
                  icon: Icons.cloud_off_outlined,
                ),
                FilledButton(
                  onPressed: refresh,
                  child: const Text('Try again'),
                ),
              ],
            );
          }
          if (!snapshot.hasData) {
            return const Center(child: CircularProgressIndicator());
          }
          if (snapshot.data!.isEmpty) {
            return ListView(
              physics: const AlwaysScrollableScrollPhysics(),
              padding: const EdgeInsets.fromLTRB(24, 64, 24, 24),
              children: const [
                EmptyState(
                  title: 'Good questions belong here.',
                  message: 'Open a concept or evaluation and start a conversation. Come back to it here for seven days.',
                  icon: Icons.forum_outlined,
                ),
              ],
            );
          }
          return ListView(
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsets.all(24),
            children: [
              Text(
                'Keep the conversation going.',
                style: context.type.headlineMedium,
              ),
              const SizedBox(height: 8),
              Text(
                'A little clarity, saved for seven days.',
                style: context.type.bodySmall,
              ),
              const SizedBox(height: 24),
              for (final t in snapshot.data!)
                Padding(
                  padding: const EdgeInsets.only(bottom: 12),
                  child: Surface(
                    border: true,
                    onTap: () async {
                      await Navigator.push(
                        context,
                        MaterialPageRoute<void>(
                          builder: (_) => ChatScreen(
                            repository: widget.repository,
                            threadId: t['id'].toString(),
                          ),
                        ),
                      );
                      if (mounted) await refresh();
                    },
                    child: Row(
                      children: [
                        Container(
                          padding: const EdgeInsets.all(12),
                          decoration: BoxDecoration(
                            color: context.colors.accentSoft,
                            borderRadius: BorderRadius.circular(14),
                          ),
                          child: Icon(
                            t['concept_id'] != null
                                ? Icons.auto_stories_outlined
                                : Icons.fact_check_outlined,
                            color: context.colors.accent,
                            size: 21,
                          ),
                        ),
                        const SizedBox(width: 14),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                t['concept_id'] != null
                                    ? 'Concept conversation'
                                    : 'Evaluation conversation',
                                style: context.type.titleMedium,
                              ),
                              const SizedBox(height: 5),
                              Text(
                                'Saved until ${_expiresLabel(context, t['expires_at'])}',
                                style: context.type.bodySmall,
                              ),
                            ],
                          ),
                        ),
                        const SizedBox(width: 6),
                        Icon(
                          Icons.chevron_right_rounded,
                          color: context.colors.muted,
                        ),
                      ],
                    ),
                  ),
                ),
            ],
          );
        },
      ),
    ),
  );
}

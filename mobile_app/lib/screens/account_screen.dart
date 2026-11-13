import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../data/ai_repository.dart';
import '../data/api_client.dart';
import '../models/study_models.dart';
import '../services/obsidian_links.dart';
import '../state/auth_cubit.dart';
import '../state/library_cubit.dart';
import '../theme/app_theme.dart';
import '../theme/appearance.dart';
import '../widgets/common.dart';
import 'chat_screen.dart';

class AccountScreen extends StatefulWidget {
  const AccountScreen({super.key, required this.repository});
  final LibraryCubit repository;
  @override
  State<AccountScreen> createState() => _AccountScreenState();
}

class _AccountScreenState extends State<AccountScreen> {
  late final ai = AiRepository(
    widget.repository.remote.api,
    widget.repository.store,
  );
  Json? connection;
  List<Json> models = [];
  String? error, working;
  bool loading = true;

  @override
  void initState() {
    super.initState();
    load();
  }

  Future<void> load() async {
    try {
      final state = await ai.status();
      // Keep the imported connection visible if model discovery needs a retry.
      if (!mounted) return;
      setState(() => connection = state);
      final choices = state['connected'] == true ? await ai.models() : <Json>[];
      if (mounted) {
        setState(() {
          models = choices;
          error = null;
        });
      }
    } catch (e) {
      if (mounted) setState(() => error = _message(e));
    } finally {
      if (mounted) setState(() => loading = false);
    }
  }

  String _message(Object e) {
    if (e is ApiFailure) return e.message;
    if (e is PlatformException) {
      if (e.code.toLowerCase().contains('cancel')) {
        return 'Connection cancelled. You can try again whenever you’re ready.';
      }
      return 'ChatGPT sign-in could not finish. Please try again.';
    }
    return 'Could not complete this action. Please try again.';
  }

  Future<void> work(
    String label,
    Future<void> Function() action, {
    String? success,
  }) async {
    if (working != null) return;
    setState(() {
      working = label;
      error = null;
    });
    try {
      await action();
      await load();
      if (mounted && success != null) message(context, success);
    } catch (e) {
      // An import can succeed even if the subsequent inference check fails.
      await load();
      if (mounted) setState(() => error = _message(e));
    } finally {
      if (mounted) setState(() => working = null);
    }
  }

  Future<void> editTask(
    String task,
    String title,
    String description,
    IconData icon,
  ) async {
    final saved = await showModalBottomSheet<bool>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      showDragHandle: true,
      builder: (_) => _ModelSheet(
        ai: ai,
        task: task,
        title: title,
        description: description,
        setting: object(object(connection?['settings'])[task]),
        models: models,
      ),
    );
    if (saved == true && mounted) {
      await load();
      if (mounted) message(context, '$title updated');
    }
  }

  Future<void> disconnect() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Disconnect ChatGPT?'),
        content: const Text(
          'Your notes and progress stay saved. Connect again whenever you want to generate or practice.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep connected'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Disconnect'),
          ),
        ],
      ),
    );
    if (confirmed == true && mounted) {
      await work('Disconnecting…', ai.disconnect);
    }
  }

  Future<void> openLink(String url) async {
    final opened = await ObsidianLinks.of(context).openExternal(Uri.parse(url));
    if (!opened && mounted) {
      message(context, 'Could not open this link. Please try again.');
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.colors;
    final connected = connection?['connected'] == true;
    final user = widget.repository.user;
    final name = user.name.trim().isEmpty ? 'Your space' : user.name;
    final busy = working != null;
    return RefreshIndicator(
      onRefresh: load,
      child: ListView(
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(24, 16, 24, 36),
        children: [
          const PageHeading(
            'Your space',
            subtitle: 'A few settings. A learning experience that’s yours.',
          ),
          Row(
            children: [
              Container(
                width: 52,
                height: 52,
                alignment: Alignment.center,
                decoration: BoxDecoration(
                  color: c.accentSoft,
                  borderRadius: BorderRadius.circular(18),
                ),
                child: Text(
                  name.characters.first.toUpperCase(),
                  style: context.type.headlineMedium?.copyWith(color: c.accent),
                ),
              ),
              const SizedBox(width: 14),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(name, style: context.type.titleLarge),
                    const SizedBox(height: 3),
                    Text(
                      user.email,
                      style: context.type.bodySmall,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ],
                ),
              ),
            ],
          ),
          const SizedBox(height: 28),
          Surface(
            border: true,
            radius: 24,
            padding: const EdgeInsets.all(20),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Container(
                      padding: const EdgeInsets.all(11),
                      decoration: BoxDecoration(
                        color: c.accentSoft,
                        borderRadius: BorderRadius.circular(14),
                      ),
                      child: Icon(Icons.auto_awesome_rounded, color: c.accent),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            'Your ChatGPT plan',
                            style: context.type.titleLarge,
                          ),
                          const SizedBox(height: 5),
                          Text(
                            loading
                                ? 'Checking connection…'
                                : connected
                                ? 'Connected · ready to learn'
                                : 'Bring your own intelligence',
                            style: context.type.bodySmall?.copyWith(
                              color: connected ? c.teal : c.muted,
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (connected)
                      PopupMenuButton<String>(
                        tooltip: 'Connection options',
                        enabled: !busy,
                        onSelected: (v) => v == 'disconnect'
                            ? disconnect()
                            : work(
                                'Opening ChatGPT…',
                                ai.connect,
                                success: 'ChatGPT connected',
                              ),
                        itemBuilder: (_) => const [
                          PopupMenuItem(
                            value: 'reconnect',
                            child: Text('Reconnect ChatGPT'),
                          ),
                          PopupMenuItem(
                            value: 'disconnect',
                            child: Text('Disconnect ChatGPT'),
                          ),
                        ],
                      ),
                  ],
                ),
                const SizedBox(height: 18),
                Text(
                  connected
                      ? 'Study, practice and explore with your connected account. Requests use your ChatGPT allowance.'
                      : 'Turn your notes into clear study material, thoughtful questions and helpful explanations.',
                  style: context.type.bodyMedium,
                ),
                if (connected) ...[
                  const SizedBox(height: 10),
                  Text(
                    connection?['email']?.toString() ?? user.email,
                    style: context.type.bodySmall,
                  ),
                ],
                const SizedBox(height: 18),
                SizedBox(
                  width: double.infinity,
                  child: FilledButton.icon(
                    onPressed: busy || loading
                        ? null
                        : () => connected
                              ? work(
                                  'Checking connection…',
                                  ai.verify,
                                  success: 'Your connection is ready',
                                )
                              : work(
                                  'Waiting for ChatGPT…',
                                  ai.connect,
                                  success: 'ChatGPT connected',
                                ),
                    icon: busy
                        ? const SizedBox(
                            width: 18,
                            height: 18,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : Icon(
                            connected
                                ? Icons.verified_outlined
                                : Icons.arrow_outward_rounded,
                            size: 19,
                          ),
                    label: Text(
                      working ??
                          (connected
                              ? 'Check connection'
                              : 'Continue with ChatGPT'),
                    ),
                  ),
                ),
                if (connected)
                  Center(
                    child: TextButton.icon(
                      onPressed: () =>
                          openLink('https://chatgpt.com/#settings/Usage'),
                      icon: const Icon(Icons.open_in_new_rounded, size: 14),
                      label: const Text('Manage usage'),
                    ),
                  ),
                if (busy && !connected) ...[
                  const SizedBox(height: 12),
                  Text(
                    'Finish in your browser, then return to Reka.',
                    style: context.type.bodySmall,
                  ),
                ],
              ],
            ),
          ),
          if (error != null) ...[
            const SizedBox(height: 12),
            Surface(
              color: Theme.of(context).colorScheme.errorContainer,
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Icon(
                    Icons.info_outline_rounded,
                    color: Theme.of(context).colorScheme.onErrorContainer,
                    size: 20,
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Text(
                      error!,
                      style: context.type.bodyMedium?.copyWith(
                        color: Theme.of(context).colorScheme.onErrorContainer,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ],
          if (connected) ...[
            const SectionTitle('Choose how you learn'),
            Padding(
              padding: const EdgeInsets.only(bottom: 14),
              child: Text(
                'A model for every part of your learning.',
                style: context.type.bodySmall,
              ),
            ),
            Surface(
              padding: EdgeInsets.zero,
              border: true,
              child: Column(
                children: [
                  for (final (task, title, description, icon) in const [
                    (
                      'study',
                      'Study material',
                      'Concept explanations and their first questions.',
                      Icons.menu_book_outlined,
                    ),
                    (
                      'question',
                      'Follow-up questions',
                      'Practice that adapts to your previous answers.',
                      Icons.psychology_outlined,
                    ),
                    (
                      'judge',
                      'Answer evaluation',
                      'Feedback on what you understood and what to revisit.',
                      Icons.fact_check_outlined,
                    ),
                    (
                      'chat',
                      'Explanation chat',
                      'Examples, deeper explanations and a little guidance.',
                      Icons.chat_bubble_outline_rounded,
                    ),
                  ]) ...[
                    if (task != 'study')
                      Divider(height: 1, indent: 56, color: c.line),
                    ListTile(
                      contentPadding: const EdgeInsets.symmetric(
                        horizontal: 16,
                        vertical: 8,
                      ),
                      leading: Icon(icon, color: c.accent, size: 22),
                      title: Text(title, style: context.type.titleMedium),
                      subtitle: Padding(
                        padding: const EdgeInsets.only(top: 4),
                        child: Text(
                          _settingLabel(task),
                          style: context.type.bodySmall,
                        ),
                      ),
                      trailing: Icon(
                        Icons.chevron_right_rounded,
                        color: c.muted,
                      ),
                      enabled:
                          !busy && models.any((m) => m['supported'] == true),
                      onTap: () => editTask(task, title, description, icon),
                    ),
                  ],
                ],
              ),
            ),
          ],
          const SectionTitle('Make yourself at home'),
          Surface(
            border: true,
            padding: EdgeInsets.zero,
            child: Column(
              children: [
                ListTile(
                  leading: Icon(Icons.forum_outlined, color: c.accent),
                  title: Text(
                    'Saved conversations',
                    style: context.type.titleMedium,
                  ),
                  subtitle: const Text(
                    'Pick up where you left off · saved for 7 days',
                  ),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: () => Navigator.push(
                    context,
                    MaterialPageRoute<void>(
                      builder: (_) =>
                          ChatHistoryScreen(repository: widget.repository),
                    ),
                  ),
                ),
                Divider(height: 1, indent: 56, color: c.line),
                ListTile(
                  leading: Icon(Icons.extension_outlined, color: c.accent),
                  title: Text(
                    'Obsidian plugin',
                    style: context.type.titleMedium,
                  ),
                  subtitle: const Text('Connect your notes to your learning'),
                  trailing: const Icon(Icons.download_rounded),
                  onTap: () => openLink(
                    'https://reka.aleemk.in/downloads/reka-obsidian.zip',
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 20),
          Text('Appearance', style: context.type.titleMedium),
          const SizedBox(height: 12),
          LayoutBuilder(
            builder: (context, constraints) => Wrap(
              spacing: 8,
              runSpacing: 8,
              children: [
                for (final (mode, label, icon) in const [
                  (ThemeMode.system, 'System', Icons.brightness_auto_outlined),
                  (ThemeMode.light, 'Light', Icons.light_mode_outlined),
                  (ThemeMode.dark, 'Dark', Icons.dark_mode_outlined),
                ])
                  ChoiceChip(
                    label: Text(label),
                    avatar: Icon(icon, size: 16),
                    selected: Appearance.of(context).value == mode,
                    onSelected: (_) => Appearance.of(context).setMode(mode),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 28),
          TextButton.icon(
            onPressed: busy ? null : () => context.read<AuthCubit>().signOut(),
            icon: const Icon(Icons.logout_rounded, size: 18),
            label: const Text('Sign out'),
          ),
          Center(
            child: Text(
              'Reka · A little recall. A lasting connection.',
              style: context.type.bodySmall,
            ),
          ),
        ],
      ),
    );
  }

  String _settingLabel(String task) {
    final setting = object(object(connection?['settings'])[task]);
    final model = setting['model']?.toString() ?? 'gpt-6.1-sol';
    final entry = models.where((m) => m['slug'] == model).firstOrNull;
    return '${_modelName(entry ?? {'slug': model})} · ${_effortName(setting['reasoning']?.toString() ?? 'low')}';
  }
}

String _modelName(Json model) {
  final display = model['display_name']?.toString();
  if (display != null && display.isNotEmpty) return display;
  return (model['slug']?.toString() ?? 'Model')
      .replaceFirst('gpt-', 'GPT ')
      .replaceAll('-', ' ');
}

String _effortName(String value) => switch (value) {
  'low' => 'Light',
  'medium' => 'Balanced',
  'high' => 'Deep',
  'xhigh' => 'Extra deep',
  'max' => 'Maximum',
  _ => value,
};

class _ModelSheet extends StatefulWidget {
  const _ModelSheet({
    required this.ai,
    required this.task,
    required this.title,
    required this.description,
    required this.setting,
    required this.models,
  });
  final AiRepository ai;
  final String task, title, description;
  final Json setting;
  final List<Json> models;
  @override
  State<_ModelSheet> createState() => _ModelSheetState();
}

class _ModelSheetState extends State<_ModelSheet> {
  late final models = widget.models
      .where((m) => m['supported'] == true)
      .toList();
  late String model = models.any((m) => m['slug'] == widget.setting['model'])
      ? widget.setting['model'].toString()
      : models.first['slug'].toString();
  late String effort = widget.setting['reasoning']?.toString() ?? 'low';
  bool saving = false;
  String? error;
  Json get selected => models.firstWhere((m) => m['slug'] == model);
  List<String> get efforts =>
      array(object(selected['capabilities'])['reasoning_levels'])
          .map((e) => e.toString())
          .toList();

  Future<void> save() async {
    setState(() {
      saving = true;
      error = null;
    });
    try {
      await widget.ai.save(widget.task, model, effort);
      if (mounted) Navigator.pop(context, true);
    } catch (e) {
      if (mounted) {
        setState(() {
          saving = false;
          error = e is ApiFailure
              ? e.message
              : 'Could not save these settings. Please try again.';
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) => PopScope(
    canPop: !saving,
    child: SingleChildScrollView(
      padding: EdgeInsets.fromLTRB(
        24,
        0,
        24,
        24 + MediaQuery.viewInsetsOf(context).bottom,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(widget.title, style: context.type.headlineMedium),
          const SizedBox(height: 8),
          Text(widget.description, style: context.type.bodyMedium),
          const SizedBox(height: 24),
          DropdownButtonFormField<String>(
            initialValue: model,
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Model'),
            items: models
                .map(
                  (m) => DropdownMenuItem(
                    value: m['slug'].toString(),
                    child: Text(_modelName(m), overflow: TextOverflow.ellipsis),
                  ),
                )
                .toList(),
            onChanged: saving
                ? null
                : (value) {
                    if (value != null) {
                      setState(() {
                        model = value;
                        if (!efforts.contains(effort)) {
                          effort = efforts.contains('low')
                              ? 'low'
                              : efforts.first;
                        }
                      });
                    }
                  },
          ),
          const SizedBox(height: 22),
          Text('Reasoning', style: context.type.titleMedium),
          const SizedBox(height: 6),
          Text(
            'More depth can take longer and use more of your allowance.',
            style: context.type.bodySmall,
          ),
          const SizedBox(height: 12),
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              for (final e in efforts)
                ChoiceChip(
                  label: Text(_effortName(e)),
                  selected: effort == e,
                  onSelected: saving ? null : (_) => setState(() => effort = e),
                ),
            ],
          ),
          if (error != null)
            Padding(
              padding: const EdgeInsets.only(top: 16),
              child: Text(
                error!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ),
          const SizedBox(height: 24),
          SizedBox(
            width: double.infinity,
            child: FilledButton.icon(
              onPressed: saving ? null : save,
              icon: saving
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.check_rounded, size: 19),
              label: Text(saving ? 'Checking model…' : 'Save model'),
            ),
          ),
          const SizedBox(height: 10),
          Center(
            child: Text(
              'A small request checks that your selection works.',
              style: context.type.bodySmall,
              textAlign: TextAlign.center,
            ),
          ),
        ],
      ),
    ),
  );
}

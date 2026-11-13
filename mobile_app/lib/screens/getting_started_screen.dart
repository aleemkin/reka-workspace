import 'package:flutter/material.dart';

import '../data/ai_repository.dart';
import '../services/obsidian_links.dart';
import '../state/library_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';

class GettingStartedScreen extends StatefulWidget {
  const GettingStartedScreen({
    super.key,
    required this.repository,
    required this.onAccount,
  });
  final LibraryCubit repository;
  final VoidCallback onAccount;
  @override
  State<GettingStartedScreen> createState() => _GettingStartedScreenState();
}

class _GettingStartedScreenState extends State<GettingStartedScreen> {
  bool connected = false;
  bool refreshing = false;
  @override
  void initState() {
    super.initState();
    checkConnection();
  }

  Future<void> checkConnection() async {
    try {
      final status = await AiRepository(
        widget.repository.remote.api,
        widget.repository.store,
      ).status();
      if (mounted) setState(() => connected = status['connected'] == true);
    } catch (_) {
      /* Account shows connection recovery actions. */
    }
  }

  Future<void> refresh() async {
    if (refreshing) return;
    setState(() => refreshing = true);
    try {
      await widget.repository.refresh();
      await checkConnection();
    } finally {
      if (mounted) setState(() => refreshing = false);
    }
  }

  Future<void> downloadPlugin() async {
    final opened = await ObsidianLinks.of(context).openExternal(
      Uri.parse('https://reka.aleemk.in/downloads/reka-obsidian.zip'),
    );
    if (!opened && mounted) {
      message(context, 'Could not open the download. Please try again.');
    }
  }

  @override
  Widget build(BuildContext context) => RefreshIndicator(
    onRefresh: refresh,
    child: ListView(
      physics: const AlwaysScrollableScrollPhysics(),
      padding: const EdgeInsets.fromLTRB(24, 20, 24, 36),
      children: [
        Text('reka', style: designText(context, 27, weight: FontWeight.w600)),
        const SizedBox(height: 32),
        const Eyebrow('A PLACE FOR WHAT YOU LEARN'),
        const SizedBox(height: 12),
        Text(
          'Your notes.\nYour next breakthrough.',
          style: context.type.headlineLarge,
        ),
        const SizedBox(height: 12),
        Text(
          'Bring a note you care about. We’ll help you understand it, recall it and make it stick.',
          style: context.type.bodyLarge?.copyWith(color: context.colors.muted),
        ),
        const SizedBox(height: 28),
        Container(
          padding: const EdgeInsets.all(22),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(24),
            gradient: LinearGradient(
              begin: Alignment.topLeft,
              end: Alignment.bottomRight,
              colors: [context.colors.accentSoft, context.colors.surface],
            ),
            border: Border.all(color: context.colors.line),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Icon(
                Icons.auto_stories_outlined,
                color: context.colors.accent,
                size: 34,
              ),
              const SizedBox(height: 18),
              Text(
                'A small setup. A lasting habit.',
                style: context.type.titleLarge,
              ),
              const SizedBox(height: 7),
              Text(
                'Your writing stays in Obsidian. Your understanding grows here.',
                style: context.type.bodyMedium,
              ),
            ],
          ),
        ),
        const SizedBox(height: 24),
        _SetupStep(
          number: 1,
          completed: connected,
          title: connected
              ? 'ChatGPT is connected'
              : 'Connect your ChatGPT plan',
          detail: connected
              ? 'Your account is ready to create study material.'
              : 'Choose the models that help you learn best. You can do it all on your phone.',
          action: connected ? 'Open Account' : 'Connect ChatGPT',
          onTap: widget.onAccount,
        ),
        const SizedBox(height: 12),
        _SetupStep(
          number: 2,
          title: 'Add Reka to Obsidian',
          detail:
              'Download the plugin and sign in with the same Google account.',
          action: 'Get Obsidian plugin',
          onTap: downloadPlugin,
        ),
        const SizedBox(height: 12),
        _SetupStep(
          number: 3,
          title: 'Publish your first note',
          detail: 'In Obsidian, open Reka → Review and publish. Your note and study material will appear here.',
          action: 'View setup guide',
          onTap: () => showLibraryHelp(context),
        ),
        const SizedBox(height: 24),
        OutlinedButton.icon(
          onPressed: refreshing ? null : refresh,
          icon: refreshing
              ? const SizedBox(
                  width: 18,
                  height: 18,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Icons.refresh_rounded, size: 19),
          label: Text(
            refreshing
                ? 'Checking your library…'
                : 'I’ve published a note · Refresh',
          ),
        ),
      ],
    ),
  );
}

class _SetupStep extends StatelessWidget {
  const _SetupStep({
    required this.number,
    required this.title,
    required this.detail,
    required this.action,
    required this.onTap,
    this.completed = false,
  });
  final int number;
  final String title, detail, action;
  final VoidCallback onTap;
  final bool completed;
  @override
  Widget build(BuildContext context) => Surface(
    border: true,
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          width: 30,
          height: 30,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: completed
                ? context.colors.teal.withValues(alpha: .12)
                : context.colors.accentSoft,
            shape: BoxShape.circle,
          ),
          child: completed
              ? Icon(Icons.check_rounded, color: context.colors.teal, size: 18)
              : Text(
                  '$number',
                  style: context.type.titleMedium?.copyWith(
                    color: context.colors.accent,
                  ),
                ),
        ),
        const SizedBox(width: 14),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: context.type.titleMedium),
              const SizedBox(height: 6),
              Text(detail, style: context.type.bodySmall),
              const SizedBox(height: 6),
              TextButton(
                onPressed: onTap,
                style: TextButton.styleFrom(
                  padding: EdgeInsets.zero,
                  alignment: Alignment.centerLeft,
                ),
                child: Text(action),
              ),
            ],
          ),
        ),
      ],
    ),
  );
}

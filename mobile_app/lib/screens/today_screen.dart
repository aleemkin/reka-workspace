import 'package:flutter/material.dart';

import '../models/study_models.dart';
import '../state/library_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';
import 'practice_screen.dart';

class TodayScreen extends StatelessWidget {
  const TodayScreen({
    super.key,
    required this.repository,
    required this.onVaults,
    required this.onProgress,
    required this.onAccount,
  });
  final LibraryCubit repository;
  final VoidCallback onVaults, onProgress, onAccount;
  @override
  Widget build(BuildContext context) {
    final v = repository.selectedVault;
    final q = repository.queueFor(v.id);
    final stats = repository.insightsFor(v.id);
    void practice() =>
        openPage(context, PracticeScreen(repository: repository, vault: v));
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 6, 24, 24),
      children: [
        Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    'reka',
                    style: designText(context, 25, weight: FontWeight.w600),
                  ),
                  const SizedBox(height: 10),
                  Eyebrow(v.name.toUpperCase(), color: context.colors.muted),
                  InkWell(
                    onTap: () => selectVault(context, repository),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(vertical: 4),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Flexible(
                            child: Text(
                              v.obsidianVaultName,
                              overflow: TextOverflow.ellipsis,
                              style: designText(
                                context,
                                14,
                                weight: FontWeight.w500,
                              ),
                            ),
                          ),
                          const SizedBox(width: 8),
                          const FigmaGlyph('8-2-imgActionIcon', size: 16),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            Padding(
              padding: const EdgeInsets.only(top: 7),
              child: Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 10,
                  vertical: 9,
                ),
                decoration: BoxDecoration(
                  color: context.colors.orangeSoft,
                  borderRadius: BorderRadius.circular(16),
                ),
                child: Row(
                  children: [
                    const FigmaGlyph('8-2-imgActionIcon1', size: 12),
                    Text(
                      '${stats.streak} days',
                      style: designText(
                        context,
                        11,
                        color: context.colors.orange,
                        weight: FontWeight.w600,
                      ),
                    ),
                  ],
                ),
              ),
            ),
            const SizedBox(width: 16),
            Padding(
              padding: const EdgeInsets.only(top: 6),
              child: IconButton(
                tooltip: 'Open account',
                onPressed: onAccount,
                style: IconButton.styleFrom(
                  backgroundColor: context.colors.surface,
                ),
                icon: FigmaGlyph(
                  '8-2-imgActionIcon2',
                  size: 20,
                  color: context.isDark ? null : context.colors.muted,
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 20),
        Text(
          'Make it stick.',
          style: designText(context, 32, weight: FontWeight.w600),
        ),
        const SizedBox(height: 4),
        Text(
          'A little recall. A lasting connection.',
          style: designText(context, 14, color: context.colors.muted),
        ),
        const SizedBox(height: 26),
        Surface(
          color: const Color(0xFFB7A5FA),
          radius: 24,
          padding: const EdgeInsets.fromLTRB(20, 19, 16, 16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Eyebrow('YOUR DAILY SESSION', color: Color(0xFF34264F)),
              const SizedBox(height: 10),
              Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                spacing: 10,
                children: [
                  Text(
                    '${q.available}',
                    style: designText(
                      context,
                      64,
                      weight: FontWeight.w600,
                      color: const Color(0xFF171324),
                      height: 1.25,
                    ),
                  ),
                  Padding(
                    padding: const EdgeInsets.only(top: 22),
                    child: Text(
                      'concepts ready',
                      style: designText(
                        context,
                        17,
                        weight: FontWeight.w500,
                        color: const Color(0xFF2C2342),
                      ),
                    ),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Text(
                '≈ ${(q.available / 2).ceil()} min  ·  Voice practice',
                style: designText(
                  context,
                  12,
                  color: const Color(0xFF493962),
                  weight: FontWeight.w500,
                ),
              ),
              const SizedBox(height: 16),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  for (final text in [
                    '${q.due} due',
                    '${q.misconceptions} misconceptions',
                    '${q.newCount} new',
                  ])
                    Text(
                      text,
                      style: designText(
                        context,
                        10,
                        color: const Color(0xFF34264F),
                      ),
                    ),
                ],
              ),
              const SizedBox(height: 23),
              SizedBox(
                width: double.infinity,
                child: FilledButton(
                  onPressed: q.available == 0 ? null : practice,
                  style: FilledButton.styleFrom(
                    backgroundColor: const Color(0xFF171324),
                    foregroundColor: const Color(0xFFF1F3F8),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 16,
                      vertical: 13,
                    ),
                  ),
                  child: Row(
                    children: [
                      const FigmaGlyph('8-2-imgActionIcon3', size: 20),
                      const SizedBox(width: 12),
                      const Expanded(
                        child: Text(
                          'Start spoken practice',
                          style: TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const FigmaGlyph('8-2-imgActionIcon4', size: 20),
                    ],
                  ),
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 28),
        InkWell(
          onTap: onProgress,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Your memory, at a glance', style: context.type.titleLarge),
              const SizedBox(height: 5),
              Text(
                '${v.concepts} concepts  ·  FSRS-6',
                style: context.type.bodySmall,
              ),
            ],
          ),
        ),
        const SizedBox(height: 14),
        Surface(
          padding: const EdgeInsets.all(20),
          child: Column(
            children: [
              ClipRRect(
                borderRadius: BorderRadius.circular(4),
                child: Row(
                  children: [
                    for (final pair in [
                      (stats.volatile, context.colors.orange),
                      (stats.consolidating, context.colors.purple),
                      (stats.crystallized, context.colors.teal),
                    ]) ...[
                      Expanded(
                        flex: pair.$1 == 0 ? 1 : pair.$1,
                        child: Container(height: 8, color: pair.$2),
                      ),
                      if (pair.$1 != stats.crystallized)
                        const SizedBox(width: 5),
                    ],
                  ],
                ),
              ),
              const SizedBox(height: 16),
              Row(
                children: [
                  for (final pair in [
                    (stats.volatile, 'Volatile', context.colors.orange),
                    (
                      stats.consolidating,
                      'Consolidating',
                      context.colors.purple,
                    ),
                    (stats.crystallized, 'Retained', context.colors.teal),
                  ])
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            '${pair.$1}',
                            style: designText(
                              context,
                              20,
                              color: pair.$3,
                              weight: FontWeight.w600,
                            ),
                          ),
                          const SizedBox(height: 3),
                          Text(
                            pair.$2,
                            style: designText(
                              context,
                              10,
                              color: context.colors.muted,
                            ),
                          ),
                        ],
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
        if (q.misconceptions > 0) ...[
          const SizedBox(height: 18),
          Surface(
            color: context.colors.orangeSoft,
            radius: 16,
            padding: const EdgeInsets.all(16),
            onTap: practice,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const FigmaGlyph('8-2-imgActionIcon5', size: 20),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        '${q.misconceptions} mental models need a reset',
                        style: designText(
                          context,
                          12,
                          color: context.isDark
                              ? const Color(0xFFF1D1BA)
                              : context.colors.text,
                          weight: FontWeight.w600,
                        ),
                      ),
                      const SizedBox(height: 5),
                      Text(
                        'Revisit recent contradictions',
                        style: designText(
                          context,
                          11,
                          color: context.colors.orange,
                        ),
                      ),
                      const SizedBox(height: 7),
                      Text(
                        'Drill them →',
                        style: designText(
                          context,
                          11,
                          color: context.colors.orange,
                          weight: FontWeight.w600,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ],
        const SizedBox(height: 26),
        Row(
          children: [
            Expanded(child: Text('Daily goal', style: context.type.bodyMedium)),
            Text(
              '${stats.reviewsToday} / ${repository.dailyReviewGoal} reviews',
              style: context.type.bodySmall,
            ),
          ],
        ),
        const SizedBox(height: 13),
        LinearProgressIndicator(
          value: (stats.reviewsToday / repository.dailyReviewGoal).clamp(0, 1),
          minHeight: 5,
          color: context.colors.teal,
          backgroundColor: context.colors.line,
          borderRadius: BorderRadius.circular(3),
        ),
        const SizedBox(height: 20),
        Text(
          'Keep showing up. Your future self remembers.',
          style: designText(context, 11, color: context.colors.muted),
        ),
        if (repository.answers.any((a) => a.vaultId == v.id)) ...[
          const SizedBox(height: 16),
          OutlinedButton(
            onPressed: () => openPage(
              context,
              FeedbackInboxScreen(repository: repository, vaultId: v.id),
            ),
            child: const Text('View feedback'),
          ),
        ],
      ],
    );
  }
}

Future<void> selectVault(BuildContext context, LibraryCubit repository) async {
  final v = await showModalBottomSheet<Vault>(
    context: context,
    isScrollControlled: true,
    builder: (context) => SafeArea(
      child: SingleChildScrollView(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(20, 0, 20, 24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Switch vault', style: context.type.headlineMedium),
              const SizedBox(height: 6),
              Text(
                'Pick what you want to keep fresh.',
                style: context.type.bodySmall,
              ),
              const SizedBox(height: 20),
              ...repository.vaults.map(
                (v) => Padding(
                  padding: const EdgeInsets.only(bottom: 10),
                  child: VaultTile(
                    vault: v,
                    compact: true,
                    onTap: () => Navigator.pop(context, v),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    ),
  );
  if (v != null) repository.selectVault(v.id);
}

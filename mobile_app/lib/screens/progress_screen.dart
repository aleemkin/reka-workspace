import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../models/study_models.dart';
import '../state/library_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';
import 'practice_screen.dart';

class ProgressScreen extends StatefulWidget {
  const ProgressScreen({super.key, required this.repository});
  final LibraryCubit repository;
  @override
  State<ProgressScreen> createState() => _ProgressScreenState();
}

class _ProgressScreenState extends State<ProgressScreen> {
  int days = 30;
  @override
  Widget build(BuildContext context) {
    final v = widget.repository.selectedVault;
    final stats = widget.repository.insightsFor(v.id);
    final history = widget.repository.reviewLogFor(v.id);
    final recent = history
        .where((r) => DateTime.now().difference(r.reviewedAt).inDays < days)
        .toList();
    final total = stats.forecast.fold(0, (a, b) => a + b);
    final max = stats.forecast.fold(1, math.max);
    final hasReviews = stats.totalReviews > 0;
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 18, 24, 24),
      children: [
        const DesignHeading(
          eyebrow: 'YOUR MEMORY',
          title: 'Analytics',
          subtitle: 'A clearer picture of what stays.',
        ),
        const SizedBox(height: 24),
        Surface(
          padding: const EdgeInsets.all(18),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Eyebrow(
                      'RECALL ACCURACY',
                      color: context.colors.muted,
                    ),
                  ),
                  Text('All time', style: context.type.bodySmall),
                ],
              ),
              const SizedBox(height: 12),
              Text(
                hasReviews
                    ? '${(stats.retention * 100).toStringAsFixed(1)}%'
                    : '—',
                style: designText(
                  context,
                  49,
                  weight: FontWeight.w600,
                  height: 1.2,
                ),
              ),
              const SizedBox(height: 12),
              Text(
                hasReviews
                    ? '${stats.retention * 100 >= widget.repository.settingsFor(v.id).retention ? 'Above' : 'Below'} your ${widget.repository.settingsFor(v.id).retention.round()}% retention target'
                    : 'Complete a review to see your accuracy.',
                style: designText(context, 11, color: context.colors.teal),
              ),
              const SizedBox(height: 20),
              if (history.isNotEmpty) ...[
                SizedBox(
                  height: 64,
                  width: double.infinity,
                  child: CustomPaint(
                    painter: _AccuracyPainter(
                      history,
                      context.colors.teal,
                      context.colors.line,
                    ),
                  ),
                ),
                const SizedBox(height: 8),
                Text(
                  'Recent ${history.length} reviews · cumulative pass rate',
                  style: designText(context, 8, color: context.colors.muted),
                ),
              ],
            ],
          ),
        ),
        const SizedBox(height: 16),
        Row(
          children: [
            Expanded(
              child: Surface(
                padding: const EdgeInsets.all(14),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '${stats.averageStability.toStringAsFixed(1)} days',
                      style: designText(context, 23, weight: FontWeight.w600),
                    ),
                    const SizedBox(height: 8),
                    Text('Average stability', style: context.type.bodySmall),
                  ],
                ),
              ),
            ),
            const SizedBox(width: 12),
            Expanded(
              child: Surface(
                padding: const EdgeInsets.all(14),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '${stats.totalReviews}',
                      style: designText(context, 28, weight: FontWeight.w600),
                    ),
                    const SizedBox(height: 6),
                    Text('Lifetime reviews', style: context.type.bodySmall),
                    Text(
                      '${stats.passedReviews} successful recalls',
                      style: designText(context, 9, color: context.colors.teal),
                    ),
                  ],
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 30),
        Row(
          children: [
            Expanded(
              child: Text('The week ahead', style: context.type.titleLarge),
            ),
            Text('$total reviews', style: context.type.bodySmall),
          ],
        ),
        const SizedBox(height: 16),
        Surface(
          padding: const EdgeInsets.all(18),
          child: SizedBox(
            height: 164,
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: List.generate(7, (i) {
                final date = DateTime.now().add(Duration(days: i));
                const labels = [
                  'Mon',
                  'Tue',
                  'Wed',
                  'Thu',
                  'Fri',
                  'Sat',
                  'Sun',
                ];
                return Expanded(
                  child: Padding(
                    padding: EdgeInsets.only(right: i == 6 ? 0 : 9),
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        Text(
                          '${stats.forecast[i]}',
                          style: designText(
                            context,
                            10,
                            color: i == 0
                                ? context.colors.purple
                                : context.colors.muted,
                          ),
                        ),
                        const SizedBox(height: 6),
                        Container(
                          height: stats.forecast[i] / max * 100,
                          width: double.infinity,
                          decoration: BoxDecoration(
                            color: i == 0
                                ? context.colors.purple
                                : context.colors.purple.withValues(alpha: .4),
                            borderRadius: BorderRadius.circular(6),
                          ),
                        ),
                        const SizedBox(height: 16),
                        Text(
                          i == 0 ? 'Today' : labels[date.weekday - 1],
                          style: designText(
                            context,
                            9,
                            color: context.colors.muted,
                          ),
                        ),
                      ],
                    ),
                  ),
                );
              }),
            ),
          ),
        ),
        const SizedBox(height: 28),
        Text('Needs a stronger connection', style: context.type.titleLarge),
        const SizedBox(height: 14),
        if (stats.struggling.isEmpty)
          Text(
            'No struggling concepts to show.',
            style: context.type.bodySmall,
          ),
        for (final row in stats.struggling) ...[
          Surface(
            radius: 18,
            padding: const EdgeInsets.all(12),
            onTap: () {
              final concept = widget.repository
                  .conceptsFor(v.id)
                  .where((c) => c.id == row['concept_id'])
                  .firstOrNull;
              openPage(
                context,
                PracticeScreen(
                  repository: widget.repository,
                  vault: v,
                  sourceNoteId: concept?.sourceNoteId,
                ),
              );
            },
            child: Row(
              children: [
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        row['concept_title'] ?? 'Concept',
                        style: context.type.bodyMedium,
                      ),
                      const SizedBox(height: 3),
                      Text(
                        '${integer(row['lapses'])} lapses · ${decimal(row['stability']).toStringAsFixed(1)}d stability',
                        style: designText(
                          context,
                          9,
                          color: context.colors.orange,
                        ),
                      ),
                    ],
                  ),
                ),
                Text(
                  'Drill ↗',
                  style: designText(context, 10, color: context.colors.purple),
                ),
              ],
            ),
          ),
          const SizedBox(height: 8),
        ],
        const SizedBox(height: 20),
        Row(
          children: [
            Expanded(
              child: Text('Review history', style: context.type.titleLarge),
            ),
            QuietPill(
              '$days days ⌄',
              onTap: () => showModalBottomSheet<void>(
                context: context,
                builder: (context) => SafeArea(
                  child: Column(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      for (final d in [7, 30, 90])
                        ListTile(
                          title: Text('Last $d days'),
                          onTap: () {
                            setState(() => days = d);
                            Navigator.pop(context);
                          },
                        ),
                    ],
                  ),
                ),
              ),
            ),
          ],
        ),
        const SizedBox(height: 12),
        Text(
          'Showing recent loaded reviews in this period.',
          style: context.type.bodySmall,
        ),
        for (final review in recent)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(review.concept, style: context.type.bodyMedium),
            subtitle: Text(
              '${review.rating} · ${relativeTime(review.reviewedAt)}',
              style: context.type.bodySmall,
            ),
            trailing: Text(
              '${review.intervalDays.toStringAsFixed(1)} days',
              style: context.type.bodySmall,
            ),
          ),
        if (recent.isEmpty)
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 16),
            child: Text('No recent reviews.', style: context.type.bodySmall),
          ),
      ],
    );
  }
}

class _AccuracyPainter extends CustomPainter {
  _AccuracyPainter(this.history, this.color, this.grid);
  final List<StudyReview> history;
  final Color color, grid;
  @override
  void paint(Canvas canvas, Size size) {
    final guide = Paint()
      ..color = grid
      ..strokeWidth = 1;
    for (var i = 1; i < 5; i++) {
      final y = size.height * i / 5;
      canvas.drawLine(Offset(0, y), Offset(size.width, y), guide);
    }
    final sorted = history.toList()
      ..sort((a, b) => a.reviewedAt.compareTo(b.reviewedAt));
    var passed = 0;
    final path = Path();
    for (var i = 0; i < sorted.length; i++) {
      if (sorted[i].rating != 'Again') passed++;
      final x = sorted.length == 1
          ? size.width / 2
          : size.width * i / (sorted.length - 1);
      final y = size.height * (1 - passed / (i + 1));
      if (i == 0) {
        path.moveTo(x, y);
      } else {
        path.lineTo(x, y);
      }
      if (sorted.length == 1) {
        canvas.drawCircle(Offset(x, y), 3, Paint()..color = color);
      }
    }
    canvas.drawPath(
      path,
      Paint()
        ..color = color
        ..strokeWidth = 1.8
        ..style = PaintingStyle.stroke,
    );
  }

  @override
  bool shouldRepaint(covariant _AccuracyPainter old) =>
      old.history != history || old.color != color || old.grid != grid;
}

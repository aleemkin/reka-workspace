import 'chat_screen.dart';

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../models/study_models.dart';
import '../state/library_cubit.dart';
import '../state/practice_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';

class PracticeScreen extends StatefulWidget {
  const PracticeScreen({
    super.key,
    required this.repository,
    required this.vault,
    this.sourceNoteId,
    this.conceptId,
    this.practice,
  });
  final LibraryCubit repository;
  final Vault vault;
  final String? sourceNoteId, conceptId;
  final PracticeCubit? practice;
  @override
  State<PracticeScreen> createState() => _PracticeScreenState();
}

class _PracticeScreenState extends State<PracticeScreen>
    with WidgetsBindingObserver {
  late final practice =
      widget.practice ??
      PracticeCubit(
        widget.repository,
        widget.vault.id,
        noteId: widget.sourceNoteId,
        conceptId: widget.conceptId,
      );
  bool leaving = false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    if (widget.practice == null) {
      unawaited(practice.start());
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused &&
        practice.state.phase == PracticePhase.recording) {
      unawaited(practice.stop());
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    if (widget.practice == null) {
      unawaited(practice.close());
    }
    super.dispose();
  }

  Future<void> finish() async {
    final phase = practice.state.phase;
    if (phase == PracticePhase.uploading || phase == PracticePhase.stopping) {
      return;
    }
    if (phase == PracticePhase.finished) {
      setState(() => leaving = true);
      Navigator.pop(context);
      return;
    }
    if (phase == PracticePhase.recorded || phase == PracticePhase.recording) {
      final discard = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('Finish practice?'),
          content: const Text(
            'This recording has not been sent. Your submitted answers will keep processing.',
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context, false),
              child: const Text('Keep practicing'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('Discard & finish'),
            ),
          ],
        ),
      );
      if (discard != true || !mounted) return;
    }
    await practice.finish();
  }

  void feedback() => showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    builder: (sheet) => SafeArea(
      child: FractionallySizedBox(
        heightFactor: .75,
        child: BlocBuilder<LibraryCubit, LibraryState>(
          bloc: widget.repository,
          builder: (context, _) => Padding(
            padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text('Your feedback', style: context.type.headlineMedium),
                const SizedBox(height: 14),
                Expanded(
                  child: ListView(
                    children: [
                      for (final a in widget.repository.answers.where(
                        (a) => practice.ids.contains(a.id),
                      ))
                        Padding(
                          padding: const EdgeInsets.only(bottom: 10),
                          child: _AnswerTile(
                            answer: a,
                            onTap: () {
                              Navigator.pop(sheet);
                              openPage(
                                this.context,
                                a.state == EvaluationState.completed
                                    ? FeedbackScreen(
                                        repository: widget.repository,
                                        answer: a,
                                      )
                                    : EvaluationScreen(
                                        repository: widget.repository,
                                        answer: a,
                                      ),
                              );
                            },
                          ),
                        ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    ),
  );
  @override
  Widget build(
    BuildContext context,
  ) => BlocBuilder<PracticeCubit, PracticeState>(
    bloc: practice,
    builder: (context, state) {
      final showContinue =
          state.phase == PracticePhase.recorded ||
          state.phase == PracticePhase.uploading;
      final showFeedback =
          practice.ids.isNotEmpty &&
          (state.phase == PracticePhase.ready ||
              state.phase == PracticePhase.recording ||
              state.phase == PracticePhase.recorded ||
              state.phase == PracticePhase.uploading);

      Widget? bottomBar;
      if (showContinue || showFeedback) {
        bottomBar = SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(24, 4, 24, 12),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (showContinue)
                  SizedBox(
                    width: double.infinity,
                    child: FilledButton(
                      onPressed: state.phase == PracticePhase.uploading
                          ? null
                          : practice.send,
                      child: Text(
                        state.phase == PracticePhase.uploading
                            ? 'Sending audio…'
                            : 'Send answer & continue',
                      ),
                    ),
                  ),
                if (showContinue && showFeedback) const SizedBox(height: 6),
                if (showFeedback)
                  Row(
                    children: [
                      Expanded(
                        child: Text(
                          'Feedback continues in the background',
                          style: designText(
                            context,
                            10,
                            color: context.colors.muted,
                          ),
                        ),
                      ),
                      TextButton(
                        onPressed: feedback,
                        child: const Text('Feedback'),
                      ),
                    ],
                  ),
              ],
            ),
          ),
        );
      }

      return PopScope(
        canPop: leaving,
        onPopInvokedWithResult: (popped, _) {
          if (!popped) finish();
        },
        child: Scaffold(
          body: SafeArea(
            child: state.phase == PracticePhase.loading
                ? const Center(child: CircularProgressIndicator())
                : state.phase == PracticePhase.finished
                ? recap(context, state)
                : state.phase == PracticePhase.failed
                ? ListView(
                    padding: const EdgeInsets.all(24),
                    children: [
                      const PageHeading('Let’s pick up where you left off'),
                      Text(state.error ?? 'Could not load the next question.'),
                      const SizedBox(height: 20),
                      FilledButton(
                        onPressed: practice.start,
                        child: const Text('Try again'),
                      ),
                      TextButton(
                        onPressed: finish,
                        child: const Text('Finish practice'),
                      ),
                    ],
                  )
                : LayoutBuilder(
                    builder: (context, constraints) {
                      final prompt = state.question!.prompt;
                      final double promptSize = prompt.length > 140
                          ? 20
                          : prompt.length > 80
                          ? 23
                          : 27;

                      return SingleChildScrollView(
                        child: ConstrainedBox(
                          constraints: BoxConstraints(
                            minHeight: constraints.maxHeight,
                          ),
                          child: IntrinsicHeight(
                            child: Padding(
                              padding: const EdgeInsets.fromLTRB(24, 6, 24, 16),
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Row(
                                    children: [
                                      IconButton(
                                        tooltip: 'Close practice',
                                        onPressed:
                                            state.phase ==
                                                PracticePhase.uploading
                                            ? null
                                            : finish,
                                        icon: const FigmaGlyph(
                                          '8-6-imgActionIcon',
                                          size: 22,
                                        ),
                                      ),
                                      Expanded(
                                        child: Text(
                                          'FOCUS SESSION',
                                          textAlign: TextAlign.center,
                                          style: designText(
                                            context,
                                            10,
                                            color: context.colors.muted,
                                            weight: FontWeight.w600,
                                          ),
                                        ),
                                      ),
                                      Text(
                                        '${state.submitted} sent',
                                        style: context.type.bodySmall,
                                      ),
                                    ],
                                  ),
                                  const SizedBox(height: 12),
                                  Container(
                                    padding: const EdgeInsets.symmetric(
                                      horizontal: 10,
                                      vertical: 6,
                                    ),
                                    decoration: BoxDecoration(
                                      color: context.colors.purpleSoft,
                                      borderRadius: BorderRadius.circular(8),
                                    ),
                                    child: Text(
                                      state.question!.source.toUpperCase(),
                                      style: designText(
                                        context,
                                        8,
                                        color: context.colors.purple,
                                        weight: FontWeight.w600,
                                      ),
                                    ),
                                  ),
                                  const SizedBox(height: 16),
                                  Text(
                                    prompt,
                                    style: designText(
                                      context,
                                      promptSize,
                                      weight: FontWeight.w500,
                                    ),
                                  ),
                                  const SizedBox(height: 16),
                                  const Spacer(),
                                  Center(
                                    child: Text(
                                      state.phase == PracticePhase.recording
                                          ? '●  LISTENING'
                                          : state.phase ==
                                                PracticePhase.uploading
                                          ? 'SENDING YOUR ANSWER'
                                          : state.phase ==
                                                PracticePhase.recorded
                                          ? 'ANSWER RECORDED'
                                          : 'READY WHEN YOU ARE',
                                      style: designText(
                                        context,
                                        10,
                                        color:
                                            state.phase ==
                                                PracticePhase.recording
                                            ? context.colors.teal
                                            : context.colors.muted,
                                        weight: FontWeight.w600,
                                      ),
                                    ),
                                  ),
                                  const SizedBox(height: 16),
                                  SizedBox(
                                    height: 64,
                                    child: Row(
                                      mainAxisAlignment:
                                          MainAxisAlignment.spaceEvenly,
                                      children: [
                                        for (var i = 0; i < 27; i++)
                                          Container(
                                            width: 4,
                                            height:
                                                state.phase ==
                                                    PracticePhase.recording
                                                ? 8 +
                                                      56 *
                                                          state.levels
                                                              .elementAtOrNull(
                                                                i,
                                                              )!
                                                              .clamp(0, 1)
                                                : 6,
                                            decoration: BoxDecoration(
                                              color: context.colors.purple
                                                  .withValues(
                                                    alpha:
                                                        state.phase ==
                                                            PracticePhase
                                                                .recording
                                                        ? 1
                                                        : .4,
                                                  ),
                                              borderRadius:
                                                  BorderRadius.circular(2),
                                            ),
                                          ),
                                      ],
                                    ),
                                  ),
                                  const SizedBox(height: 16),
                                  Center(
                                    child: Text(
                                      '${(state.seconds ~/ 60).toString().padLeft(2, '0')}:${(state.seconds % 60).toString().padLeft(2, '0')}',
                                      style: designText(
                                        context,
                                        30,
                                        weight: FontWeight.w500,
                                      ),
                                    ),
                                  ),
                                  const SizedBox(height: 6),
                                  Center(
                                    child: Text(
                                      'Your words. Not a perfect script.',
                                      style: context.type.bodySmall,
                                    ),
                                  ),
                                  const SizedBox(height: 16),
                                  const Spacer(),
                                  Center(
                                    child: Container(
                                      padding: const EdgeInsets.all(10),
                                      decoration: BoxDecoration(
                                        color: context.colors.purpleSoft,
                                        shape: BoxShape.circle,
                                      ),
                                      child: IconButton(
                                        tooltip:
                                            state.phase ==
                                                PracticePhase.recording
                                            ? 'Stop recording'
                                            : 'Start recording',
                                        onPressed:
                                            state.phase ==
                                                    PracticePhase.uploading ||
                                                state.phase ==
                                                    PracticePhase.stopping
                                            ? null
                                            : state.phase ==
                                                  PracticePhase.recording
                                            ? practice.stop
                                            : practice.record,
                                        style: IconButton.styleFrom(
                                          fixedSize: const Size(76, 76),
                                          backgroundColor: Palette.action,
                                          foregroundColor: Palette.onAction,
                                        ),
                                        icon: Icon(
                                          state.phase == PracticePhase.recording
                                              ? Icons.stop_rounded
                                              : state.phase ==
                                                    PracticePhase.recorded
                                              ? Icons.replay_rounded
                                              : Icons.mic_none_rounded,
                                          size: 30,
                                        ),
                                      ),
                                    ),
                                  ),
                                  const SizedBox(height: 10),
                                  Center(
                                    child: Text(
                                      state.phase == PracticePhase.recording
                                          ? 'Tap to finish'
                                          : state.phase ==
                                                PracticePhase.recorded
                                          ? 'Record again'
                                          : 'Tap to speak',
                                      style: context.type.bodySmall,
                                    ),
                                  ),
                                  if (state.error != null) ...[
                                    const SizedBox(height: 10),
                                    Center(
                                      child: Text(
                                        state.error!,
                                        textAlign: TextAlign.center,
                                        style: TextStyle(
                                          color: context.colors.orange,
                                          fontSize: 12,
                                        ),
                                      ),
                                    ),
                                  ],
                                  const SizedBox(height: 8),
                                ],
                              ),
                            ),
                          ),
                        ),
                      );
                    },
                  ),
          ),
          bottomNavigationBar: bottomBar,
        ),
      );
    },
  );
  Widget recap(BuildContext context, PracticeState state) {
    final answers = widget.repository.answers.where(
      (a) => practice.ids.contains(a.id),
    );
    final ready = answers
        .where((a) => a.state == EvaluationState.completed)
        .length;
    return ListView(
      padding: const EdgeInsets.all(24),
      children: [
        const SizedBox(height: 60),
        Text(
          state.submitted == 0
              ? 'You’re all caught up.'
              : 'A little more\nremembered.',
          style: context.type.headlineLarge,
        ),
        const SizedBox(height: 18),
        Text(
          state.submitted == 0
              ? 'There are no eligible questions right now. New questions will appear as your notes are processed and reviews become due.'
              : 'Your answers are safely submitted. Evaluation can continue after you leave.',
          style: context.type.bodyLarge,
        ),
        const SizedBox(height: 30),
        Surface(
          child: Row(
            children: [
              Expanded(child: Metric('${state.submitted}', 'Submitted')),
              Expanded(child: Metric('$ready', 'Ready')),
              Expanded(
                child: Metric('${state.submitted - ready}', 'Processing'),
              ),
            ],
          ),
        ),
        const SizedBox(height: 24),
        FilledButton(onPressed: finish, child: const Text('Back to today')),
        if (practice.ids.isNotEmpty)
          TextButton(onPressed: feedback, child: const Text('Review feedback')),
      ],
    );
  }
}

class _AnswerTile extends StatelessWidget {
  const _AnswerTile({required this.answer, required this.onTap});
  final SubmittedAnswer answer;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) => Surface(
    onTap: onTap,
    child: Row(
      children: [
        Icon(
          answer.state == EvaluationState.completed
              ? Icons.check_circle_outline
              : answer.state == EvaluationState.failed
              ? Icons.error_outline
              : Icons.hourglass_bottom,
          color: answer.state == EvaluationState.completed
              ? context.colors.teal
              : context.colors.purple,
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(answer.question.source, style: context.type.titleMedium),
              const SizedBox(height: 5),
              Text(
                answer.state == EvaluationState.completed
                    ? '${ratingName(answer.rating)} · ${(answer.coverage * 100).round()}% coverage'
                    : answer.state == EvaluationState.failed
                    ? 'Needs attention'
                    : answer.blockedReason.isNotEmpty
                    ? 'Waiting: ${answer.blockedReason.replaceAll('_', ' ')}'
                    : 'Evaluating in the background',
                style: context.type.bodySmall,
              ),
            ],
          ),
        ),
        const Icon(Icons.chevron_right, size: 18),
      ],
    ),
  );
}

class EvaluationScreen extends StatelessWidget {
  const EvaluationScreen({
    super.key,
    required this.repository,
    required this.answer,
  });
  final LibraryCubit repository;
  final SubmittedAnswer answer;
  @override
  Widget build(BuildContext context) => BlocBuilder<LibraryCubit, LibraryState>(
    bloc: repository,
    builder: (context, _) => Scaffold(
      appBar: AppBar(
        centerTitle: true,
        title: Text(
          'FOCUS SESSION',
          style: designText(context, 10, color: context.colors.muted),
        ),
      ),
      body: ListView(
        padding: const EdgeInsets.all(24),
        children: [
          Text(
            answer.question.prompt,
            style: designText(context, 27, weight: FontWeight.w500),
          ),
          const SizedBox(height: 80),
          const Center(
            child: Stack(
              alignment: Alignment.center,
              children: [
                FigmaGlyph('8-10-imgEvaluatingProgressRing', size: 100),
                FigmaGlyph('8-10-imgActionIcon1', size: 36),
              ],
            ),
          ),
          const SizedBox(height: 32),
          Text(
            answer.state == EvaluationState.completed
                ? 'The dots are connected'
                : answer.state == EvaluationState.failed
                ? 'This answer needs attention'
                : 'Connecting the dots',
            textAlign: TextAlign.center,
            style: context.type.headlineMedium,
          ),
          const SizedBox(height: 12),
          Text(
            answer.error.isNotEmpty
                ? answer.error
                : answer.blockedReason.isNotEmpty
                ? 'Evaluation is waiting: ${answer.blockedReason.replaceAll('_', ' ')}.'
                : 'Your recall is checked against the source. You can keep practicing.',
            textAlign: TextAlign.center,
            style: context.type.bodyMedium,
          ),
          const SizedBox(height: 28),
          for (final item in [
            ('✓', 'Audio received', 'Your answer was safely submitted'),
            (
              '02',
              'Checking rubric evidence',
              'Matching claims to your exact words',
            ),
            (
              '03',
              'Scheduling your next review',
              'Personalized to your memory',
            ),
          ]) ...[
            Surface(
              color: item.$1 == '02' ? context.colors.purpleSoft : null,
              radius: 12,
              child: Row(
                children: [
                  Text(item.$1, style: TextStyle(color: context.colors.purple)),
                  const SizedBox(width: 16),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(item.$2, style: context.type.bodyMedium),
                        const SizedBox(height: 4),
                        Text(item.$3, style: context.type.bodySmall),
                      ],
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 8),
          ],
          const SizedBox(height: 20),
          FilledButton(
            onPressed: () => answer.state == EvaluationState.completed
                ? Navigator.pushReplacement(
                    context,
                    MaterialPageRoute<void>(
                      builder: (_) => FeedbackScreen(
                        repository: repository,
                        answer: answer,
                      ),
                    ),
                  )
                : Navigator.pop(context),
            child: Text(
              answer.state == EvaluationState.completed
                  ? 'View report'
                  : 'Continue practicing',
            ),
          ),
        ],
      ),
    ),
  );
}

class FeedbackScreen extends StatefulWidget {
  const FeedbackScreen({
    super.key,
    required this.repository,
    required this.answer,
  });
  final LibraryCubit repository;
  final SubmittedAnswer answer;
  @override
  State<FeedbackScreen> createState() => _FeedbackScreenState();
}

class _FeedbackScreenState extends State<FeedbackScreen> {
  bool flagging = false;
  @override
  Widget build(BuildContext context) {
    final a = widget.answer;
    final ev = a.evaluation ?? {};
    final points = array(ev['detail']).map(object).toList();
    final rubric = array(ev['rubric']).map(object).toList();
    final review = object(ev['review']);
    final contradiction = ev['contradiction_kind'] ?? 'none';
    return Scaffold(
      appBar: AppBar(
        centerTitle: true,
        title: Text(
          'TODAY’S REPORT',
          style: designText(context, 10, color: context.colors.muted),
        ),
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(24, 10, 24, 24),
        children: [
          Surface(
            color: a.rating >= 3
                ? context.colors.teal.withValues(alpha: .13)
                : context.colors.orangeSoft,
            radius: 22,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        ratingName(a.rating).toUpperCase(),
                        style: TextStyle(
                          color: a.rating >= 3
                              ? context.colors.teal
                              : context.colors.orange,
                        ),
                      ),
                    ),
                    Text(
                      '${(a.coverage * 100).round()}%',
                      style: designText(
                        context,
                        24,
                        color: context.colors.teal,
                        weight: FontWeight.w600,
                      ),
                    ),
                  ],
                ),
                const SizedBox(height: 12),
                Text(switch (a.overall) {
                  'correct' => 'A strong connection.',
                  'partially_correct' => 'A connection to build on.',
                  'incorrect' => 'A chance to reconnect.',
                  'no_answer' => 'Let’s revisit this idea.',
                  _ => 'Your answer, reviewed.',
                }, style: designText(context, 22, weight: FontWeight.w600)),
                const SizedBox(height: 14),
                if (review.isNotEmpty)
                  Text(
                    'Next interval: ${decimal(review['interval_days']).toStringAsFixed(1)} days',
                    style: TextStyle(color: context.colors.teal),
                  ),
                const SizedBox(height: 6),
                Text(
                  review.isEmpty ? 'Review schedule pending' : 'FSRS scheduled',
                  style: context.type.bodySmall,
                ),
              ],
            ),
          ),
          const SizedBox(height: 26),
          _heading(context, 'What you said', 'SERVER TRANSCRIPT'),
          const SizedBox(height: 14),
          Surface(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  a.transcript.isNotEmpty
                      ? '“${a.transcript}”'
                      : ev['transcript']?.toString().isNotEmpty == true
                      ? '“${ev['transcript']}”'
                      : 'The transcript is unavailable.',
                  style: designText(context, 12, color: context.colors.muted),
                ),
                const SizedBox(height: 14),
                Text(
                  'Original transcript · after submission',
                  style: context.type.bodySmall,
                ),
              ],
            ),
          ),
          const SizedBox(height: 24),
          _heading(context, 'The evidence', 'RUBRIC REVIEW'),
          const SizedBox(height: 14),
          for (final point in points) ...[
            Builder(
              builder: (context) {
                final id = (point['id'] ?? point['ID'] ?? '').toString();
                final definition =
                    rubric
                        .where((r) => (r['id'] ?? r['ID']) == id)
                        .firstOrNull ??
                    {};
                final verdict = point['verdict'] ?? point['Verdict'];
                final evidence = point['evidence'] ?? point['Evidence'] ?? '';
                final note = point['note'] ?? point['Note'] ?? '';
                final color = verdict == 'hit'
                    ? context.colors.teal
                    : context.colors.orange;
                return Surface(
                  padding: const EdgeInsets.all(13),
                  child: Row(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        verdict == 'hit'
                            ? '✓'
                            : verdict == 'partial'
                            ? '~'
                            : '−',
                        style: TextStyle(color: color),
                      ),
                      const SizedBox(width: 12),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              definition['text'] ??
                                  definition['Text'] ??
                                  'Criterion $id',
                              style: designText(
                                context,
                                12,
                                weight: FontWeight.w500,
                              ),
                            ),
                            const SizedBox(height: 6),
                            if (evidence.toString().isNotEmpty)
                              Text(
                                '“$evidence”',
                                style: designText(context, 11, color: color),
                              ),
                            if (note.toString().isNotEmpty)
                              Text(note, style: context.type.bodySmall),
                            const SizedBox(height: 6),
                            Text(
                              '${verdict ?? 'Reviewed'}${definition['weight'] == null ? '' : ' · weight ${definition['weight']}'}',
                              style: designText(
                                context,
                                9,
                                color: context.colors.muted,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                );
              },
            ),
            const SizedBox(height: 8),
          ],
          if (points.isEmpty)
            Text(
              'Detailed rubric evidence is not available for this evaluation.',
              style: context.type.bodySmall,
            ),
          const SizedBox(height: 12),
          Text(
            contradiction == 'none'
                ? '✓ No factual contradictions detected'
                : 'Review needed: ${contradiction.toString().replaceAll('_', ' ')} contradiction',
            style: TextStyle(
              color: contradiction == 'none'
                  ? context.colors.teal
                  : context.colors.orange,
              fontSize: 11,
            ),
          ),
          if (a.explanation.isNotEmpty) ...[
            const SizedBox(height: 18),
            Surface(
              color: context.colors.purpleSoft,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Eyebrow('YOUR NEXT CONNECTION'),
                  const SizedBox(height: 10),
                  Text(a.explanation, style: context.type.bodyMedium),
                ],
              ),
            ),
          ],
          if (ev['id'] != null)
            OutlinedButton.icon(
              onPressed: () => Navigator.push(
                context,
                MaterialPageRoute<void>(
                  builder: (_) => ChatScreen(
                    repository: widget.repository,
                    evaluationId: ev['id'].toString(),
                  ),
                ),
              ),
              icon: const Icon(Icons.chat_bubble_outline),
              label: const Text('Explain this evaluation'),
            ),
          if (ev['needs_review'] == true) ...[
            const SizedBox(height: 12),
            Text(
              ev['needs_review_reason'] ??
                  'This evaluation was marked for review.',
              style: TextStyle(color: context.colors.orange),
            ),
          ],
          const SizedBox(height: 20),
          FilledButton(
            onPressed: () => Navigator.pop(context),
            child: const Text('Continue'),
          ),
          TextButton(
            onPressed: a.flagged || flagging ? null : flag,
            child: Text(
              flagging
                  ? 'Sending flag…'
                  : a.flagged
                  ? 'Flagged for review'
                  : 'Flag grading or transcription',
            ),
          ),
        ],
      ),
    );
  }

  Widget _heading(BuildContext context, String title, String label) => Row(
    children: [
      Expanded(child: Text(title, style: context.type.titleLarge)),
      Text(label, style: designText(context, 9, color: context.colors.muted)),
    ],
  );
  Future<void> flag() async {
    final result = await showDialog<(String, String)>(
      context: context,
      builder: (_) => const _FlagDialog(),
    );
    if (result == null || !mounted) return;
    setState(() => flagging = true);
    try {
      await widget.repository.flagAnswer(widget.answer, result.$1, result.$2);
    } catch (e) {
      if (mounted) message(context, e.toString());
    } finally {
      if (mounted) setState(() => flagging = false);
    }
  }
}

class _FlagDialog extends StatefulWidget {
  const _FlagDialog();
  @override
  State<_FlagDialog> createState() => _FlagDialogState();
}

class _FlagDialogState extends State<_FlagDialog> {
  String reason = 'wrong_evaluation';
  final note = TextEditingController();
  @override
  void dispose() {
    note.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: const Text('Flag this evaluation'),
    content: SingleChildScrollView(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          DropdownButtonFormField<String>(
            initialValue: reason,
            isExpanded: true,
            items: [
              for (final r in [
                ('wrong_evaluation', 'The grading seems incorrect'),
                ('bad_asr', 'The transcript is incorrect'),
                ('bad_question', 'The question has a problem'),
                ('concept_incorrect', 'The concept is incorrect'),
                ('other', 'Something else'),
              ])
                DropdownMenuItem(
                  value: r.$1,
                  child: Text(
                    r.$2,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
            ],
            onChanged: (v) => reason = v!,
          ),
          const SizedBox(height: 16),
          TextField(
            controller: note,
            maxLength: 2000,
            maxLines: 3,
            decoration: const InputDecoration(
              labelText: 'Additional details (optional)',
            ),
          ),
        ],
      ),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.pop(context),
        child: const Text('Cancel'),
      ),
      FilledButton(
        onPressed: () => Navigator.pop(context, (reason, note.text)),
        child: const Text('Submit flag'),
      ),
    ],
  );
}

class FeedbackInboxScreen extends StatelessWidget {
  const FeedbackInboxScreen({
    super.key,
    required this.repository,
    required this.vaultId,
  });
  final LibraryCubit repository;
  final String vaultId;
  @override
  Widget build(BuildContext context) => BlocBuilder<LibraryCubit, LibraryState>(
    bloc: repository,
    builder: (context, _) {
      final answers = repository.answers
          .where((a) => a.vaultId == vaultId)
          .toList();
      return Scaffold(
        appBar: AppBar(title: const Text('Practice feedback')),
        body: ListView(
          padding: const EdgeInsets.all(24),
          children: [
            Text(
              '${answers.where((a) => a.state == EvaluationState.completed).length} ready · ${answers.where((a) => a.state == EvaluationState.processing).length} processing',
              style: context.type.bodySmall,
            ),
            const SizedBox(height: 20),
            for (final a in answers) ...[
              _AnswerTile(
                answer: a,
                onTap: () => openPage(
                  context,
                  a.state == EvaluationState.completed
                      ? FeedbackScreen(repository: repository, answer: a)
                      : EvaluationScreen(repository: repository, answer: a),
                ),
              ),
              const SizedBox(height: 12),
            ],
            const SectionTitle('Earlier reviews'),
            for (final review in repository.reviewLogFor(vaultId))
              ListTile(
                contentPadding: EdgeInsets.zero,
                title: Text(review.concept),
                subtitle: Text(
                  '${review.rating} · ${relativeTime(review.reviewedAt)}',
                ),
                trailing: const Icon(Icons.chevron_right),
                onTap: () async {
                  try {
                    final a = await repository.evaluationForReview(
                      review,
                      vaultId,
                    );
                    if (context.mounted) {
                      await openPage(
                        context,
                        FeedbackScreen(repository: repository, answer: a),
                      );
                    }
                  } catch (e) {
                    if (context.mounted) message(context, e.toString());
                  }
                },
              ),
          ],
        ),
      );
    },
  );
}

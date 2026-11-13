import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../models/study_models.dart';
import '../state/library_cubit.dart';
import '../services/obsidian_links.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';
import 'content_screens.dart';
import 'practice_screen.dart';

String noteWords(StudyNote n) =>
    n.wordCount?.toString() ??
    (n.body.isEmpty
        ? '—'
        : n.body.trim().split(RegExp(r'\s+')).length.toString());

class NoteOverviewScreen extends StatefulWidget {
  const NoteOverviewScreen({
    super.key,
    required this.note,
    required this.vault,
    required this.repository,
  });
  final StudyNote note;
  final Vault vault;
  final LibraryCubit repository;
  @override
  State<NoteOverviewScreen> createState() => _NoteOverviewScreenState();
}

class _NoteOverviewScreenState extends State<NoteOverviewScreen> {
  int tab = 0;
  late Future<NoteContent> content = widget.repository.fetchNoteContent(
    widget.vault.id,
    widget.note.id,
  );
  @override
  Widget build(BuildContext context) => BlocBuilder<LibraryCubit, LibraryState>(
    bloc: widget.repository,
    builder: (context, _) {
      final vault =
          widget.repository.vaults
              .where((v) => v.id == widget.vault.id)
              .firstOrNull ??
          widget.vault;
      final note =
          vault.notes.where((n) => n.id == widget.note.id).firstOrNull ??
          widget.note;
      final ideas = widget.repository
          .conceptsFor(vault.id)
          .where((c) => c.sourceNoteId == note.id)
          .toList();
      void read() => openPage(
        context,
        NoteScreen(note: note, vault: vault, repository: widget.repository),
      );
      return Scaffold(
        appBar: AppBar(
          title: Text(
            vault.obsidianVaultName,
            style: designText(context, 12, color: context.colors.muted),
          ),
          actions: [
            PopupMenuButton<String>(
              tooltip: 'Note options',
              onSelected: (value) => value == 'obsidian'
                  ? openInObsidian(context, vault, note)
                  : value == 'learning'
                  ? showNotePreferences(context, widget.repository, vault, note)
                  : showNoteInfo(context, vault, note),
              itemBuilder: (_) => const [
                PopupMenuItem(
                  value: 'obsidian',
                  child: Text('Open in Obsidian'),
                ),
                PopupMenuItem(
                  value: 'learning',
                  child: Text('Learning preferences'),
                ),
                PopupMenuItem(value: 'info', child: Text('Note information')),
              ],
            ),
          ],
        ),
        body: ListView(
          padding: const EdgeInsets.fromLTRB(24, 12, 24, 24),
          children: [
            Text(
              note.title,
              style: designText(context, 28, weight: FontWeight.w600),
            ),
            const SizedBox(height: 4),
            Text(
              '/${note.path}',
              style: designText(context, 11, color: context.colors.muted),
            ),
            const SizedBox(height: 44),
            Text(
              '${noteWords(note)} words  ·  Updated ${relativeTime(note.updatedAt)}',
              style: context.type.bodySmall,
            ),
            const SizedBox(height: 20),
            PillTabs(
              labels: ['Overview', 'Full document', 'Concepts ${ideas.length}'],
              selected: tab,
              onChanged: (i) {
                if (i == 1) {
                  read();
                } else {
                  setState(() => tab = i);
                }
              },
            ),
            const SizedBox(height: 28),
            if (tab == 0) ...[
              Text('Inside this note', style: context.type.titleLarge),
              const SizedBox(height: 14),
              FutureBuilder<NoteContent>(
                future: content,
                builder: (context, snapshot) {
                  if (snapshot.hasError) {
                    return Surface(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            snapshot.error.toString(),
                            style: context.type.bodySmall,
                          ),
                          TextButton(
                            onPressed: () {
                              final next = widget.repository.fetchNoteContent(
                                vault.id,
                                note.id,
                              );
                              setState(() {
                                content = next;
                              });
                            },
                            child: const Text('Try again'),
                          ),
                        ],
                      ),
                    );
                  }
                  if (!snapshot.hasData) {
                    return const Padding(
                      padding: EdgeInsets.all(24),
                      child: Center(child: CircularProgressIndicator()),
                    );
                  }
                  final text = snapshot.data!.markdown
                      .replaceAll(RegExp(r'^#{1,6}\s*', multiLine: true), '')
                      .trim();
                  return Surface(
                    padding: const EdgeInsets.all(16),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          text.isEmpty ? 'This note is empty.' : text,
                          style: designText(
                            context,
                            12,
                            color: context.colors.muted,
                          ),
                          maxLines: 9,
                          overflow: TextOverflow.ellipsis,
                        ),
                        const SizedBox(height: 16),
                        TextButton(
                          onPressed: read,
                          child: const Text('Read full document ↗'),
                        ),
                        if (snapshot.data!.extractionState == 'pending' ||
                            snapshot.data!.extractionState == 'running')
                          Text(
                            processingLabel(snapshot.data!.processingProgress),
                            style: context.type.bodySmall,
                          ),
                        if (snapshot.data!.extractionState == 'failed')
                          Text(
                            'Concept extraction needs attention. Check your ChatGPT connection and allowance in Account.',
                            style: context.type.bodySmall,
                          ),
                      ],
                    ),
                  );
                },
              ),
              const SizedBox(height: 28),
            ],
            Row(
              children: [
                Expanded(
                  child: Text(
                    'Extracted concepts',
                    style: context.type.titleLarge,
                  ),
                ),
                Text('${ideas.length} total', style: context.type.bodySmall),
              ],
            ),
            const SizedBox(height: 8),
            Text(
              'STABILITY · DIFFICULTY · REVIEWS',
              style: designText(context, 9, color: context.colors.muted),
            ),
            const SizedBox(height: 14),
            for (final c in tab == 0 ? ideas.take(3) : ideas) ...[
              Surface(
                padding: const EdgeInsets.all(13),
                onTap: () => openPage(
                  context,
                  ConceptScreen(
                    concept: c,
                    vault: vault,
                    repository: widget.repository,
                  ),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Expanded(
                          child: Text(
                            c.title,
                            style: designText(
                              context,
                              12,
                              weight: FontWeight.w500,
                            ),
                          ),
                        ),
                        const SizedBox(width: 6),
                        Text(
                          c.state == 'new'
                              ? 'New'
                              : c.stability < 3
                              ? 'Volatile'
                              : c.stability > 30
                              ? 'Retained'
                              : 'Consolidating',
                          style: designText(
                            context,
                            9,
                            color: c.stability < 3
                                ? context.colors.orange
                                : c.stability > 30
                                ? context.colors.teal
                                : context.colors.purple,
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 13),
                    Text(
                      c.repetitions == 0
                          ? 'Not reviewed yet'
                          : '${c.stability.toStringAsFixed(1)} days  ·  ${c.difficulty.toStringAsFixed(1)} / 10  ·  ${c.repetitions} reviews',
                      style: designText(
                        context,
                        10,
                        color: context.colors.muted,
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 10),
            ],
            if (ideas.isEmpty)
              const EmptyState(
                title: 'No concepts yet',
                message:
                    'You can read this note while the server processes it.',
                icon: Icons.auto_awesome_outlined,
              ),
            if (tab == 0 && ideas.length > 3)
              TextButton(
                onPressed: () => setState(() => tab = 2),
                child: const Text('See all extracted concepts'),
              ),
          ],
        ),
        bottomNavigationBar: SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(24, 8, 24, 24),
            child: FilledButton(
              onPressed:
                  note.enrolled &&
                      note.lifecycle == 'active' &&
                      ideas.isNotEmpty
                  ? () => openPage(
                      context,
                      PracticeScreen(
                        repository: widget.repository,
                        vault: vault,
                        sourceNoteId: note.id,
                      ),
                    )
                  : null,
              child: const Text('Practice these concepts'),
            ),
          ),
        ),
      );
    },
  );
}

String processingLabel(String raw) {
  try {
    final progress = jsonDecode(raw) as Map<String, dynamic>;
    if (progress['stage'] == 'generating') {
      return 'Study material: ${progress['completed']} of ${progress['total']} batches complete';
    }
    if (progress['stage'] == 'outlining') {
      return 'Planning complete document coverage…';
    }
  } catch (_) {}
  return 'Finding the ideas in this note…';
}

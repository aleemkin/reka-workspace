import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter/material.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:markdown/markdown.dart' as md;

import '../models/study_models.dart';
import '../state/library_cubit.dart';
import '../services/obsidian_links.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';
import 'note_overview_screen.dart' show noteWords;
import 'practice_screen.dart';
import 'chat_screen.dart';

class NoteScreen extends StatefulWidget {
  const NoteScreen({
    super.key,
    required this.note,
    required this.vault,
    required this.repository,
  });
  final StudyNote note;
  final Vault vault;
  final LibraryCubit repository;
  @override
  State<NoteScreen> createState() => _NoteScreenState();
}

class _NoteScreenState extends State<NoteScreen> {
  late Future<NoteContent> content = load();
  Future<NoteContent> load() =>
      widget.repository.fetchNoteContent(widget.vault.id, widget.note.id);
  Vault get vault =>
      widget.repository.vaults
          .where((v) => v.id == widget.vault.id)
          .firstOrNull ??
      widget.vault;
  StudyNote get note =>
      vault.notes.where((n) => n.id == widget.note.id).firstOrNull ??
      widget.note;
  @override
  Widget build(BuildContext context) => BlocBuilder<LibraryCubit, LibraryState>(
    bloc: widget.repository,
    builder: (context, _) => Scaffold(
      appBar: AppBar(
        title: Text(
          '${note.title}.md',
          style: designText(context, 12, color: context.colors.muted),
        ),
        actions: [
          PopupMenuButton<String>(
            tooltip: 'Note options',
            onSelected: (value) => value == 'obsidian'
                ? openInObsidian(context, widget.vault, note)
                : value == 'learning'
                ? showNotePreferences(
                    context,
                    widget.repository,
                    widget.vault,
                    note,
                  )
                : showNoteInfo(context, widget.vault, note),
            itemBuilder: (_) => const [
              PopupMenuItem(value: 'obsidian', child: Text('Open in Obsidian')),
              PopupMenuItem(
                value: 'learning',
                child: Text('Learning preferences'),
              ),
              PopupMenuItem(value: 'info', child: Text('Note information')),
            ],
          ),
        ],
      ),
      body: FutureBuilder<NoteContent>(
        future: content,
        builder: (context, snapshot) {
          if (snapshot.connectionState == ConnectionState.waiting) {
            return Center(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                children: [
                  const SizedBox(
                    width: 24,
                    height: 24,
                    child: CircularProgressIndicator(strokeWidth: 2),
                  ),
                  const SizedBox(height: 16),
                  Text('Opening your note…', style: context.type.bodySmall),
                ],
              ),
            );
          }
          if (snapshot.hasError || !snapshot.hasData) {
            return ListView(
              padding: const EdgeInsets.all(24),
              children: [
                const EmptyState(
                  title: 'This note isn’t available yet',
                  message: 'Try again, or read the original in Obsidian.',
                  icon: Icons.description_outlined,
                ),
                FilledButton(
                  onPressed: () {
                    final next = load();
                    setState(() {
                      content = next;
                    });
                  },
                  child: const Text('Try again'),
                ),
                const SizedBox(height: 12),
                OpenInObsidianButton(vault: widget.vault, note: note),
              ],
            );
          }
          return ListView(
            padding: const EdgeInsets.fromLTRB(24, 10, 24, 36),
            children: [
              const SizedBox(height: 16),
              Text(
                note.title,
                style: designText(context, 29, weight: FontWeight.w600),
              ),
              const SizedBox(height: 10),
              Text(
                '${noteWords(note)} words  ·  Markdown  ·  Read only',
                style: designText(context, 11, color: context.colors.muted),
              ),
              const SizedBox(height: 32),
              MarkdownBody(
                data: snapshot.data!.markdown,
                inlineSyntaxes: [ObsidianWikiLinkSyntax()],
                selectable: true,
                styleSheet: MarkdownStyleSheet.fromTheme(Theme.of(context))
                    .copyWith(
                      p: context.type.bodyLarge?.copyWith(
                        fontSize: 13,
                        height: 1.6,
                        color: context.isDark
                            ? const Color(0xFFBCC4D3)
                            : context.colors.text,
                      ),
                      h1: context.type.headlineMedium,
                      h2: context.type.titleLarge?.copyWith(
                        fontSize: 16,
                        height: 1.5,
                      ),
                      h3: context.type.titleMedium?.copyWith(
                        fontSize: 16,
                        height: 1.6,
                      ),
                      blockSpacing: 18,
                      h2Padding: const EdgeInsets.only(top: 10),
                      a: TextStyle(
                        color: context.colors.purple,
                        decoration: TextDecoration.underline,
                        decorationColor: context.colors.purple.withValues(
                          alpha: .5,
                        ),
                      ),
                      blockquote: designText(
                        context,
                        11,
                        color: context.colors.purple,
                        weight: FontWeight.w500,
                        height: 1.6,
                      ),
                      blockquoteDecoration: const BoxDecoration(),
                      blockquotePadding: const EdgeInsets.symmetric(
                        horizontal: 14,
                        vertical: 8,
                      ),
                      code: TextStyle(
                        fontFamily: 'Source Code Pro',
                        fontSize: 13,
                        color: context.colors.teal,
                      ),
                      codeblockDecoration: BoxDecoration(
                        color: context.colors.subtle,
                        borderRadius: BorderRadius.circular(12),
                      ),
                    ),
                onTapLink: (_, href, _) {
                  if (href != null) openContentLink(href);
                },
              ),
              const SizedBox(height: 28),
              Text(
                'END OF DOCUMENT',
                style: designText(
                  context,
                  9,
                  color: context.colors.muted,
                  weight: FontWeight.w600,
                ),
              ),
            ],
          );
        },
      ),
      bottomNavigationBar: SafeArea(
        top: false,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(24, 10, 24, 24),
          child: FilledButton(
            onPressed:
                note.enrolled &&
                    note.lifecycle == 'active' &&
                    widget.repository
                        .conceptsFor(widget.vault.id)
                        .any((c) => c.sourceNoteId == note.id)
                ? () => openPage(
                    context,
                    PracticeScreen(
                      repository: widget.repository,
                      vault: widget.vault,
                      sourceNoteId: note.id,
                    ),
                  )
                : null,
            child: const Text('Practice these concepts'),
          ),
        ),
      ),
    ),
  );
  Future<void> openContentLink(String href) async {
    final parsed = Uri.tryParse(href);
    if (parsed != null &&
        (parsed.scheme == 'https' || parsed.scheme == 'http')) {
      final opened = await ObsidianLinks.of(context).openExternal(parsed);
      if (!opened && mounted) {
        message(context, 'This link could not be opened.');
      }
      return;
    }
    String target;
    try {
      target = Uri.decodeComponent(
        href.startsWith('reka-note:') ? href.substring(10) : href,
      );
    } on FormatException {
      if (mounted) {
        message(
          context,
          'This link could not be read. You can open the original note in Obsidian.',
        );
      }
      return;
    }
    final split = target.split('#');
    target = split.first;
    final found = resolveSourceNote(widget.vault, note, target);
    if (found == null) {
      if (mounted) {
        message(
          context,
          'This linked note is not in your library yet. You can open the original in Obsidian.',
        );
      }
      return;
    }
    if (found.id == note.id && split.length > 1) {
      await openInObsidian(
        context,
        widget.vault,
        found,
        heading: split.sublist(1).join('#'),
      );
      return;
    }
    if (mounted) {
      await openPage(
        context,
        NoteScreen(
          note: found,
          vault: widget.vault,
          repository: widget.repository,
        ),
      );
    }
  }
}

class ObsidianWikiLinkSyntax extends md.InlineSyntax {
  ObsidianWikiLinkSyntax() : super(r'\[\[([^\]]+)\]\]');

  @override
  bool onMatch(md.InlineParser parser, Match match) {
    final parts = match.group(1)!.split('|');
    final target = parts.first;
    final label = parts.length > 1 ? parts.last : target.split('/').last;
    parser.addNode(
      md.Element.text('a', label)
        ..attributes['href'] = 'reka-note:${Uri.encodeComponent(target)}',
    );
    return true;
  }
}

StudyNote? resolveSourceNote(Vault vault, StudyNote current, String target) {
  if (target.isEmpty) return current;
  String normalize(String path) {
    final segments = <String>[];
    for (final part in path.replaceAll('\\', '/').split('/')) {
      if (part.isEmpty || part == '.') continue;
      if (part == '..') {
        if (segments.isNotEmpty) segments.removeLast();
      } else {
        segments.add(part);
      }
    }
    return segments
        .join('/')
        .replaceFirst(RegExp(r'\.md$', caseSensitive: false), '');
  }

  final parent = current.path.contains('/')
      ? current.path.substring(0, current.path.lastIndexOf('/'))
      : '';
  for (final path in [normalize('$parent/$target'), normalize(target)]) {
    final matches = vault.activeNotes
        .where((n) => normalize(n.path) == path)
        .toList();
    if (matches.length == 1) return matches.single;
  }
  final basename = normalize(target).split('/').last;
  final names = vault.activeNotes
      .where((n) => normalize(n.path).split('/').last == basename)
      .toList();
  return names.length == 1 ? names.single : null;
}

class ConceptScreen extends StatelessWidget {
  const ConceptScreen({
    super.key,
    required this.concept,
    required this.vault,
    required this.repository,
  });
  final StudyConcept concept;
  final Vault vault;
  final LibraryCubit repository;
  @override
  Widget build(BuildContext context) {
    final source = concept.sourceIn(vault);
    if (source == null) {
      return Scaffold(
        appBar: AppBar(title: const Text('Concept')),
        body: const EmptyState(
          title: 'Source note not available',
          message: 'The original source has not reached your library yet.',
        ),
      );
    }
    return Scaffold(
      appBar: AppBar(
        title: const Text('Study'),
        actions: [
          IconButton(
            tooltip: 'Open source in Obsidian',
            icon: const Icon(Icons.open_in_new_rounded),
            onPressed: () => openInObsidian(context, vault, source),
          ),
        ],
      ),
      bottomNavigationBar: SafeArea(
        top: false,
        child: Container(
          padding: const EdgeInsets.fromLTRB(24, 12, 24, 12),
          decoration: BoxDecoration(
            color: context.colors.background,
            border: Border(top: BorderSide(color: context.colors.line)),
          ),
          child: FilledButton.icon(
            onPressed: source.enrolled
                ? () => openPage(
                    context,
                    PracticeScreen(
                      repository: repository,
                      vault: vault,
                      sourceNoteId: source.id,
                      conceptId: concept.id,
                    ),
                  )
                : null,
            icon: const Icon(Icons.mic_none_rounded, size: 20),
            label: Text(
              source.enrolled
                  ? 'Practice this concept'
                  : 'Enable practice in note settings',
            ),
          ),
        ),
      ),
      body: ListView(
        padding: const EdgeInsets.fromLTRB(24, 12, 24, 32),
        children: [
          Wrap(
            spacing: 8,
            runSpacing: 8,
            children: [
              const Tag('STUDY MATERIAL', icon: Icons.auto_stories_outlined),
              if (concept.repetitions > 0 &&
                  concept.stability >= 60 &&
                  !concept.activeMisconception)
                Tag(
                  'Mastered',
                  color: context.colors.teal,
                  background: context.colors.teal.withValues(alpha: .12),
                  icon: Icons.check_circle_outline,
                ),
            ],
          ),
          const SizedBox(height: 18),
          Text(concept.title, style: context.type.headlineLarge),
          const SizedBox(height: 14),
          InkWell(
            onTap: () => openPage(
              context,
              NoteScreen(note: source, vault: vault, repository: repository),
            ),
            borderRadius: BorderRadius.circular(10),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 8),
              child: Row(
                children: [
                  Icon(
                    Icons.description_outlined,
                    size: 17,
                    color: context.colors.accent,
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      'From ${source.title}',
                      style: context.type.bodySmall?.copyWith(
                        color: context.colors.accent,
                      ),
                    ),
                  ),
                  Icon(
                    Icons.arrow_outward_rounded,
                    size: 16,
                    color: context.colors.accent,
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 24),
          MarkdownBody(
            data: concept.statement,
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
                  blockSpacing: 18,
                  h1: context.type.headlineMedium,
                  h2: context.type.titleLarge,
                  h3: context.type.titleMedium,
                  codeblockDecoration: BoxDecoration(
                    color: context.colors.subtle,
                    borderRadius: BorderRadius.circular(12),
                  ),
                ),
            onTapLink: (_, href, _) {
              if (href != null) {
                ObsidianLinks.of(context).openExternal(Uri.parse(href));
              }
            },
          ),
          if (concept.missingPrerequisites.isNotEmpty) ...[
            const SizedBox(height: 20),
            Surface(
              color: context.colors.orangeSoft,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    'A little background may help',
                    style: context.type.titleMedium?.copyWith(
                      color: context.colors.orange,
                    ),
                  ),
                  const SizedBox(height: 8),
                  Text(
                    'Not explained in the source: ${concept.missingPrerequisites.join(', ')}',
                    style: context.type.bodyMedium,
                  ),
                ],
              ),
            ),
          ],
          const SizedBox(height: 20),
          OutlinedButton.icon(
            onPressed: () => openPage(
              context,
              ChatScreen(repository: repository, conceptId: concept.id),
            ),
            icon: const Icon(Icons.chat_bubble_outline_rounded, size: 18),
            label: const Text('Explain this concept'),
          ),
          if (concept.sourceQuote != null) ...[
            const SectionTitle('In your own notes'),
            Surface(
              color: context.colors.subtle,
              border: false,
              child: Text(
                '“${concept.sourceQuote}”',
                style: context.type.bodyMedium?.copyWith(height: 1.8),
              ),
            ),
          ],
          if (concept.keyTerms.isNotEmpty) ...[
            const SectionTitle('Key terms'),
            Wrap(
              spacing: 8,
              runSpacing: 8,
              children: concept.keyTerms
                  .map(
                    (term) => Tag(
                      term,
                      color: context.colors.muted,
                      background: context.colors.subtle,
                    ),
                  )
                  .toList(),
            ),
          ],
          const SizedBox(height: 24),
          Surface(
            padding: EdgeInsets.zero,
            child: ExpansionTile(
              title: Text('Learning details', style: context.type.titleMedium),
              subtitle: Text(
                'Review timing and your learning history',
                style: context.type.bodySmall,
              ),
              shape: const Border(),
              collapsedShape: const Border(),
              childrenPadding: const EdgeInsets.fromLTRB(18, 0, 18, 18),
              children: [
                _DetailRow(
                  'Review status',
                  concept.due ? 'Ready to review' : 'Learning',
                ),
                _DetailRow('Previous reviews', '${concept.repetitions}'),
                _DetailRow('Times to revisit', '${concept.lapses}'),
                const Divider(),
                _DetailRow('Memory stability', '${concept.stability} days'),
                _DetailRow('Difficulty', '${concept.difficulty} / 10'),
                _DetailRow('Kind', concept.kind),
                _DetailRow('Importance', concept.importance),
                const SizedBox(height: 8),
                Text(
                  'Stability estimates how long this idea stays familiar. Difficulty helps schedule your next review.',
                  style: context.type.bodySmall,
                ),
              ],
            ),
          ),
          const SizedBox(height: 18),
          Text('Source: ${source.path}', style: context.type.bodySmall),
        ],
      ),
    );
  }
}

class ConceptListTile extends StatelessWidget {
  const ConceptListTile({
    super.key,
    required this.concept,
    required this.onTap,
  });
  final StudyConcept concept;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) => Surface(
    onTap: onTap,
    padding: const EdgeInsets.all(16),
    radius: 16,
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          padding: const EdgeInsets.all(9),
          decoration: BoxDecoration(
            color: context.colors.purpleSoft,
            borderRadius: BorderRadius.circular(10),
          ),
          child: Icon(
            Icons.hub_outlined,
            color: context.colors.purple,
            size: 18,
          ),
        ),
        const SizedBox(width: 12),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(concept.title, style: context.type.titleMedium),
              const SizedBox(height: 6),
              Text(
                concept.statement,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: context.type.bodySmall,
              ),
              const SizedBox(height: 8),
              Text(
                concept.source,
                style: context.type.bodySmall?.copyWith(
                  fontSize: 10,
                  color: context.colors.purple,
                ),
              ),
            ],
          ),
        ),
        const SizedBox(width: 6),
        Icon(
          Icons.chevron_right_rounded,
          size: 18,
          color: context.colors.muted,
        ),
      ],
    ),
  );
}

class NoteListTile extends StatelessWidget {
  const NoteListTile({super.key, required this.note, required this.onTap});
  final StudyNote note;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) {
    final preview = note.body
        .replaceAll(RegExp(r'[#>*_`\[\]]'), '')
        .replaceAll(RegExp(r'\s+'), ' ')
        .trim();
    return Surface(
      onTap: onTap,
      padding: const EdgeInsets.all(16),
      radius: 16,
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Container(
            padding: const EdgeInsets.all(10),
            decoration: BoxDecoration(
              color: context.colors.subtle,
              borderRadius: BorderRadius.circular(12),
            ),
            child: Icon(
              Icons.description_outlined,
              size: 21,
              color: context.colors.purple,
            ),
          ),
          const SizedBox(width: 12),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(note.title, style: context.type.titleMedium),
                const SizedBox(height: 6),
                Text(
                  preview.isEmpty ? note.path : preview,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: context.type.bodySmall,
                ),
                const SizedBox(height: 8),
                Text(
                  '${note.concepts} concepts · ${note.path.contains('/') ? note.path.split('/').first : 'Note'}',
                  style: context.type.bodySmall?.copyWith(fontSize: 10),
                ),
              ],
            ),
          ),
          const SizedBox(width: 6),
          Icon(
            Icons.chevron_right_rounded,
            size: 18,
            color: context.colors.muted,
          ),
        ],
      ),
    );
  }
}

void showNoteInfo(BuildContext context, Vault vault, StudyNote note) =>
    showModalBottomSheet<void>(
      context: context,
      builder: (context) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('Note information', style: context.type.titleLarge),
              const SizedBox(height: 18),
              _DetailRow('Vault', vault.obsidianVaultName),
              const SizedBox(height: 8),
              Text('Original file', style: context.type.bodySmall),
              const SizedBox(height: 5),
              SelectableText(note.path),
              const SizedBox(height: 22),
              OpenInObsidianButton(vault: vault, note: note),
            ],
          ),
        ),
      ),
    );

void showNotePreferences(
  BuildContext context,
  LibraryCubit repository,
  Vault vault,
  StudyNote initial,
) => showModalBottomSheet<void>(
  context: context,
  isScrollControlled: true,
  builder: (sheetContext) {
    bool busy = false;
    return StatefulBuilder(
      builder: (context, setModalState) =>
          BlocBuilder<LibraryCubit, LibraryState>(
            bloc: repository,
            builder: (context, _) {
              final current =
                  repository.vaults
                      .where((v) => v.id == vault.id)
                      .firstOrNull ??
                  vault;
              final note =
                  current.notes.where((n) => n.id == initial.id).firstOrNull ??
                  initial;
              Future<void> update({
                bool? enrolled,
                String? importance,
                bool? markedForReview,
                String? lifecycle,
              }) async {
                setModalState(() => busy = true);
                try {
                  await repository.updateNoteMetadata(
                    vault.id,
                    note.id,
                    enrolled: enrolled,
                    importance: importance,
                    markedForReview: markedForReview,
                    lifecycle: lifecycle,
                  );
                } catch (e) {
                  if (context.mounted) message(context, e.toString());
                } finally {
                  if (context.mounted) setModalState(() => busy = false);
                }
              }

              return SafeArea(
                child: SingleChildScrollView(
                  padding: const EdgeInsets.fromLTRB(24, 4, 24, 24),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        'Learning preferences',
                        style: context.type.headlineMedium,
                      ),
                      const SizedBox(height: 8),
                      Text(note.title, style: context.type.bodySmall),
                      const SizedBox(height: 20),
                      SwitchListTile(
                        contentPadding: EdgeInsets.zero,
                        title: const Text('Include in practice'),
                        value: note.enrolled,
                        onChanged: busy ? null : (v) => update(enrolled: v),
                      ),
                      SwitchListTile(
                        contentPadding: EdgeInsets.zero,
                        title: const Text('Prioritize for review'),
                        value: note.markedForReview,
                        onChanged: busy
                            ? null
                            : (v) => update(markedForReview: v),
                      ),
                      const SizedBox(height: 12),
                      Text('Importance', style: context.type.titleMedium),
                      const SizedBox(height: 10),
                      Wrap(
                        spacing: 8,
                        children: [
                          for (final value in ['core', 'supporting', 'detail'])
                            ChoiceChip(
                              label: Text(
                                value[0].toUpperCase() + value.substring(1),
                              ),
                              selected: note.importance == value,
                              onSelected: busy
                                  ? null
                                  : (_) => update(importance: value),
                            ),
                        ],
                      ),
                      const SizedBox(height: 20),
                      DropdownButtonFormField<String>(
                        initialValue: note.lifecycle,
                        decoration: const InputDecoration(
                          labelText: 'Learning status',
                        ),
                        items: const [
                          DropdownMenuItem(
                            value: 'active',
                            child: Text('Active'),
                          ),
                          DropdownMenuItem(
                            value: 'excluded',
                            child: Text('Excluded'),
                          ),
                          DropdownMenuItem(
                            value: 'archived',
                            child: Text('Archived'),
                          ),
                        ],
                        onChanged: busy ? null : (v) => update(lifecycle: v),
                      ),
                      const SizedBox(height: 22),
                      FilledButton(
                        onPressed: busy ? null : () => Navigator.pop(context),
                        child: Text(busy ? 'Saving…' : 'Done'),
                      ),
                    ],
                  ),
                ),
              );
            },
          ),
    );
  },
);

class _DetailRow extends StatelessWidget {
  const _DetailRow(this.label, this.value);
  final String label, value;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 8),
    child: Row(
      children: [
        Expanded(child: Text(label, style: context.type.bodySmall)),
        const SizedBox(width: 12),
        Flexible(
          child: Text(
            value,
            style: context.type.bodyMedium,
            textAlign: TextAlign.right,
          ),
        ),
      ],
    ),
  );
}

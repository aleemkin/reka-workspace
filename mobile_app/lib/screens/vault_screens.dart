import 'package:flutter/material.dart';

import '../models/study_models.dart';
import '../state/library_cubit.dart';
import '../services/obsidian_links.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import 'content_screens.dart';
import 'note_overview_screen.dart';
import 'today_screen.dart' show selectVault;
import '../widgets/figma_ui.dart';
export 'content_screens.dart' show NoteScreen, ConceptScreen;

/// A reading library supplied by the signed-in account, not a vault sync client.
class VaultsScreen extends StatefulWidget {
  const VaultsScreen({super.key, required this.repository});
  final LibraryCubit repository;
  @override
  State<VaultsScreen> createState() => _VaultsScreenState();
}

class _VaultsScreenState extends State<VaultsScreen> {
  String query = '';
  int filter = 0;
  bool all = false;
  bool reverse = false;
  @override
  Widget build(BuildContext context) {
    final v = widget.repository.selectedVault;
    final notes = v.notes
        .where(
          (n) =>
              '${n.title} ${n.path}'.toLowerCase().contains(
                query.toLowerCase(),
              ) &&
              (filter == 0 && n.lifecycle != 'archived' ||
                  filter == 1 && n.enrolled && n.lifecycle == 'active' ||
                  filter == 2 && (!n.enrolled || n.lifecycle != 'active')),
        )
        .toList();
    if (reverse) {
      notes.sort((a, b) => a.title.compareTo(b.title));
    } else {
      notes.sort(
        (a, b) => (b.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0))
            .compareTo(a.updatedAt ?? DateTime.fromMillisecondsSinceEpoch(0)),
      );
    }
    final shown = query.isNotEmpty || all || filter != 0
        ? notes
        : notes.take(4).toList();
    return ListView(
      padding: const EdgeInsets.fromLTRB(24, 18, 24, 24),
      children: [
        DesignHeading(
          eyebrow: 'YOUR KNOWLEDGE',
          title: 'Vaults',
          trailing: QuietPill(
            'Personal ⌄',
            onTap: () => selectVault(context, widget.repository),
          ),
        ),
        const SizedBox(height: 22),
        Row(
          children: [
            Expanded(
              child: Text(
                v.name,
                style: designText(context, 16, weight: FontWeight.w500),
              ),
            ),
            PopupMenuButton<String>(
              tooltip: 'Vault options',
              padding: EdgeInsets.zero,
              style: IconButton.styleFrom(
                minimumSize: const Size(24, 24),
                maximumSize: const Size(24, 24),
                padding: EdgeInsets.zero,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              onSelected: (value) => value == 'settings'
                  ? openPage(
                      context,
                      VaultSettingsScreen(
                        vault: v,
                        repository: widget.repository,
                      ),
                    )
                  : value == 'concepts'
                  ? openPage(
                      context,
                      Scaffold(
                        appBar: AppBar(title: const Text('All concepts')),
                        body: SingleChildScrollView(
                          padding: const EdgeInsets.all(24),
                          child: ContentBrowser(
                            vault: v,
                            repository: widget.repository,
                          ),
                        ),
                      ),
                    )
                  : showLibraryHelp(context),
              itemBuilder: (_) => const [
                PopupMenuItem(
                  value: 'settings',
                  child: Text('Learning preferences'),
                ),
                PopupMenuItem(
                  value: 'concepts',
                  child: Text('Browse all concepts'),
                ),
                PopupMenuItem(
                  value: 'help',
                  child: Text('Obsidian & your library'),
                ),
              ],
              icon: Icon(Icons.more_horiz_rounded, color: context.colors.muted),
            ),
          ],
        ),
        Text(
          '${v.notes.length} documents  ·  ${v.concepts} concepts',
          style: designText(context, 12, color: context.colors.muted),
        ),
        const SizedBox(height: 24),
        TextField(
          onChanged: (s) => setState(() => query = s),
          decoration: const InputDecoration(
            hintText: 'Search titles or topics',
            isDense: true,
            contentPadding: EdgeInsets.symmetric(horizontal: 16, vertical: 12),
            prefixIconConstraints: BoxConstraints(
              minWidth: 46,
              minHeight: 46,
              maxHeight: 46,
            ),
            prefixIcon: Padding(
              padding: EdgeInsets.all(13),
              child: FigmaGlyph('8-18-imgDocumentActionIcon', size: 18),
            ),
          ),
        ),
        const SizedBox(height: 16),
        PillTabs(
          labels: const ['Current', 'In practice', 'Paused / Archived'],
          selected: filter,
          onChanged: (i) => setState(() => filter = i),
        ),
        const SizedBox(height: 24),
        Row(
          children: [
            Expanded(child: Eyebrow('DOCUMENTS', color: context.colors.muted)),
            TextButton(
              onPressed: () => setState(() => reverse = !reverse),
              style: TextButton.styleFrom(
                minimumSize: const Size(0, 30),
                padding: EdgeInsets.zero,
                tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              ),
              child: Text(
                reverse ? 'Title ↑' : 'Last updated ↓',
                style: designText(context, 10, color: context.colors.muted),
              ),
            ),
          ],
        ),
        if (shown.isEmpty)
          const EmptyState(
            title: 'Nothing found',
            message: 'Try another title or filter.',
            icon: Icons.search_rounded,
          ),
        for (final n in shown) ...[
          DocumentCard(
            note: n,
            index: v.notes.indexOf(n),
            onTap: () => openPage(
              context,
              NoteOverviewScreen(
                note: n,
                vault: v,
                repository: widget.repository,
              ),
            ),
          ),
          const SizedBox(height: 12),
        ],
        const SizedBox(height: 16),
        FilledButton(
          onPressed: () => showLibraryHelp(context),
          child: Row(
            mainAxisAlignment: MainAxisAlignment.center,
            children: [
              const FigmaGlyph('8-18-imgDocumentActionIcon1', size: 20),
              const SizedBox(width: 12),
              Text(
                'Add or sync document',
                style: designText(
                  context,
                  13,
                  color: Palette.onAction,
                  weight: FontWeight.w600,
                ),
              ),
            ],
          ),
        ),
        if (notes.length > 4 && query.isEmpty && filter == 0)
          TextButton(
            onPressed: () => setState(() => all = !all),
            child: Text(
              all
                  ? 'Show fewer documents'
                  : 'View all ${notes.length} documents',
            ),
          ),
      ],
    );
  }
}

class DocumentCard extends StatelessWidget {
  const DocumentCard({
    super.key,
    required this.note,
    required this.index,
    required this.onTap,
  });
  final StudyNote note;
  final int index;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) {
    final color = note.knowledgeState == 'mastered'
        ? context.colors.teal
        : note.knowledgeState == 'unseen'
        ? context.colors.muted
        : context.colors.purple;
    return Surface(
      onTap: onTap,
      padding: const EdgeInsets.all(14),
      child: ConstrainedBox(
        constraints: const BoxConstraints(minHeight: 78),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Container(
              width: 40,
              height: 40,
              decoration: BoxDecoration(
                color: note.knowledgeState == 'mastered'
                    ? context.colors.teal.withValues(alpha: .12)
                    : context.colors.purpleSoft,
                borderRadius: BorderRadius.circular(12),
              ),
              child: Center(
                child: FigmaGlyph(
                  '8-18-${['imgActionPotentialPulse', 'imgSynapticConnection', 'imgMemoryNetwork', 'imgSensoryPathways'][index % 4]}',
                  size: 28,
                ),
              ),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '${note.title}.md',
                    style: designText(context, 13, weight: FontWeight.w500),
                  ),
                  const SizedBox(height: 8),
                  Wrap(
                    spacing: 12,
                    runSpacing: 6,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 6,
                          vertical: 2,
                        ),
                        decoration: BoxDecoration(
                          color: context.colors.subtle,
                          borderRadius: BorderRadius.circular(4),
                        ),
                        child: Text(
                          note.lifecycle != 'active'
                              ? 'Archived'
                              : !note.enrolled
                              ? 'Paused'
                              : note.knowledgeState == 'mastered'
                              ? 'Mastered'
                              : note.knowledgeState == 'unseen'
                              ? 'Unseen'
                              : 'Learning',
                          style: designText(
                            context,
                            8,
                            color: color,
                            weight: FontWeight.w500,
                          ),
                        ),
                      ),
                      Text(
                        '${note.wordCount ?? '—'} words  ·  ${note.concepts} concepts',
                        style: designText(
                          context,
                          10,
                          color: context.colors.muted,
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class ContentBrowser extends StatefulWidget {
  const ContentBrowser({
    super.key,
    required this.vault,
    required this.repository,
  });
  final Vault vault;
  final LibraryCubit repository;
  @override
  State<ContentBrowser> createState() => _ContentBrowserState();
}

class _ContentBrowserState extends State<ContentBrowser> {
  bool concepts = false;
  String query = '';
  @override
  Widget build(BuildContext context) {
    final q = query.toLowerCase();
    final notes = widget.vault.activeNotes
        .where((n) => '${n.title} ${n.path}'.toLowerCase().contains(q))
        .toList();
    final ideas = widget.repository
        .conceptsFor(widget.vault.id)
        .where(
          (c) =>
              '${c.title} ${c.statement} ${c.source}'.toLowerCase().contains(q),
        )
        .toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        SegmentedButton<bool>(
          segments: const [
            ButtonSegment(
              value: false,
              label: Text('Notes'),
              icon: Icon(Icons.menu_book_outlined, size: 17),
            ),
            ButtonSegment(
              value: true,
              label: Text('Concepts'),
              icon: Icon(Icons.hub_outlined, size: 17),
            ),
          ],
          selected: {concepts},
          showSelectedIcon: false,
          onSelectionChanged: (s) => setState(() => concepts = s.first),
        ),
        const SizedBox(height: 16),
        TextField(
          onChanged: (v) => setState(() => query = v),
          decoration: InputDecoration(
            hintText: concepts ? 'Find an idea or source note' : 'Find a note',
            prefixIcon: const Icon(Icons.search_rounded),
          ),
        ),
        const SizedBox(height: 16),
        Text(
          concepts
              ? 'Key ideas extracted from your notes. Tap one to understand it in context.'
              : '${widget.vault.activeNotes.length} notes from your account. Tap a note to read it.',
          style: context.type.bodySmall,
        ),
        const SizedBox(height: 16),
        if (concepts && ideas.isEmpty || !concepts && notes.isEmpty)
          EmptyState(
            title: query.isNotEmpty
                ? 'Nothing found'
                : concepts
                ? 'Your ideas will appear here'
                : 'Your library is ready for notes',
            message: query.isNotEmpty ? 'Try another title or keyword.' : 'Use the Reka plugin in Obsidian with this Google account. Your notes will appear here automatically.',
            icon: concepts ? Icons.hub_outlined : Icons.menu_book_outlined,
          ),
        if (concepts)
          ...ideas.map(
            (c) => Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: ConceptListTile(
                concept: c,
                onTap: () => openPage(
                  context,
                  ConceptScreen(
                    concept: c,
                    vault: widget.vault,
                    repository: widget.repository,
                  ),
                ),
              ),
            ),
          )
        else
          ...notes.map(
            (n) => Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: NoteListTile(
                note: n,
                onTap: () => openPage(
                  context,
                  NoteScreen(
                    note: n,
                    vault: widget.vault,
                    repository: widget.repository,
                  ),
                ),
              ),
            ),
          ),
      ],
    );
  }
}

class VaultSettingsScreen extends StatefulWidget {
  const VaultSettingsScreen({
    super.key,
    required this.vault,
    required this.repository,
  });
  final Vault vault;
  final LibraryCubit repository;
  @override
  State<VaultSettingsScreen> createState() => _VaultSettingsScreenState();
}

class _VaultSettingsScreenState extends State<VaultSettingsScreen> {
  late final settings = widget.repository.settingsFor(widget.vault.id).copy();
  late double retention = settings.retention;
  bool saving = false;
  String? saveError;
  late double daily = settings.dailyConcepts;
  late String model = settings.model;
  late bool ahead = settings.practiceAhead;
  late String language = settings.language,
      timezone = settings.timezone,
      feedbackMode = settings.feedbackMode,
      fsrsVersion = settings.fsrsVersion;
  late int pacing = settings.newEveryNReviews,
      cooldown = settings.cooldownMinutes,
      relearn = settings.relearnMinutes,
      maxInterval = settings.maxIntervalDays,
      dayStart = settings.dayStartHour;
  late final zoneController = TextEditingController(text: settings.timezone);
  late final paramsController = TextEditingController(
    text: settings.fsrsParams,
  );
  @override
  void dispose() {
    zoneController.dispose();
    paramsController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Learning settings')),
    body: ListView(
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 24),
      children: [
        PageHeading('Set your pace', subtitle: widget.vault.name),
        Surface(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  Expanded(
                    child: Text(
                      'Target recall',
                      style: context.type.titleMedium,
                    ),
                  ),
                  Tag('${retention.round()}%'),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                'Higher recall means more frequent reviews.',
                style: context.type.bodySmall,
              ),
              Slider(
                value: retention,
                min: 70,
                max: 97,
                divisions: 27,
                label: '${retention.round()}%',
                onChanged: (v) => setState(() => retention = v),
              ),
              const Divider(),
              Row(
                children: [
                  Expanded(
                    child: Text(
                      'New concepts per day',
                      style: context.type.titleMedium,
                    ),
                  ),
                  Tag('${daily.round()}'),
                ],
              ),
              const SizedBox(height: 6),
              Text(
                'Balance new ideas with what you already know.',
                style: context.type.bodySmall,
              ),
              Slider(
                value: daily,
                min: 0,
                max: 30,
                divisions: 30,
                onChanged: (v) => setState(() => daily = v),
              ),
            ],
          ),
        ),
        const SectionTitle('Learning model'),
        Surface(
          child: RadioGroup<String>(
            groupValue: model,
            onChanged: (v) => setState(() => model = v!),
            child: Column(
              children: ['Starter', 'Balanced', 'Flagship']
                  .map(
                    (value) => RadioListTile<String>(
                      contentPadding: EdgeInsets.zero,
                      title: Text(value, style: context.type.titleMedium),
                      subtitle: Text(switch (value) {
                        'Starter' => 'Lightweight, everyday review',
                        'Balanced' => 'A balance of depth and speed',
                        _ => 'Deeper, more detailed feedback',
                      }, style: context.type.bodySmall),
                      value: value,
                    ),
                  )
                  .toList(),
            ),
          ),
        ),
        const SizedBox(height: 16),
        Surface(
          padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 8),
          child: SwitchListTile(
            contentPadding: EdgeInsets.zero,
            title: Text('Practice ahead', style: context.type.titleMedium),
            subtitle: Text(
              'Review even when nothing is due.',
              style: context.type.bodySmall,
            ),
            value: ahead,
            onChanged: (v) => setState(() => ahead = v),
          ),
        ),
        const SectionTitle('Study preferences'),
        Surface(
          child: Column(
            children: [
              DropdownButtonFormField<String>(
                initialValue: language,
                decoration: const InputDecoration(labelText: 'Language'),
                items: const [
                  DropdownMenuItem(value: 'auto', child: Text('Automatic')),
                  DropdownMenuItem(value: 'en', child: Text('English')),
                  DropdownMenuItem(value: 'hi', child: Text('Hindi')),
                ],
                onChanged: (v) => setState(() => language = v!),
              ),
              const SizedBox(height: 16),
              DropdownButtonFormField<String>(
                initialValue: feedbackMode,
                decoration: const InputDecoration(
                  labelText: 'Default feedback mode',
                ),
                items: ['deferred', 'confirm', 'immediate']
                    .map(
                      (v) => DropdownMenuItem(
                        value: v,
                        child: Text(v[0].toUpperCase() + v.substring(1)),
                      ),
                    )
                    .toList(),
                onChanged: (v) => setState(() => feedbackMode = v!),
              ),
            ],
          ),
        ),
        const SizedBox(height: 16),
        Surface(
          padding: EdgeInsets.zero,
          child: ExpansionTile(
            shape: const Border(),
            collapsedShape: const Border(),
            title: Text('Advanced settings', style: context.type.titleMedium),
            subtitle: Text(
              'Scheduling and study-day preferences',
              style: context.type.bodySmall,
            ),
            childrenPadding: const EdgeInsets.fromLTRB(18, 4, 18, 18),
            children: [
              _NumberPreference(
                'Introduce a new concept every',
                '$pacing reviews',
                () => setState(() => pacing = (pacing - 1).clamp(1, 20)),
                () => setState(() => pacing = (pacing + 1).clamp(1, 20)),
              ),
              const Divider(),
              _NumberPreference(
                'Concept cooldown',
                '$cooldown min',
                () => setState(() => cooldown = (cooldown - 5).clamp(0, 120)),
                () => setState(() => cooldown = (cooldown + 5).clamp(0, 120)),
              ),
              const Divider(),
              _NumberPreference(
                'Relearning delay',
                '$relearn min',
                () => setState(() => relearn = (relearn - 5).clamp(0, 120)),
                () => setState(() => relearn = (relearn + 5).clamp(0, 120)),
              ),
              const Divider(),
              _NumberPreference(
                'Maximum interval',
                '$maxInterval days',
                () => setState(
                  () => maxInterval = (maxInterval - 30).clamp(1, 3650),
                ),
                () => setState(
                  () => maxInterval = (maxInterval + 30).clamp(1, 3650),
                ),
              ),
              const Divider(),
              _NumberPreference(
                'Study day starts at',
                '${dayStart.toString().padLeft(2, '0')}:00',
                () => setState(() => dayStart = (dayStart - 1).clamp(0, 23)),
                () => setState(() => dayStart = (dayStart + 1).clamp(0, 23)),
              ),
              const SizedBox(height: 18),
              TextField(
                controller: zoneController,
                decoration: const InputDecoration(
                  labelText: 'Timezone',
                  hintText: 'e.g. Asia/Kolkata',
                ),
              ),
              const SizedBox(height: 16),
              DropdownButtonFormField<String>(
                initialValue: fsrsVersion,
                decoration: const InputDecoration(
                  labelText: 'Scheduler version',
                ),
                items: const [
                  DropdownMenuItem(value: 'fsrs6', child: Text('FSRS 6')),
                  DropdownMenuItem(value: 'fsrs5', child: Text('FSRS 5')),
                ],
                onChanged: (v) => setState(() => fsrsVersion = v!),
              ),
              const SizedBox(height: 16),
              TextField(
                controller: paramsController,
                maxLines: 3,
                decoration: const InputDecoration(
                  labelText: 'Custom FSRS parameters',
                  hintText: 'Leave empty for defaults',
                ),
              ),
            ],
          ),
        ),
        const SizedBox(height: 24),
        if (saveError != null)
          Padding(
            padding: const EdgeInsets.only(bottom: 12),
            child: Text(
              saveError!,
              style: TextStyle(color: context.colors.orange),
            ),
          ),
        FilledButton(
          onPressed: saving
              ? null
              : () async {
                  setState(() {
                    saving = true;
                    saveError = null;
                  });
                  settings.language = language;
                  settings.feedbackMode = feedbackMode;
                  settings.timezone = zoneController.text.trim().isEmpty
                      ? 'UTC'
                      : zoneController.text.trim();
                  settings.fsrsVersion = fsrsVersion;
                  settings.fsrsParams = paramsController.text;
                  settings.newEveryNReviews = pacing;
                  settings.cooldownMinutes = cooldown;
                  settings.relearnMinutes = relearn;
                  settings.maxIntervalDays = maxInterval;
                  settings.dayStartHour = dayStart;
                  settings.retention = retention;
                  settings.dailyConcepts = daily;
                  settings.model = model;
                  settings.practiceAhead = ahead;
                  try {
                    await widget.repository.saveSettings(
                      widget.vault.id,
                      settings,
                    );
                    if (context.mounted) Navigator.pop(context);
                  } catch (e) {
                    if (mounted) setState(() => saveError = e.toString());
                  } finally {
                    if (mounted) setState(() => saving = false);
                  }
                },
          child: Text(saving ? 'Saving…' : 'Save preferences'),
        ),
      ],
    ),
  );
}

class _NumberPreference extends StatelessWidget {
  const _NumberPreference(this.label, this.value, this.decrease, this.increase);
  final String label, value;
  final VoidCallback decrease, increase;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text(label, style: context.type.bodySmall),
      const SizedBox(height: 8),
      Row(
        children: [
          Expanded(child: Text(value, style: context.type.titleMedium)),
          IconButton(
            tooltip: 'Decrease $label',
            onPressed: decrease,
            icon: const Icon(Icons.remove_rounded, size: 18),
          ),
          IconButton(
            tooltip: 'Increase $label',
            onPressed: increase,
            icon: const Icon(Icons.add_rounded, size: 18),
          ),
        ],
      ),
    ],
  );
}

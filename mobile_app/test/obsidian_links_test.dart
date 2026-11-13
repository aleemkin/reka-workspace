import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:markdown/markdown.dart' as md;
import 'package:mobile_app/models/study_models.dart';
import 'package:mobile_app/services/obsidian_links.dart';
import 'package:mobile_app/screens/content_screens.dart';

Vault vault(List<StudyNote> notes, {String name = 'Personal & study'}) => Vault(
  id: 'account-vault',
  name: 'Display name',
  obsidianVaultName: name,
  description: '',
  symbol: 'book',
  notes: notes,
  due: 0,
  colorIndex: 0,
);
void main() {
  test('Wiki links preserve aliases and leave literal code unchanged', () {
    final html = md.markdownToHtml(
      '[[Engineering/A & B|Source note]]\n\n'
      '`[[literal]]`\n\n```text\n[[also literal]]\n```',
      inlineSyntaxes: [ObsidianWikiLinkSyntax()],
    );
    expect(html, contains('href="reka-note:Engineering%2FA%20%26%20B"'));
    expect(html, contains('>Source note</a>'));
    expect(html, contains('<code>[[literal]]</code>'));
    expect(html, contains('[[also literal]]'));
    expect('href='.allMatches(html), hasLength(1));
  });
  test(
    'Obsidian URI preserves synced vault names, folders, spaces, and Unicode',
    () {
      const note = StudyNote(
        'A renamed display title',
        '',
        1,
        noteId: 'stable-id',
        sourcePath: 'Engineering/A & B/缓存 strategies.md',
      );
      final uri = ObsidianLinkService().noteUri(vault([note]), note);
      expect(uri.scheme, 'obsidian');
      expect(uri.host, 'open');
      expect(uri.queryParameters, {
        'vault': 'Personal & study',
        'file': 'Engineering/A & B/缓存 strategies.md',
      });
      expect(uri.toString(), contains('%20'));
      expect(uri.toString(), contains('%2F'));
      expect(uri.toString(), contains('%26'));
      expect(uri.toString(), isNot(contains('+')));
    },
  );
  test('Heading destinations are encoded inside the file parameter', () {
    const note = StudyNote(
      'Caching',
      '',
      1,
      sourcePath: 'Engineering/Caching.md',
    );
    final uri = ObsidianLinkService().noteUri(
      vault([note]),
      note,
      heading: 'Cache-aside',
    );
    expect(uri.fragment, isEmpty);
    expect(uri.queryParameters['file'], 'Engineering/Caching.md#Cache-aside');
  });
  test('A concept source ID disambiguates identical note titles', () {
    const first = StudyNote(
      'Overview',
      '',
      1,
      noteId: 'first',
      sourcePath: 'Biology/Overview.md',
    );
    const second = StudyNote(
      'Overview',
      '',
      1,
      noteId: 'second',
      sourcePath: 'Neuro/Overview.md',
    );
    final library = vault([first, second]);
    const idea = StudyConcept(
      'A fact',
      'A statement',
      'Overview',
      sourceNoteId: 'second',
    );
    final source = idea.sourceIn(library)!;
    expect(source.id, 'second');
    expect(
      ObsidianLinkService().noteUri(library, source).queryParameters['file'],
      'Neuro/Overview.md',
    );
    const ambiguous = StudyConcept('A fact', 'A statement', 'Overview');
    expect(ambiguous.sourceIn(library), isNull);
  });
  test(
    'Related note links resolve relative paths within the current folder',
    () {
      const current = StudyNote(
        'Caching',
        '',
        1,
        noteId: 'a',
        sourcePath: 'Engineering/Caching.md',
      );
      const target = StudyNote(
        'Replication',
        '',
        1,
        noteId: 'b',
        sourcePath: 'Engineering/Replication.md',
      );
      const other = StudyNote(
        'Replication',
        '',
        1,
        noteId: 'c',
        sourcePath: 'Biology/Replication.md',
      );
      final library = vault([current, target, other]);
      expect(resolveSourceNote(library, current, 'Replication.md')?.id, 'b');
      expect(
        resolveSourceNote(library, current, 'Biology/Replication')?.id,
        'c',
      );
    },
  );
  test('Unavailable Android handlers do not throw through the UI', () async {
    const note = StudyNote('Caching', '', 1);
    final service = ObsidianLinkService(
      launcher: (_) async =>
          throw PlatformException(code: 'ACTIVITY_NOT_FOUND'),
    );
    expect(await service.openNote(vault([note]), note), isFalse);
  });
}

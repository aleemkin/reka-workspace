import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import '../models/study_models.dart';
import '../theme/app_theme.dart';

/// Synced account metadata identifies the original; no local vault scanning is needed.
class ObsidianLinkService {
  ObsidianLinkService({Future<bool> Function(Uri uri)? launcher})
    : _launcher = launcher ?? _launch;
  final Future<bool> Function(Uri uri) _launcher;
  static Future<bool> _launch(Uri uri) =>
      launchUrl(uri, mode: LaunchMode.externalApplication);
  Uri noteUri(Vault vault, StudyNote note, {String? heading}) {
    final file = heading == null || heading.isEmpty
        ? note.path
        : '${note.path}#$heading';
    // Uri.encodeComponent gives %20 rather than form-encoded '+' for custom schemes.
    final params = {'vault': vault.obsidianVaultName, 'file': file};
    return Uri.parse(
      'obsidian://open?${params.entries.map((e) => '${Uri.encodeComponent(e.key)}=${Uri.encodeComponent(e.value)}').join('&')}',
    );
  }

  Future<bool> openNote(Vault vault, StudyNote note, {String? heading}) async {
    try {
      return await _launcher(noteUri(vault, note, heading: heading));
    } on PlatformException {
      return false;
    } on MissingPluginException {
      return false;
    }
  }

  Future<bool> openExternal(Uri uri) async {
    if (uri.scheme != 'https' && uri.scheme != 'http') return false;
    try {
      return await _launcher(uri);
    } on PlatformException {
      return false;
    } on MissingPluginException {
      return false;
    }
  }
}

class ObsidianLinks extends InheritedWidget {
  const ObsidianLinks({super.key, required this.service, required super.child});
  final ObsidianLinkService service;
  static ObsidianLinkService of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<ObsidianLinks>()!.service;
  @override
  bool updateShouldNotify(ObsidianLinks oldWidget) =>
      oldWidget.service != service;
}

Future<void> openInObsidian(
  BuildContext context,
  Vault vault,
  StudyNote note, {
  String? heading,
}) async {
  final service = ObsidianLinks.of(context);
  final opened = await service.openNote(vault, note, heading: heading);
  if (opened || !context.mounted) return;
  await showDialog<void>(
    context: context,
    builder: (context) => AlertDialog(
      title: const Text('Keep reading here'),
      content: Text(
        'Obsidian could not be opened. To open the original, install Obsidian and make “${vault.obsidianVaultName}” available on this device. You can continue in Reka without losing your place.',
      ),
      actions: [
        TextButton(
          onPressed: () async {
            await Clipboard.setData(
              ClipboardData(
                text: service.noteUri(vault, note, heading: heading).toString(),
              ),
            );
            if (context.mounted) Navigator.pop(context);
          },
          child: const Text('Copy note link'),
        ),
        FilledButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Continue reading'),
        ),
      ],
    ),
  );
}

class OpenInObsidianButton extends StatelessWidget {
  const OpenInObsidianButton({
    super.key,
    required this.vault,
    required this.note,
  });
  final Vault vault;
  final StudyNote note;
  @override
  Widget build(BuildContext context) => OutlinedButton.icon(
    onPressed: () => openInObsidian(context, vault, note),
    icon: const Icon(Icons.open_in_new_rounded, size: 16),
    label: const Text('Open in Obsidian'),
  );
}

void showLibraryHelp(BuildContext context) => showModalBottomSheet<void>(
  context: context,
  isScrollControlled: true,
  builder: (context) => SafeArea(
    child: SingleChildScrollView(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text('Your notes, connected', style: context.type.headlineMedium),
            const SizedBox(height: 20),
            _HelpStep(
              Icons.account_circle_outlined,
              'One Google account',
              'Your library and learning progress belong to your account.',
            ),
            _HelpStep(
              Icons.description_outlined,
              'Keep writing in Obsidian',
              'The separate Reka Obsidian plugin sends your notes and vault details. There’s nothing to push or sync in this app.',
            ),
            _HelpStep(
              Icons.mic_none_rounded,
              'Read and practice in Reka',
              'Read your content, explore its concepts, and answer spoken questions.',
            ),
            _HelpStep(
              Icons.open_in_new_rounded,
              'Return to the original',
              'Open any source file in Obsidian when its vault is available on this device.',
            ),
            const SizedBox(height: 8),
            SizedBox(
              width: double.infinity,
              child: FilledButton(
                onPressed: () => Navigator.pop(context),
                child: const Text('Got it'),
              ),
            ),
          ],
        ),
      ),
    ),
  ),
);

class _HelpStep extends StatelessWidget {
  const _HelpStep(this.icon, this.title, this.body);
  final IconData icon;
  final String title, body;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 20),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Icon(icon, color: context.colors.purple, size: 21),
        const SizedBox(width: 14),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: context.type.titleMedium),
              const SizedBox(height: 5),
              Text(body, style: context.type.bodySmall),
            ],
          ),
        ),
      ],
    ),
  );
}

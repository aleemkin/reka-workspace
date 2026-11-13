import 'package:flutter/material.dart';

import '../models/study_models.dart';
import '../theme/app_theme.dart';

class Surface extends StatelessWidget {
  const Surface({
    super.key,
    required this.child,
    this.color,
    this.padding = const EdgeInsets.all(18),
    this.onTap,
    this.border = false,
    this.radius = 18,
  });
  final Widget child;
  final Color? color;
  final EdgeInsetsGeometry padding;
  final VoidCallback? onTap;
  final bool border;
  final double radius;
  @override
  Widget build(BuildContext context) => Material(
    color: color ?? context.colors.surface,
    shape: RoundedRectangleBorder(
      borderRadius: BorderRadius.circular(radius),
      side: BorderSide(
        color: border ? context.colors.line : Colors.transparent,
      ),
    ),
    clipBehavior: Clip.antiAlias,
    child: InkWell(
      onTap: onTap,
      child: Padding(padding: padding, child: child),
    ),
  );
}

class PageHeading extends StatelessWidget {
  const PageHeading(this.title, {super.key, this.subtitle, this.trailing});
  final String title;
  final String? subtitle;
  final Widget? trailing;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(bottom: 24),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.center,
      children: [
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: context.type.headlineLarge),
              if (subtitle != null) ...[
                const SizedBox(height: 6),
                Text(subtitle!, style: context.type.bodySmall),
              ],
            ],
          ),
        ),
        if (trailing != null) ...[const SizedBox(width: 16), trailing!],
      ],
    ),
  );
}

class SectionTitle extends StatelessWidget {
  const SectionTitle(this.title, {super.key, this.action, this.onAction});
  final String title;
  final String? action;
  final VoidCallback? onAction;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 24, bottom: 12),
    child: Row(
      children: [
        Expanded(child: Text(title, style: context.type.titleLarge)),
        if (action != null)
          TextButton(onPressed: onAction, child: Text(action!)),
      ],
    ),
  );
}

class Tag extends StatelessWidget {
  const Tag(this.text, {super.key, this.color, this.background, this.icon});
  final String text;
  final Color? color, background;
  final IconData? icon;
  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
    decoration: BoxDecoration(
      color: background ?? context.colors.accentSoft,
      borderRadius: BorderRadius.circular(7),
    ),
    child: Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        if (icon != null) ...[
          Icon(icon, size: 13, color: color ?? context.colors.accent),
          const SizedBox(width: 5),
        ],
        Flexible(
          child: Text(
            text,
            style: TextStyle(
              fontSize: 10,
              fontWeight: FontWeight.w600,
              color: color ?? context.colors.accent,
            ),
          ),
        ),
      ],
    ),
  );
}

IconData vaultIcon(Vault vault) => switch (vault.symbol) {
  'layers' => Icons.layers_outlined,
  'psychology' => Icons.psychology_outlined,
  'lightbulb' => Icons.lightbulb_outline_rounded,
  _ => Icons.menu_book_outlined,
};

class VaultGlyph extends StatelessWidget {
  const VaultGlyph(this.vault, {super.key, this.size = 44});
  final Vault vault;
  final double size;
  @override
  Widget build(BuildContext context) => Container(
    width: size,
    height: size,
    decoration: BoxDecoration(
      color: context.colors.vaultTint(vault.colorIndex),
      borderRadius: BorderRadius.circular(13),
    ),
    child: Icon(
      vaultIcon(vault),
      color: context.colors.vaultAccent(vault.colorIndex),
      size: size * .48,
    ),
  );
}

class VaultTile extends StatelessWidget {
  const VaultTile({
    super.key,
    required this.vault,
    required this.onTap,
    this.compact = false,
  });
  final Vault vault;
  final VoidCallback onTap;
  final bool compact;
  @override
  Widget build(BuildContext context) => Surface(
    onTap: onTap,
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Row(
          children: [
            VaultGlyph(vault),
            const SizedBox(width: 12),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(vault.name, style: context.type.titleMedium),
                  const SizedBox(height: 4),
                  Text(
                    vault.libraryLoaded
                        ? '${vault.notes.length} notes · ${vault.concepts} concepts'
                        : 'Select to open your library',
                    style: context.type.bodySmall,
                  ),
                ],
              ),
            ),
            const SizedBox(width: 8),
            if (compact)
              Icon(
                Icons.arrow_forward_rounded,
                size: 18,
                color: context.colors.muted,
              )
            else
              Tag(
                '${vault.due} due',
                color: context.colors.vaultAccent(vault.colorIndex),
                background: context.colors.vaultTint(vault.colorIndex),
              ),
          ],
        ),
        if (!compact) ...[
          const SizedBox(height: 16),
          Text(vault.description, style: context.type.bodySmall),
          const Divider(height: 28),
          Row(
            children: [
              Icon(
                Icons.cloud_done_outlined,
                size: 14,
                color: context.colors.muted,
              ),
              const SizedBox(width: 6),
              Expanded(
                child: Text('From your account', style: context.type.bodySmall),
              ),
              Text(
                'Open vault',
                style: TextStyle(
                  color: context.colors.accent,
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                ),
              ),
              const SizedBox(width: 6),
              Icon(
                Icons.arrow_forward_rounded,
                size: 16,
                color: context.colors.accent,
              ),
            ],
          ),
        ],
      ],
    ),
  );
}

class Metric extends StatelessWidget {
  const Metric(this.value, this.label, {super.key, this.icon, this.color});
  final String value, label;
  final IconData? icon;
  final Color? color;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      if (icon != null) ...[
        Icon(icon, color: color ?? context.colors.accent, size: 19),
        const SizedBox(height: 12),
      ],
      Text(
        value,
        style: context.type.headlineMedium?.copyWith(
          color: color,
          fontSize: 27,
        ),
      ),
      const SizedBox(height: 4),
      Text(label, style: context.type.bodySmall),
    ],
  );
}

class EmptyState extends StatelessWidget {
  const EmptyState({
    super.key,
    required this.title,
    required this.message,
    this.icon = Icons.search_rounded,
  });
  final String title, message;
  final IconData icon;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 36, horizontal: 12),
    child: Column(
      children: [
        Container(
          padding: const EdgeInsets.all(18),
          decoration: BoxDecoration(
            color: context.colors.subtle,
            shape: BoxShape.circle,
          ),
          child: Icon(icon, size: 28, color: context.colors.muted),
        ),
        const SizedBox(height: 18),
        Text(
          title,
          style: context.type.titleLarge,
          textAlign: TextAlign.center,
        ),
        const SizedBox(height: 8),
        Text(
          message,
          textAlign: TextAlign.center,
          style: context.type.bodySmall,
        ),
      ],
    ),
  );
}

void message(BuildContext context, String text) =>
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
Future<T?> openPage<T>(BuildContext context, Widget page) =>
    Navigator.of(context).push<T>(MaterialPageRoute(builder: (_) => page));

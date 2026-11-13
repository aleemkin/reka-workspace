import 'package:flutter/material.dart';
import 'package:flutter_svg/flutter_svg.dart';

import '../theme/app_theme.dart';

/// Original Figma SVGs, stored locally with their original root dimensions.
class FigmaGlyph extends StatelessWidget {
  const FigmaGlyph(this.asset, {super.key, this.size = 22, this.color});
  final String asset;
  final double size;
  final Color? color;
  @override
  Widget build(BuildContext context) => SizedBox(
    width: size,
    height: size,
    child: Center(
      child: SvgPicture.asset(
        'assets/figma/$asset.svg',
        colorFilter: color == null
            ? null
            : ColorFilter.mode(color!, BlendMode.srcIn),
      ),
    ),
  );
}

TextStyle designText(
  BuildContext context,
  double size, {
  Color? color,
  FontWeight weight = FontWeight.w400,
  double height = 1.45,
}) => TextStyle(
  fontFamily: 'Inter',
  fontSize: size,
  fontWeight: weight,
  color: color ?? context.colors.text,
  height: height,
);

class Eyebrow extends StatelessWidget {
  const Eyebrow(this.text, {super.key, this.color});
  final String text;
  final Color? color;
  @override
  Widget build(BuildContext context) => Text(
    text,
    style: designText(
      context,
      10,
      color: color ?? context.colors.purple,
      weight: FontWeight.w600,
    ),
  );
}

class DesignHeading extends StatelessWidget {
  const DesignHeading({
    super.key,
    required this.eyebrow,
    required this.title,
    this.subtitle,
    this.trailing,
  });
  final String eyebrow, title;
  final String? subtitle;
  final Widget? trailing;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Eyebrow(eyebrow),
      const SizedBox(height: 16),
      Row(
        children: [
          Expanded(
            child: Text(
              title,
              style: designText(context, 32, weight: FontWeight.w600),
            ),
          ),
          ?trailing,
        ],
      ),
      if (subtitle != null) ...[
        const SizedBox(height: 12),
        Text(
          subtitle!,
          style: designText(context, 13, color: context.colors.muted),
        ),
      ],
    ],
  );
}

class PillTabs extends StatelessWidget {
  const PillTabs({
    super.key,
    required this.labels,
    required this.selected,
    required this.onChanged,
  });
  final List<String> labels;
  final int selected;
  final ValueChanged<int> onChanged;
  @override
  Widget build(BuildContext context) => Container(
    padding: const EdgeInsets.all(4),
    decoration: BoxDecoration(
      color: context.colors.surface,
      borderRadius: BorderRadius.circular(12),
    ),
    child: Row(
      children: List.generate(
        labels.length,
        (i) => Expanded(
          child: Semantics(
            selected: i == selected,
            child: InkWell(
              onTap: () => onChanged(i),
              borderRadius: BorderRadius.circular(8),
              child: Container(
                padding: const EdgeInsets.symmetric(
                  vertical: 10,
                  horizontal: 3,
                ),
                decoration: BoxDecoration(
                  color: i == selected
                      ? context.colors.purpleSoft
                      : Colors.transparent,
                  borderRadius: BorderRadius.circular(8),
                ),
                child: Text(
                  labels[i],
                  textAlign: TextAlign.center,
                  style: designText(
                    context,
                    11,
                    color: i == selected
                        ? context.colors.purple
                        : context.colors.muted,
                    weight: i == selected ? FontWeight.w600 : FontWeight.w400,
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    ),
  );
}

class QuietPill extends StatelessWidget {
  const QuietPill(this.label, {super.key, required this.onTap});
  final String label;
  final VoidCallback onTap;
  @override
  Widget build(BuildContext context) => TextButton(
    onPressed: onTap,
    style: TextButton.styleFrom(
      backgroundColor: context.colors.surface,
      padding: const EdgeInsets.symmetric(horizontal: 14),
      minimumSize: const Size(92, 36),
      foregroundColor: context.colors.muted,
    ),
    child: Text(label, style: const TextStyle(fontSize: 11)),
  );
}

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// Colors with a fixed meaning in the brand illustration and practice banner.
abstract final class Palette {
  static const hero = Color(0xFF141820);
  static const action = Color(0xFFB3A0FF);
  static const onAction = Color(0xFF1C1729);
}

@immutable
class AppColors extends ThemeExtension<AppColors> {
  const AppColors({
    required this.background,
    required this.surface,
    required this.subtle,
    required this.text,
    required this.muted,
    required this.line,
    required this.accent,
    required this.accentSoft,
    required this.orange,
    required this.orangeSoft,
    required this.purple,
    required this.purpleSoft,
  });
  final Color background,
      surface,
      subtle,
      text,
      muted,
      line,
      accent,
      accentSoft;
  final Color orange, orangeSoft, purple, purpleSoft;
  static const light = AppColors(
    background: Color(0xFFF7F8FC),
    surface: Colors.white,
    subtle: Color(0xFFEEEAF6),
    text: Color(0xFF202330),
    muted: Color(0xFF646E80),
    line: Color(0xFFE0E3EC),
    accent: Color(0xFF6F54BC),
    accentSoft: Color(0xFFEEE8FC),
    orange: Color(0xFF9E5529),
    orangeSoft: Color(0xFFFFEFE3),
    purple: Color(0xFF6F54BC),
    purpleSoft: Color(0xFFEEE8FC),
  );
  static const dark = AppColors(
    background: Color(0xFF0B0D11),
    surface: Color(0xFF141820),
    subtle: Color(0xFF202432),
    text: Color(0xFFF1F3F8),
    muted: Color(0xFF959EB0),
    line: Color(0xFF252B39),
    accent: Color(0xFFB3A0FF),
    accentSoft: Color(0xFF242036),
    orange: Color(0xFFF3B58D),
    orangeSoft: Color(0xFF211C1B),
    purple: Color(0xFFB3A0FF),
    purpleSoft: Color(0xFF201C30),
  );
  Color get teal => background == light.background
      ? const Color(0xFF147D75)
      : const Color(0xFF86DCC0);
  Color vaultAccent(int i) => [purple, teal, orange][i % 3];
  Color vaultTint(int i) => [purpleSoft, subtle, orangeSoft][i % 3];
  @override
  AppColors copyWith() => this;
  @override
  AppColors lerp(covariant AppColors? other, double t) {
    if (other == null) return this;
    Color mix(Color a, Color b) => Color.lerp(a, b, t)!;
    return AppColors(
      background: mix(background, other.background),
      surface: mix(surface, other.surface),
      subtle: mix(subtle, other.subtle),
      text: mix(text, other.text),
      muted: mix(muted, other.muted),
      line: mix(line, other.line),
      accent: mix(accent, other.accent),
      accentSoft: mix(accentSoft, other.accentSoft),
      orange: mix(orange, other.orange),
      orangeSoft: mix(orangeSoft, other.orangeSoft),
      purple: mix(purple, other.purple),
      purpleSoft: mix(purpleSoft, other.purpleSoft),
    );
  }
}

extension DesignContext on BuildContext {
  AppColors get colors => Theme.of(this).extension<AppColors>()!;
  TextTheme get type => Theme.of(this).textTheme;
  bool get isDark => Theme.of(this).brightness == Brightness.dark;
}

abstract final class AppTheme {
  static ThemeData get light => _build(Brightness.light);
  static ThemeData get dark => _build(Brightness.dark);
  static ThemeData _build(Brightness brightness) {
    final c = brightness == Brightness.dark ? AppColors.dark : AppColors.light;
    final scheme =
        ColorScheme.fromSeed(
          seedColor: const Color(0xFF6F54BC),
          brightness: brightness,
        ).copyWith(
          primary: c.accent,
          onPrimary: brightness == Brightness.dark
              ? Palette.onAction
              : Colors.white,
          surface: c.surface,
          onSurface: c.text,
          onSurfaceVariant: c.muted,
          outline: c.line,
          outlineVariant: c.line,
          primaryContainer: c.accentSoft,
          onPrimaryContainer: c.accent,
          surfaceContainerHighest: c.subtle,
        );
    final base = ThemeData(
      useMaterial3: true,
      fontFamily: 'Inter',
      brightness: brightness,
      colorScheme: scheme,
    );
    TextStyle style(
      double size,
      FontWeight weight, {
      double height = 1.35,
      double spacing = 0,
      Color? color,
    }) => TextStyle(
      fontFamily: 'Inter',
      fontSize: size,
      fontWeight: weight,
      height: height,
      letterSpacing: spacing,
      color: color ?? c.text,
    );
    return base.copyWith(
      extensions: [c],
      scaffoldBackgroundColor: c.background,
      textTheme: base.textTheme.copyWith(
        headlineLarge: style(32, FontWeight.w600, spacing: -.9, height: 1.2),
        headlineMedium: style(25, FontWeight.w600, spacing: -.6, height: 1.3),
        titleLarge: style(17, FontWeight.w600, spacing: -.3),
        titleMedium: style(15, FontWeight.w600, spacing: -.15),
        bodyLarge: style(15, FontWeight.w400, height: 1.65),
        bodyMedium: style(14, FontWeight.w400, height: 1.5),
        bodySmall: style(12, FontWeight.w400, color: c.muted, height: 1.5),
        labelLarge: style(13, FontWeight.w600),
      ),
      iconTheme: IconThemeData(color: c.text, size: 22),
      appBarTheme: AppBarTheme(
        backgroundColor: c.background,
        foregroundColor: c.text,
        titleTextStyle: style(17, FontWeight.w600),
        scrolledUnderElevation: 0,
        centerTitle: false,
        systemOverlayStyle: SystemUiOverlayStyle(
          statusBarColor: Colors.transparent,
          statusBarIconBrightness: brightness == Brightness.dark
              ? Brightness.light
              : Brightness.dark,
          systemNavigationBarColor: c.background,
          systemNavigationBarIconBrightness: brightness == Brightness.dark
              ? Brightness.light
              : Brightness.dark,
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          backgroundColor: Palette.action,
          foregroundColor: Palette.onAction,
          minimumSize: const Size(48, 48),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(14),
          ),
          textStyle: style(14, FontWeight.w600),
          padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 14),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: c.text,
          minimumSize: const Size(48, 50),
          side: BorderSide(color: c.line),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(14),
          ),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(textStyle: style(13, FontWeight.w600)),
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: c.surface,
        hintStyle: style(14, FontWeight.w400, color: c.muted),
        prefixIconColor: c.muted,
        contentPadding: const EdgeInsets.symmetric(
          horizontal: 16,
          vertical: 16,
        ),
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(14),
          borderSide: BorderSide(color: c.line),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(14),
          borderSide: BorderSide(color: c.line),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(14),
          borderSide: BorderSide(color: c.accent, width: 1.5),
        ),
      ),
      chipTheme: base.chipTheme.copyWith(
        backgroundColor: c.surface,
        selectedColor: c.accentSoft,
        checkmarkColor: c.accent,
        side: BorderSide(color: c.line),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(10)),
        labelStyle: style(12, FontWeight.w500),
      ),
      navigationBarTheme: NavigationBarThemeData(
        backgroundColor: c.background,
        indicatorColor: Colors.transparent,
        indicatorShape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(12),
        ),
        labelTextStyle: WidgetStateProperty.resolveWith(
          (states) => style(
            11,
            states.contains(WidgetState.selected)
                ? FontWeight.w600
                : FontWeight.w500,
            color: states.contains(WidgetState.selected) ? c.text : c.muted,
          ),
        ),
        iconTheme: WidgetStateProperty.resolveWith(
          (states) => IconThemeData(
            size: 23,
            color: states.contains(WidgetState.selected) ? c.accent : c.muted,
          ),
        ),
      ),
      dividerTheme: DividerThemeData(color: c.line, space: 24, thickness: 1),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: c.surface,
        surfaceTintColor: Colors.transparent,
        showDragHandle: true,
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: c.surface,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(22)),
      ),
      snackBarTheme: SnackBarThemeData(
        backgroundColor: c.text,
        contentTextStyle: TextStyle(color: c.background, fontFamily: 'Inter'),
        behavior: SnackBarBehavior.floating,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(14)),
      ),
    );
  }
}

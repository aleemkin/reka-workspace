import 'package:flutter/material.dart';

class AppearanceController extends ValueNotifier<ThemeMode> {
  AppearanceController([super.value = ThemeMode.system]);
  void setMode(ThemeMode mode) => value = mode;
}

class Appearance extends InheritedNotifier<AppearanceController> {
  const Appearance({
    super.key,
    required AppearanceController controller,
    required super.child,
  }) : super(notifier: controller);
  static AppearanceController of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<Appearance>()!.notifier!;
}

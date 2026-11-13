import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'data/api_client.dart';
import 'data/auth_repository.dart';
import 'data/session_store.dart';
import 'data/study_repository.dart';
import 'state/auth_cubit.dart';
import 'state/library_cubit.dart';
import 'state/billing_cubit.dart';
import 'screens/main_shell.dart';
import 'screens/sign_in_screen.dart';
import 'theme/app_theme.dart';
import 'theme/appearance.dart';
import 'services/obsidian_links.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  LicenseRegistry.addLicense(() async* {
    yield LicenseEntryWithLineBreaks([
      'Inter',
    ], await rootBundle.loadString('assets/fonts/Inter-LICENSE.txt'));
    yield LicenseEntryWithLineBreaks([
      'Source Code Pro',
    ], await rootBundle.loadString('assets/fonts/SourceCodePro-LICENSE.txt'));
  });
  runApp(const RekaMobileApp());
}

class RekaMobileApp extends StatefulWidget {
  const RekaMobileApp({
    super.key,
    this.api,
    this.sessionStore,
    this.browserLogin,
    this.obsidianLinks,
    this.initialThemeMode = ThemeMode.dark,
    this.persistAppearance = true,
    this.checkoutGateway,
  });
  final ApiClient? api;
  final SessionStore? sessionStore;
  final BrowserLogin? browserLogin;
  final ObsidianLinkService? obsidianLinks;
  final ThemeMode initialThemeMode;
  final bool persistAppearance;
  final CheckoutGateway? checkoutGateway;
  @override
  State<RekaMobileApp> createState() => _RekaMobileAppState();
}

class _RekaMobileAppState extends State<RekaMobileApp> {
  late final api = widget.api ?? ApiClient();
  late final store = widget.sessionStore ?? const SecureSessionStore();
  late final auth = AuthCubit(
    AuthRepository(api, store, browser: widget.browserLogin),
  );
  late final appearance = AppearanceController(widget.initialThemeMode);
  late final links = widget.obsidianLinks ?? ObsidianLinkService();
  late final _prefs = SharedPreferencesAsync();
  @override
  void initState() {
    super.initState();
    unawaited(auth.restore());
    if (widget.persistAppearance) unawaited(_loadTheme());
    appearance.addListener(_persistTheme);
  }

  Future<void> _loadTheme() async {
    try {
      final name = await _prefs.getString('appearance');
      if (mounted && name != null) {
        appearance.setMode(
          ThemeMode.values.firstWhere(
            (m) => m.name == name,
            orElse: () => ThemeMode.dark,
          ),
        );
      }
    } catch (_) {
      /* A preference failure does not prevent sign-in. */
    }
  }

  void _persistTheme() {
    if (widget.persistAppearance) {
      unawaited(
        _prefs
            .setString('appearance', appearance.value.name)
            .catchError((_) {}),
      );
    }
  }

  @override
  void dispose() {
    appearance.removeListener(_persistTheme);
    appearance.dispose();
    unawaited(auth.close());
    api.close();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => ObsidianLinks(
    service: links,
    child: Appearance(
      controller: appearance,
      child: BlocProvider.value(
        value: auth,
        child: ValueListenableBuilder<ThemeMode>(
          valueListenable: appearance,
          builder: (context, mode, _) => BlocBuilder<AuthCubit, AuthState>(
            builder: (context, state) => MaterialApp(
              key: ValueKey(
                state.phase == AuthPhase.signedIn ? state.user!.id : 'guest',
              ),
              title: 'Reka',
              debugShowCheckedModeBanner: false,
              theme: AppTheme.light,
              darkTheme: AppTheme.dark,
              themeMode: mode,
              themeAnimationDuration: const Duration(milliseconds: 200),
              builder: (context, child) =>
                  AnnotatedRegion<SystemUiOverlayStyle>(
                    value: SystemUiOverlayStyle(
                      statusBarColor: Colors.transparent,
                      statusBarIconBrightness: context.isDark
                          ? Brightness.light
                          : Brightness.dark,
                      systemNavigationBarColor: context.colors.background,
                      systemNavigationBarIconBrightness: context.isDark
                          ? Brightness.light
                          : Brightness.dark,
                    ),
                    child: child!,
                  ),
              home: state.phase == AuthPhase.signedIn
                  ? MultiBlocProvider(
                      providers: [
                        BlocProvider(
                          create: (_) => LibraryCubit(
                            StudyRepository(api),
                            store,
                            state.user!,
                          )..initialize(),
                        ),
                        BlocProvider(
                          create: (_) => BillingCubit(
                            api,
                            store,
                            state.user!,
                            gateway: widget.checkoutGateway,
                          ),
                        ),
                      ],
                      child: const _SignedInApp(),
                    )
                  : SignInScreen(state: state),
            ),
          ),
        ),
      ),
    ),
  );
}

class _SignedInApp extends StatefulWidget {
  const _SignedInApp();
  @override
  State<_SignedInApp> createState() => _SignedInAppState();
}

class _SignedInAppState extends State<_SignedInApp>
    with WidgetsBindingObserver {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final library = context.read<LibraryCubit>();
    if (state == AppLifecycleState.resumed) {
      library.resume();
      unawaited(library.refresh());
    } else if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.detached) {
      library.pause();
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) =>
      MainShell(repository: context.read<LibraryCubit>());
}

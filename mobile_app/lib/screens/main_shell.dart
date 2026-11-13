import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter/material.dart';

import '../state/library_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/figma_ui.dart';
import '../widgets/common.dart';
import 'today_screen.dart';
import 'vault_screens.dart';
import 'progress_screen.dart';
import 'account_screen.dart';
import 'getting_started_screen.dart';

class MainShell extends StatefulWidget {
  const MainShell({super.key, required this.repository});
  final LibraryCubit repository;
  @override
  State<MainShell> createState() => _MainShellState();
}

class _MainShellState extends State<MainShell> {
  int index = 0;
  @override
  Widget build(BuildContext context) => BlocBuilder<LibraryCubit, LibraryState>(
    bloc: widget.repository,
    builder: (context, state) => Scaffold(
      body: SafeArea(
        bottom: false,
        child: Column(
          children: [
            if (state.error != null && state.phase == LibraryPhase.ready)
              MaterialBanner(
                content: Text(state.error!),
                actions: [
                  TextButton(
                    onPressed: () => widget.repository.refresh(),
                    child: const Text('Retry'),
                  ),
                ],
              ),
            Expanded(child: _body(context, state)),
          ],
        ),
      ),
      bottomNavigationBar: DecoratedBox(
        decoration: BoxDecoration(
          border: Border(top: BorderSide(color: context.colors.line)),
        ),
        child: NavigationBar(
          selectedIndex: index,
          onDestinationSelected: (value) => setState(() => index = value),
          height: 72,
          destinations: [
            for (final item in [
              ('Today', 'imgTodayIcon'),
              ('Vaults', 'imgVaultIcon'),
              ('Analytics', 'imgChartIcon'),
              ('Account', 'imgUserIcon'),
            ])
              NavigationDestination(
                icon: FigmaGlyph(
                  '8-2-${item.$2}',
                  color: context.isDark ? null : context.colors.muted,
                ),
                selectedIcon: Container(
                  width: 44,
                  height: 33,
                  decoration: BoxDecoration(
                    color: context.colors.accentSoft,
                    borderRadius: BorderRadius.circular(12),
                  ),
                  child: FigmaGlyph(
                    '${['8-2', '8-18', '8-26', '8-30'][['Today', 'Vaults', 'Analytics', 'Account'].indexOf(item.$1)]}-${item.$2}',
                    color: context.isDark ? null : context.colors.purple,
                  ),
                ),
                label: item.$1,
              ),
          ],
        ),
      ),
    ),
  );
  Widget _body(BuildContext context, LibraryState state) {
    if (index == 3) return AccountScreen(repository: widget.repository);
    if (state.phase == LibraryPhase.loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (state.phase == LibraryPhase.empty) {
      return GettingStartedScreen(
        repository: widget.repository,
        onAccount: () => setState(() => index = 3),
      );
    }
    if (state.phase == LibraryPhase.failed) {
      return ListView(
        padding: const EdgeInsets.all(24),
        children: [
          const SizedBox(height: 40),
          const PageHeading('Couldn’t open your library'),
          Text(state.error ?? 'Please try again.'),
          const SizedBox(height: 20),
          FilledButton(
            onPressed: () => widget.repository.refresh(),
            child: const Text('Try again'),
          ),
        ],
      );
    }
    return RefreshIndicator(
      onRefresh: () => widget.repository.refresh(),
      child: IndexedStack(
        index: index,
        children: [
          TodayScreen(
            repository: widget.repository,
            onVaults: () => setState(() => index = 1),
            onProgress: () => setState(() => index = 2),
            onAccount: () => setState(() => index = 3),
          ),
          VaultsScreen(repository: widget.repository),
          ProgressScreen(repository: widget.repository),
        ],
      ),
    );
  }
}

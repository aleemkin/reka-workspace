import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../state/auth_cubit.dart';
import '../theme/app_theme.dart';
import '../widgets/common.dart';
import '../widgets/figma_ui.dart';

class SignInScreen extends StatelessWidget {
  const SignInScreen({super.key, required this.state});
  final AuthState state;
  @override
  Widget build(BuildContext context) {
    final loading =
        state.phase == AuthPhase.loading || state.phase == AuthPhase.signingIn;
    return Scaffold(
      body: SafeArea(
        child: LayoutBuilder(
          builder: (context, box) => SingleChildScrollView(
            child: ConstrainedBox(
              constraints: BoxConstraints(minHeight: box.maxHeight),
              child: Padding(
                padding: const EdgeInsets.all(28),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  mainAxisAlignment: MainAxisAlignment.center,
                  children: [
                    Text(
                      'reka',
                      style: designText(context, 28, weight: FontWeight.w600),
                    ),
                    const SizedBox(height: 64),
                    Text(
                      'Make it stick.',
                      style: designText(context, 40, weight: FontWeight.w600),
                    ),
                    const SizedBox(height: 16),
                    Text(
                      'Your notes. Your voice.\nA lasting connection.',
                      style: designText(
                        context,
                        20,
                        color: context.colors.muted,
                      ),
                    ),
                    const SizedBox(height: 32),
                    Surface(
                      color: context.colors.purpleSoft,
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          const Eyebrow('CONNECTED TO YOUR KNOWLEDGE'),
                          const SizedBox(height: 14),
                          Text(
                            'Keep writing in Obsidian. Read, recall, and build understanding here.',
                            style: context.type.bodyLarge,
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: 40),
                    if (state.error != null) ...[
                      Text(
                        state.error!,
                        style: TextStyle(color: context.colors.orange),
                      ),
                      const SizedBox(height: 16),
                    ],
                    FilledButton.icon(
                      onPressed: loading
                          ? null
                          : state.phase == AuthPhase.unavailable
                          ? () => context.read<AuthCubit>().restore()
                          : () => context.read<AuthCubit>().signIn(),
                      icon: loading
                          ? const SizedBox(
                              width: 18,
                              height: 18,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.login_rounded, size: 20),
                      label: Text(
                        state.phase == AuthPhase.loading
                            ? 'Restoring your session…'
                            : state.phase == AuthPhase.signingIn
                            ? 'Opening Google…'
                            : state.phase == AuthPhase.unavailable
                            ? 'Try again'
                            : 'Continue with Google',
                      ),
                    ),
                    if (state.phase == AuthPhase.unavailable)
                      TextButton(
                        onPressed: () => context.read<AuthCubit>().signOut(),
                        child: const Text('Use another account'),
                      ),
                    const SizedBox(height: 18),
                    Text(
                      'Your Google account connects the library shared by Reka and the Obsidian plugin.',
                      textAlign: TextAlign.center,
                      style: context.type.bodySmall,
                    ),
                    const SizedBox(height: 36),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

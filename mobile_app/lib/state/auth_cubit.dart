import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../data/api_client.dart';
import '../data/auth_repository.dart';
import '../models/study_models.dart';

enum AuthPhase { loading, signedOut, signingIn, signedIn, unavailable }

class AuthState {
  const AuthState(this.phase, {this.user, this.error});
  final AuthPhase phase;
  final UserProfile? user;
  final String? error;
}

class AuthCubit extends Cubit<AuthState> {
  AuthCubit(this.repository) : super(const AuthState(AuthPhase.loading)) {
    repository.api.onUnauthorized = expire;
  }
  final AuthRepository repository;
  Timer? _expiry;
  bool _working = false;
  Future<void> _clearing = Future.value();
  Future<void> restore() async {
    if (_working) return;
    _working = true;
    emit(const AuthState(AuthPhase.loading));
    try {
      await _clearing;
      final user = await repository.restore();
      if (isClosed) return;
      if (user == null) {
        emit(const AuthState(AuthPhase.signedOut));
      } else {
        _signedIn(user);
      }
    } catch (e) {
      if (!isClosed) {
        emit(
          AuthState(
            e is ApiFailure && e.unauthorized
                ? AuthPhase.signedOut
                : AuthPhase.unavailable,
            error: e is ApiFailure
                ? e.message
                : 'Could not restore your secure session. Please try again.',
          ),
        );
      }
    } finally {
      _working = false;
    }
  }

  Future<void> signIn() async {
    if (_working) return;
    _working = true;
    emit(const AuthState(AuthPhase.signingIn));
    try {
      await _clearing;
      final user = await repository.signIn();
      if (!isClosed) _signedIn(user);
    } on PlatformException catch (e) {
      if (!isClosed) {
        emit(
          AuthState(
            AuthPhase.signedOut,
            error: e.code.toLowerCase().contains('cancel')
                ? null
                : 'Could not open Google sign-in. Please try again.',
          ),
        );
      }
    } catch (e) {
      if (!isClosed) {
        emit(
          AuthState(
            AuthPhase.signedOut,
            error: e is ApiFailure
                ? e.message
                : 'Sign-in could not be completed. Please try again.',
          ),
        );
      }
    } finally {
      _working = false;
    }
  }

  void _signedIn(UserProfile user) {
    _expiry?.cancel();
    final duration =
        repository.expiresAt?.difference(DateTime.now()) ??
        const Duration(hours: 24);
    _expiry = Timer(duration.isNegative ? Duration.zero : duration, expire);
    emit(AuthState(AuthPhase.signedIn, user: user));
  }

  void expire() {
    _expiry?.cancel();
    _clearing = repository.clear().catchError((_) {});
    if (!isClosed) {
      emit(
        const AuthState(
          AuthPhase.signedOut,
          error: 'Your session expired. Sign in again to continue.',
        ),
      );
    }
  }

  Future<void> signOut() async {
    _expiry?.cancel();
    if (_working) return;
    _working = true;
    emit(const AuthState(AuthPhase.loading));
    try {
      await _clearing;
      await repository.signOut();
    } catch (_) {
      /* Local credentials are always removed by the repository. */
    }
    _working = false;
    if (!isClosed) emit(const AuthState(AuthPhase.signedOut));
  }

  @override
  Future<void> close() {
    _expiry?.cancel();
    repository.api.onUnauthorized = null;
    return super.close();
  }
}

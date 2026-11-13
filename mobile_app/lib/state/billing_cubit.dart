import 'dart:async';
import 'dart:convert';

import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:razorpay_flutter/razorpay_flutter.dart';

import '../data/api_client.dart';
import '../data/auth_repository.dart';
import '../data/session_store.dart';
import '../models/study_models.dart';

abstract interface class CheckoutGateway {
  Future<Json?> open(Json options);
  void dispose();
}

class RazorpayGateway implements CheckoutGateway {
  final _sdk = Razorpay();
  Completer<Json?>? _result;
  RazorpayGateway() {
    _sdk.on(Razorpay.EVENT_PAYMENT_SUCCESS, (PaymentSuccessResponse r) {
      if (_result?.isCompleted == false) {
        _result!.complete({
          'payment_id': r.paymentId,
          'order_id': r.orderId,
          'signature': r.signature,
        });
      }
    });
    _sdk.on(Razorpay.EVENT_PAYMENT_ERROR, (PaymentFailureResponse r) {
      if (_result?.isCompleted == false) {
        if (r.code == Razorpay.PAYMENT_CANCELLED) {
          _result!.complete(null);
        } else {
          _result!.completeError(
            const ApiFailure(
              'Payment did not complete. Check your payment history before retrying.',
            ),
          );
        }
      }
    });
    _sdk.on(Razorpay.EVENT_EXTERNAL_WALLET, (ExternalWalletResponse r) {
      if (_result?.isCompleted == false) _result!.complete(null);
    });
  }
  @override
  Future<Json?> open(Json options) {
    if (_result?.isCompleted == false) {
      throw const ApiFailure('A payment is already in progress.');
    }
    _result = Completer<Json?>();
    runZonedGuarded(() => _sdk.open(options), (error, stack) {
      if (_result?.isCompleted == false) {
        _result!.completeError(
          const ApiFailure(
            'Could not open payment checkout. Please try again.',
          ),
        );
      }
    });
    return _result!.future;
  }

  @override
  void dispose() {
    _sdk.clear();
    if (_result?.isCompleted == false) _result!.complete(null);
  }
}

class BillingState {
  const BillingState({
    this.loading = true,
    this.busy = false,
    this.balance = const {},
    this.prices = const {},
    this.usage = const [],
    this.error,
    this.notice,
  });
  final bool loading, busy;
  final Json balance, prices;
  final List<Json> usage;
  final String? error, notice;
}

class BillingCubit extends Cubit<BillingState> {
  BillingCubit(this.api, this.store, this.user, {CheckoutGateway? gateway})
    : gateway = gateway ?? RazorpayGateway(),
      super(const BillingState());
  final ApiClient api;
  final SessionStore store;
  final UserProfile user;
  final CheckoutGateway gateway;
  Json? _checkout;
  bool _loading = false;
  Future<void> load() async {
    if (_loading || isClosed || state.busy) return;
    _loading = true;
    try {
      final data = await Future.wait([
        api.request('GET', 'billing/balance'),
        api.request('GET', 'billing/prices'),
        api.request('GET', 'billing/usage', query: {'limit': '20'}),
      ]);
      if (isClosed) return;
      emit(
        BillingState(
          balance: object(data[0]),
          prices: object(data[1]),
          usage: array(data[2]).map(object).toList(),
          loading: false,
        ),
      );
      final saved = await store.read('checkout_${user.id}');
      if (saved != null) _checkout = object(jsonDecode(saved));
      if (_checkout?['signature'] != null) await _verify();
    } catch (e) {
      if (!isClosed) {
        emit(
          BillingState(
            loading: false,
            balance: state.balance,
            prices: state.prices,
            usage: state.usage,
            error: e.toString(),
          ),
        );
      }
    } finally {
      _loading = false;
    }
  }

  void _message({bool busy = false, String? error, String? notice}) {
    if (!isClosed) {
      emit(
        BillingState(
          loading: false,
          busy: busy,
          balance: state.balance,
          prices: state.prices,
          usage: state.usage,
          error: error,
          notice: notice,
        ),
      );
    }
  }

  Future<void> checkout(int amountPaise) async {
    if (state.busy || _loading || isClosed) return;
    if (state.prices['payments_enabled'] != true ||
        state.prices['gateway_key_id'] is! String ||
        state.prices['gateway_key_id'].isEmpty) {
      _message(error: 'Payments are not available on this server yet.');
      return;
    }
    final min = integer(state.prices['min_topup_paise'], 10000),
        max = integer(state.prices['max_topup_paise'], 500000);
    if (amountPaise < min || amountPaise > max) {
      _message(
        error:
            'Choose an amount between ${inr(min * 1000000)} and ${inr(max * 1000000)}.',
      );
      return;
    }
    _message(busy: true);
    try {
      if (_checkout?['signature'] != null) {
        await _verify();
        return;
      }
      if (_checkout == null || _checkout!['amount_paise'] != amountPaise) {
        _checkout = {'key': secureNonce(), 'amount_paise': amountPaise};
        await _saveCheckout();
      }
      final key = _checkout!['key'] as String;
      final order = object(
        await api.request(
          'POST',
          'billing/checkouts',
          body: {'amount_paise': amountPaise},
          idempotencyKey: key,
        ),
      );
      if (isClosed) return;
      if (order['amount_paise'] != amountPaise ||
          order['currency'] != 'INR' ||
          order['order_id'] is! String ||
          order['order_id'].isEmpty) {
        throw const ApiFailure(
          'The server did not return a valid payment order.',
        );
      }
      _checkout!['checkout_id'] = order['id'];
      _checkout!['order_id'] = order['order_id'];
      await _saveCheckout();
      final result = await gateway.open({
        'key': state.prices['gateway_key_id'],
        'amount': amountPaise,
        'currency': 'INR',
        'order_id': order['order_id'],
        'name': state.prices['merchant_name'] ?? 'Reka',
        'description': 'Reka service balance',
        'prefill': {'name': user.name, 'email': user.email},
        'theme': {'color': '#B3A0FF'},
      });
      if (isClosed) return;
      if (result == null) {
        _message(
          notice: 'Checkout closed. Your balance changes only after payment is confirmed.',
        );
        return;
      }
      if (result['order_id'] != order['order_id'] ||
          result['signature'] is! String ||
          result['payment_id'] is! String) {
        throw const ApiFailure(
          'The payment response did not match this checkout.',
        );
      }
      _checkout!.addAll(result);
      await _saveCheckout();
      await _verify();
    } catch (e) {
      _message(error: e.toString());
    }
  }

  Future<void> _saveCheckout() =>
      store.write('checkout_${user.id}', jsonEncode(_checkout));
  Future<void> retryVerification() async {
    if (state.busy || _loading || _checkout?['signature'] == null) return;
    _message(busy: true);
    try {
      await _verify();
    } catch (e) {
      _message(error: e.toString());
    }
  }

  Future<void> _verify() async {
    final c = _checkout!;
    final verified = object(
      await api.request(
        'POST',
        'billing/verify',
        body: {
          'checkout_id': c['checkout_id'],
          'payment_id': c['payment_id'],
          'signature': c['signature'],
        },
        idempotencyKey: 'verify:${c['checkout_id']}:${c['payment_id']}',
      ),
    );
    if (isClosed) return;
    if (verified['state'] == 'captured') {
      await store.delete('checkout_${user.id}');
      _checkout = null;
      _message(notice: 'Payment confirmed.');
      _loading = false;
      await load();
    } else {
      _message(
        notice: 'Payment is awaiting confirmation. Refresh your balance in a moment.',
      );
    }
  }

  Future<List<Json>> records(String kind, {String? before}) async => array(
    await api.request(
      'GET',
      'billing/$kind',
      query: {'limit': '50', 'before': ?before},
    ),
  ).map(object).toList();
  bool get hasVerification => _checkout?['signature'] != null;
  @override
  Future<void> close() {
    gateway.dispose();
    return super.close();
  }
}

import 'dart:convert';
import 'dart:async';

import 'package:mobile_app/models/study_models.dart';

import 'package:flutter_test/flutter_test.dart';
import 'package:mobile_app/state/billing_cubit.dart';

import 'support/fakes.dart';

void main() {
  test(
    'SDK success remains pending until the backend confirms capture',
    () async {
      var captured = false, verifications = 0;
      String? checkoutKey;
      final store = MemoryStore();
      final gateway = TestGateway({
        'order_id': 'order_1',
        'payment_id': 'pay_1',
        'signature': 'signed',
      });
      final api = apiFor((r) {
        if (r.url.path.endsWith('/checkouts')) {
          checkoutKey = r.headers['idempotency-key'];
          return jsonResponse({
            'id': 'ch1',
            'order_id': 'order_1',
            'amount_paise': 25000,
            'currency': 'INR',
          });
        }
        if (r.url.path.endsWith('/verify')) {
          verifications++;
          final b = jsonDecode(r.body);
          expect(b, {
            'checkout_id': 'ch1',
            'payment_id': 'pay_1',
            'signature': 'signed',
          });
          expect(r.headers['idempotency-key'], 'verify:ch1:pay_1');
          return jsonResponse({'state': captured ? 'captured' : 'authorized'});
        }
        if (captured && r.url.path.endsWith('/balance')) {
          return jsonResponse({'available_units': 25100000000});
        }
        return libraryResponse(r);
      });
      final billing = BillingCubit(api, store, user, gateway: gateway);
      await billing.load();
      await billing.checkout(25000);
      expect(checkoutKey, isNotEmpty);
      expect(gateway.options!['key'], 'rzp_test_public');
      expect(gateway.options!['amount'], 25000);
      expect(billing.state.balance['available_units'], 100000000);
      expect(billing.hasVerification, true);
      expect(store.values['checkout_u1'], contains('signed'));
      captured = true;
      await billing.retryVerification();
      expect(verifications, 2);
      expect(billing.state.balance['available_units'], 25100000000);
      expect(billing.hasVerification, false);
      expect(store.values.containsKey('checkout_u1'), false);
      await billing.close();
      api.close();
    },
  );
  test(
    'cancelled checkout reuses its idempotency key without crediting balance',
    () async {
      final keys = <String?>[];
      final api = apiFor((r) {
        if (r.url.path.endsWith('/checkouts')) {
          keys.add(r.headers['idempotency-key']);
          return jsonResponse({
            'id': 'ch1',
            'order_id': 'order_1',
            'amount_paise': 10000,
            'currency': 'INR',
          });
        }
        if (r.url.path.endsWith('/verify')) {
          fail('Cancelled checkout must not be verified');
        }
        return libraryResponse(r);
      });
      final billing = BillingCubit(
        api,
        MemoryStore(),
        user,
        gateway: TestGateway(null),
      );
      await billing.load();
      await billing.checkout(10000);
      await billing.checkout(10000);
      expect(keys.length, 2);
      expect(keys[0], keys[1]);
      expect(billing.state.balance['available_units'], 100000000);
      expect(billing.state.busy, false);
      await billing.close();
      api.close();
    },
  );
  test(
    'persisted payment verification resumes after restarting the app',
    () async {
      final store = MemoryStore();
      store.values['checkout_u1'] = jsonEncode({
        'checkout_id': 'ch1',
        'order_id': 'order_1',
        'payment_id': 'pay_1',
        'signature': 'signed',
      });
      var verified = false;
      final api = apiFor((r) {
        if (r.url.path.endsWith('/verify')) {
          verified = true;
          return jsonResponse({'state': 'captured'});
        }
        return libraryResponse(r);
      });
      final gateway = TestGateway(null);
      final billing = BillingCubit(api, store, user, gateway: gateway);
      await billing.load();
      expect(verified, true);
      expect(gateway.options, null);
      expect(store.values.containsKey('checkout_u1'), false);
      await billing.close();
      api.close();
    },
  );
  test('mismatched SDK order is never sent for verification', () async {
    var verified = false;
    final api = apiFor((r) {
      if (r.url.path.endsWith('/checkouts')) {
        return jsonResponse({
          'id': 'ch1',
          'order_id': 'order_1',
          'amount_paise': 10000,
          'currency': 'INR',
        });
      }
      if (r.url.path.endsWith('/verify')) verified = true;
      return libraryResponse(r);
    });
    final billing = BillingCubit(
      api,
      MemoryStore(),
      user,
      gateway: TestGateway({
        'order_id': 'foreign',
        'payment_id': 'pay',
        'signature': 'sig',
      }),
    );
    await billing.load();
    await billing.checkout(10000);
    expect(verified, false);
    expect(billing.state.error, contains('did not match'));
    expect(billing.state.balance['available_units'], 100000000);
    await billing.close();
    api.close();
  });
  test(
    'resuming the app cannot unlock checkout while the SDK is open',
    () async {
      final gateway = _WaitingGateway();
      final api = apiFor((r) {
        if (r.url.path.endsWith('/checkouts')) {
          return jsonResponse({
            'id': 'ch1',
            'order_id': 'order_1',
            'amount_paise': 10000,
            'currency': 'INR',
          });
        }
        return libraryResponse(r);
      });
      final billing = BillingCubit(api, MemoryStore(), user, gateway: gateway);
      await billing.load();
      final checkout = billing.checkout(10000);
      await gateway.opened.future;
      expect(billing.state.busy, true);
      await billing.load();
      expect(billing.state.busy, true);
      await billing.checkout(10000);
      expect(gateway.calls, 1);
      gateway.result.complete(null);
      await checkout;
      expect(billing.state.busy, false);
      await billing.close();
      api.close();
    },
  );
}

class _WaitingGateway implements CheckoutGateway {
  final opened = Completer<void>();
  final result = Completer<Json?>();
  int calls = 0;
  @override
  Future<Json?> open(Json options) {
    calls++;
    opened.complete();
    return result.future;
  }

  @override
  void dispose() {
    if (!result.isCompleted) result.complete(null);
  }
}

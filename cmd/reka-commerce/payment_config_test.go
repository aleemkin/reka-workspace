package main

import (
	"testing"

	commerce "github.com/aleemkin/reka/internal/commerce/accounting"
)

func TestPaymentConfigurationRequiresCompleteSecretsAndMerchant(t *testing.T) {
	cfg := commerce.Config{Mode: commerce.ModeShadow, Environment: "test", MerchantName: "Merchant"}
	for key, value := range map[string]string{"RAZORPAY_KEY_ID": "rzp_test_id", "RAZORPAY_KEY_SECRET": "secret", "RAZORPAY_WEBHOOK_SECRET": "webhook"} {
		t.Setenv(key, value)
	}
	if _, err := paymentGateway(cfg); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"RAZORPAY_KEY_ID", "RAZORPAY_KEY_SECRET", "RAZORPAY_WEBHOOK_SECRET"} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "")
			if _, err := paymentGateway(cfg); err == nil {
				t.Fatal("partial credentials accepted")
			}
		})
	}
	cfg.Mode = commerce.ModeOff
	if _, err := paymentGateway(cfg); err == nil {
		t.Fatal("off mode dispatched payments")
	}
	cfg.Mode = commerce.ModeShadow
	cfg.MerchantName = " "
	if _, err := paymentGateway(cfg); err == nil {
		t.Fatal("unnamed merchant accepted")
	}
}
